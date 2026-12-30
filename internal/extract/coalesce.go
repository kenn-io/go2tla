package extract

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"go.kenn.io/go2tla/internal/tla"
)

const maxCoalesceSteps = 32

type coalesceFrame struct {
	fid       int
	overrides map[int]string
}

// coalesceFroms walks only the calls that survive merging. A step with
// one caller can be absorbed only by that caller, so chains can be visited
// in any order. Count all callers first to avoid duplicating a join.
func (f *routineFlow) coalesceFroms(dispatch []int) {
	r := f.lay.r
	var todo []int
	for pc, step := range f.steps {
		if step.root {
			todo = append(todo, pc)
			f.steps[pc].incoming++
		}
		for next, err := range step.calls(f.prefix) {
			if err == nil && r.fused(next) {
				f.steps[next].incoming++
			}
		}
	}
	// An operator shared by GoMicro and an action has two callers.
	for _, pc := range dispatch {
		f.steps[pc].incoming++
	}
	todo = append(todo, dispatch...)
	for len(todo) > 0 {
		pc := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		step := &f.steps[pc]
		if step.live {
			continue
		}
		step.live = true
		if step.nextPC != 0 && f.steps[step.nextPC].incoming == 1 {
			step.fusedStep = f.merge(step.fusedStep)
		}
		f.markFrames(step.text)
		for next, err := range step.calls(f.prefix) {
			if err == nil && r.fused(next) && !f.steps[next].live {
				todo = append(todo, next)
			}
		}
	}
}

// Merge linear EXCEPT updates so the checker clones the state once
// per block. Stop at the first step we cannot apply symbolically.
func (f *routineFlow) merge(first fusedStep) fusedStep {
	st := newCoalesceState(f.lay)
	if !st.apply(first) {
		return first
	}
	target := first.nextPC
	for merged := 1; merged < maxCoalesceSteps && target != 0 && f.steps[target].incoming == 1; merged++ {
		step := f.steps[target].fusedStep
		if !st.apply(step) {
			break
		}
		target = step.nextPC
	}
	if target == first.nextPC {
		return first
	}
	return fusedStep{text: st.emit(target)}
}

type coalesceState struct {
	*localLayout
	// locals holds slot indices such as ["key"] or [depth][slot].
	// After a whole-frame write, the frame owns its slot overrides.
	locals      map[string]string
	frames      map[int]*coalesceFrame // absent = unchanged, nil = cleared
	heapClauses []string
	lets        [][2]string
	lastPC      int
}

func newCoalesceState(lay *localLayout) *coalesceState {
	return &coalesceState{localLayout: lay, locals: map[string]string{}, frames: map[int]*coalesceFrame{}}
}

type writeKind int

const (
	writeSlot writeKind = iota
	writeFrame
	writeHeap
)

type stagedWrite struct {
	kind       writeKind
	depth, idx int
	key        string // slot index or heap lhs
	rhs        string
	frame      *coalesceFrame
}

// apply must leave st unchanged if the step cannot be merged. Every
// clause of an EXCEPT reads the state before any of its writes.
func (st *coalesceState) apply(step fusedStep) bool {
	text := step.text
	if step.nextPC == 0 {
		state, ok := tla.SingleState(text)
		if !ok {
			return false
		}
		text = state.Clauses
	}
	if text == "" {
		return true
	}
	pc := st.lastPC
	staged := make([]stagedWrite, 0, 8)
	seenLocal := map[string]bool{}
	seenDepth := map[int]bool{}
	for update, ok := range tla.Updates(text) {
		lhs, rhs := update.Target, update.Value
		if !ok {
			return false
		}
		var w stagedWrite
		switch {
		case lhs == "!.pc":
			n, err := strconv.Atoi(rhs)
			if err != nil {
				return false
			}
			pc = n
			continue

		case strings.HasPrefix(lhs, "!.h["):
			if len(st.heapClauses) > 0 {
				return false
			}
			w.kind = writeHeap
			w.key, ok = st.substLocals(lhs)
			if !ok {
				return false
			}

		case st.nested && strings.HasPrefix(lhs, "!.l["):
			d, idx, hasIdx, ok := parseNestedLocalLHS(lhs)
			if !ok || seenDepth[d] {
				return false
			}
			if !hasIdx {
				seenDepth[d] = true
				frame, ok := st.stageFrame(d, rhs)
				if !ok {
					return false
				}
				staged = append(staged, frame)
				continue
			}
			slotKey := nestedIndex(d, idx)
			if frame, changed := st.frames[d]; seenLocal[slotKey] || changed && frame == nil {
				return false
			}
			seenLocal[slotKey] = true
			w = stagedWrite{kind: writeSlot, depth: d, idx: idx, key: slotKey}

		case !st.nested && strings.HasPrefix(lhs, `!.l["`):
			key, next, ok := flatIndexAt(lhs, len("!.l"))
			if !ok || next != len(lhs) || seenLocal[key] {
				return false
			}
			seenLocal[key] = true
			w = stagedWrite{kind: writeSlot, key: flatIndex(key)}

		default:
			return false
		}
		w.rhs, ok = st.substLocals(rhs)
		if !ok {
			return false
		}
		staged = append(staged, w)
	}
	st.lastPC = pc
	for _, w := range staged {
		st.commit(w)
	}
	return true
}

func (st *coalesceState) stageFrame(depth int, rhs string) (stagedWrite, bool) {
	if rhs == "<<>>" {
		return stagedWrite{kind: writeFrame, depth: depth}, true
	}
	fid, updates, ok := st.r.splitFrameValue(rhs)
	if !ok {
		return stagedWrite{}, false
	}
	frame := &coalesceFrame{fid: fid, overrides: make(map[int]string)}
	for update, ok := range tla.Updates(updates) {
		lhs, value := update.Target, update.Value
		if !ok || !strings.HasPrefix(lhs, "![") {
			return stagedWrite{}, false
		}
		idx, next, ok := numericIndexAt(lhs, 1)
		if !ok || next != len(lhs) || idx < 1 {
			return stagedWrite{}, false
		}
		frame.overrides[idx], ok = st.substLocals(value)
		if !ok {
			return stagedWrite{}, false
		}
	}
	return stagedWrite{kind: writeFrame, depth: depth, frame: frame}, true
}

func (st *coalesceState) bind(expr string) string {
	if tla.Atomic(expr) {
		return expr
	}
	v := "gv" + strconv.Itoa(len(st.lets)+1)
	st.lets = append(st.lets, [2]string{v, expr})
	return v
}

func (st *coalesceState) commit(w stagedWrite) {
	switch w.kind {
	case writeSlot:
		val := st.bind(w.rhs)
		if frame := st.frames[w.depth]; frame != nil {
			frame.overrides[w.idx] = val
		} else {
			st.locals[w.key] = val
		}
	case writeFrame:
		prefix := "[" + strconv.Itoa(w.depth) + "]["
		maps.DeleteFunc(st.locals, func(key, _ string) bool { return strings.HasPrefix(key, prefix) })
		if w.frame != nil {
			for _, idx := range slices.Sorted(maps.Keys(w.frame.overrides)) {
				w.frame.overrides[idx] = st.bind(w.frame.overrides[idx])
			}
		}
		st.frames[w.depth] = w.frame
	case writeHeap:
		st.heapClauses = append(st.heapClauses, w.key+" = "+st.bind(w.rhs))
	}
}

// localAt resolves one slot starting at its opening bracket. Unchanged
// slots retain their original expression. A cleared frame cannot be read.
func (st *coalesceState) localAt(expr string, start int) (string, int) {
	if !st.nested {
		_, next, ok := flatIndexAt(expr, start)
		if !ok {
			return "", 0
		}
		return st.locals[expr[start:next]], next
	}
	depth, next, ok := numericIndexAt(expr, start)
	if !ok {
		return "", 0
	}
	idx, end, ok := numericIndexAt(expr, next)
	if !ok {
		return "", 0
	}
	frame, changed := st.frames[depth]
	if !changed {
		return st.locals[expr[start:end]], end
	}
	if frame == nil {
		return "", 0
	}
	if val, set := frame.overrides[idx]; set {
		return val, end
	}
	s, ok := st.r.frames[frame.fid-1].slotAt(idx)
	if !ok {
		return "", 0
	}
	return s.zero, end
}

// Substitute only complete slots with literal indices. Reads of the
// old pc, an updated heap or an EXCEPT target end the block.
func (st *coalesceState) substLocals(expr string) (string, bool) {
	out := edits{text: expr}
	for i := 0; i < len(expr); i++ {
		switch {
		case expr[i] == '"':
			i = tla.SkipString(expr, i)
			if i >= len(expr) {
				return "", false
			}
		case expr[i] == '@', tla.KeywordAt(expr, i, "s.pc"), len(st.heapClauses) > 0 && tla.KeywordAt(expr, i, "s.h"):
			return "", false
		case tla.KeywordAt(expr, i, "s.l"):
			val, next := st.localAt(expr, i+len("s.l"))
			if next == 0 {
				return "", false
			}
			if val != "" {
				out.replace(i, next, val)
			}
			i = next - 1
		}
	}
	return out.result(), true
}

func (st *coalesceState) emit(targetPC int) string {
	r := st.r
	var clauses []string

	// Emit whole-frame resets and inits sorted by depth.
	for _, d := range slices.Sorted(maps.Keys(st.frames)) {
		fi := st.frames[d]
		if fi == nil {
			clauses = append(clauses, fmt.Sprintf("!.l[%d] = <<>>", d))
			continue
		}
		idxs := slices.Sorted(maps.Keys(fi.overrides))
		var ovs []string
		for _, idx := range idxs {
			ovs = append(ovs, fmt.Sprintf("![%d] = %s", idx, fi.overrides[idx]))
		}
		clauses = append(clauses, fmt.Sprintf("!.l[%d] = %s", d, r.frameValue(fi.fid, ovs)))
	}

	// Emit individual local writes sorted by LHS.
	for _, k := range slices.Sorted(maps.Keys(st.locals)) {
		clauses = append(clauses, "!.l"+k+" = "+st.locals[k])
	}

	// Emit heap writes in program order.
	clauses = append(clauses, st.heapClauses...)

	var body string
	if targetPC == 0 {
		body = tla.Transition(strconv.Itoa(st.lastPC), clauses...)
	} else {
		body = st.tailCall(targetPC, strings.Join(clauses, ", ")).render(r)
	}

	// Prune unused LET bindings (e.g. values written to a local that was
	// subsequently overwritten or cleared on frame return in the same block).
	if len(st.lets) == 0 {
		return body
	}
	// A binding can refer only to earlier bindings. Collect the live
	// ones at the end of the slice, preserving their definition order.
	first := len(st.lets)
	live := make([]bool, first)
	markBindings(body, live)
	for i, kv := range slices.Backward(st.lets) {
		if live[i] {
			first--
			st.lets[first] = kv
			if i > 0 {
				markBindings(kv[1], live[:i])
			}
		}
	}
	if first == len(st.lets) {
		return body
	}
	var out strings.Builder
	writeLets(&out, st.lets[first:])
	out.WriteByte(' ')
	out.WriteString(body)
	return out.String()
}

func parseNestedLocalLHS(lhs string) (depth, idx int, hasIdx, ok bool) {
	if !strings.HasPrefix(lhs, "!.l[") {
		return 0, 0, false, false
	}
	d, afterDepth, ok := numericIndexAt(lhs, len("!.l"))
	if !ok || d < 1 {
		return 0, 0, false, false
	}
	if afterDepth == len(lhs) {
		return d, 0, false, true
	}
	// A partial write into the slot cannot be coalesced.
	slotIdx, next, ok := numericIndexAt(lhs, afterDepth)
	if !ok || slotIdx < 1 || next != len(lhs) {
		return 0, 0, false, false
	}
	return d, slotIdx, true, true
}

// Binding gvN occupies slot N-1. Scan each live expression once, ignoring
// lookalikes in quoted strings or longer names.
func markBindings(text string, live []bool) {
	for pos := 0; pos < len(text); {
		i, end, ok := tla.NextIdent(text, pos)
		if !ok {
			for j := range live {
				live[j] = true
			}
			return
		}
		pos = end
		digits, found := strings.CutPrefix(text[i:end], "gv")
		if !found || digits == "" || digits[0] == '0' || i > 0 && tla.IdentChar(text[i-1]) {
			continue
		}
		if n, err := strconv.Atoi(digits); err == nil && n <= len(live) {
			live[n-1] = true
		}
	}
}
