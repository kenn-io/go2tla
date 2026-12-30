package extract

import (
	"strconv"
	"strings"

	"go.kenn.io/go2tla/internal/tla"
)

// localLayout describes how a routine's local variables are stored in goLocals.
//
// Small routines (<= nestedLocalThreshold slots) keep a flat map from
// "<frame>.<name>" to value, which matches contracts and refinement mappings
// that index goLocals[actor]["4.result"] directly.
//
// Large routines pack their call frames into a short sequence indexed by call
// stack depth (<<frame1, frame2, ..., frameD>>), where each frame is itself a
// sequence of its label and its slots. Non-overlapping sibling calls share the
// same stack slot and clear it to <<>> on return, turning an O(N)-entry map
// clone on every local write into an O(D)-element sequence update (D <= ~8
// instead of 800+). Two paths of one step may be in two of the siblings, whose
// slots hold values of different kinds, so the label comes first (see boxes.go).
const nestedLocalThreshold = 32

// frameLabel names a call's frame, as in "3.count". The number tells two calls
// of one function apart, which a generic one may make with different types.
func (f *frame) frameLabel() string { return quote(strconv.Itoa(f.id) + "." + f.name) }

// firstSlot is where a frame's slots start in its sequence, after the label.
const firstSlot = 2

// slotAt gives the slot at an index of the frame's sequence.
func (f *frame) slotAt(index int) (slot, bool) {
	if index < firstSlot || index >= firstSlot+len(f.keys) {
		return slot{}, false
	}
	return f.keys[index-firstSlot], true
}

type slotLoc struct {
	frame *frame
	index int // index in the frame's sequence, from firstSlot
}

type localLayout struct {
	r        *routine
	nested   bool
	maxDepth int
	// slotOf maps "<frame>.<name>" -> slotLoc.
	slotOf map[string]slotLoc
	// Nested layouts rewrite the original instructions to use frame indices.
	rewritten []instructionText
}

// Lowering uses flat keys. Once the layout is known, the emitter can
// index a slot in either representation.
func flatIndex(key string) string { return "[" + quote(key) + "]" }

func slotPath(key string) string { return ".l" + flatIndex(key) }

func read(key string) string { return "s" + slotPath(key) }

func write(key string) string { return "!" + slotPath(key) }

func nestedIndex(depth, index int) string {
	return "[" + strconv.Itoa(depth) + "][" + strconv.Itoa(index) + "]"
}

func (l *localLayout) slotIndex(key string) string {
	if l.nested {
		loc := l.slotOf[key]
		return nestedIndex(loc.frame.depth, loc.index)
	}
	return flatIndex(key)
}

// indexAt reads one bracketed index and returns the position after it.
// A field or element access may follow the slot.
func indexAt(text string, open int) (string, int) {
	if open >= len(text) || text[open] != '[' {
		return "", 0
	}
	end := tla.Closing(text, open)
	if end < 0 || text[end] != ']' {
		return "", 0
	}
	return text[open+1 : end], end + 1
}

func flatIndexAt(text string, open int) (key string, next int, ok bool) {
	raw, next := indexAt(text, open)
	key, ok = tla.Unquote(raw)
	return key, next, ok
}

func numericIndexAt(text string, open int) (index, next int, ok bool) {
	raw, next := indexAt(text, open)
	n, err := strconv.Atoi(raw)
	return n, next, err == nil
}

func buildLocalLayout(r *routine) *localLayout {
	lay := &localLayout{r: r}
	if len(r.frames) <= 1 {
		return lay
	}
	lay.nested = r.slotCount > nestedLocalThreshold
	// In a flat layout only non-root slots can be inactive.
	frames, count := r.frames, r.slotCount
	if !lay.nested {
		frames, count = frames[1:], count-len(frames[0].keys)
	}
	lay.slotOf = make(map[string]slotLoc, count)
	for _, f := range frames {
		lay.maxDepth = max(lay.maxDepth, f.depth)
		for idx, sl := range f.keys {
			lay.slotOf[sl.key] = slotLoc{f, idx + firstSlot}
		}
	}
	if !lay.nested {
		return lay
	}

	lay.rewritten = make([]instructionText, len(r.instrs))
	for i, in := range r.instrs {
		out := &lay.rewritten[i]
		var ok bool
		out.body, ok = lay.rewriteText(in.body)
		if f := in.frame; ok && f.parent != nil && f.startPC == i+1 && len(f.keys) != 0 {
			out.body, ok = lay.rewriteFrameEntry(out.body, f)
		}
		if ok {
			out.guard, ok = lay.rewriteText(in.guard)
		}
		if !ok {
			lay.nested, lay.rewritten = false, nil
			break
		}
	}
	return lay
}

func (l *localLayout) text(pc int) *instructionText {
	if l.nested {
		return &l.rewritten[pc-1]
	}
	return &l.r.instrs[pc-1].instructionText
}

// Reindex all flat reads and writes outside strings. On return the caller
// reads the old results and clears the callee in the same update.
func (l *localLayout) rewriteText(text string) (string, bool) {
	const reset = "!.l = "
	out := edits{text: text}
	for i := 0; i < len(text); i++ {
		if text[i] == '"' {
			i = tla.SkipString(text, i)
			if i >= len(text) {
				return "", false
			}
			continue
		}
		if strings.HasPrefix(text[i:], reset) {
			rhs := tla.ClauseValue(text[i+len(reset):])
			f, back := l.r.frameReset(rhs)
			if f == nil {
				return "", false
			}
			end := i + len(reset) + len(rhs)
			value := l.reset(f, back)
			if value == "" && strings.HasPrefix(text[end:], ", ") {
				end += 2
			}
			out.replace(i, end, value)
			i = end - 1
			continue
		}
		isRead := strings.HasPrefix(text[i:], `s.l["`) && (i == 0 || !tla.IdentChar(text[i-1]))
		if !isRead && !strings.HasPrefix(text[i:], `!.l["`) {
			continue
		}
		open := i + len("s.l")
		key, next, ok := flatIndexAt(text, open)
		loc, found := l.slotOf[key]
		if !ok || !found {
			return "", false
		}
		out.replace(open, next, nestedIndex(loc.frame.depth, loc.index))
		i = next - 1
	}
	return out.result(), true
}

func (l *localLayout) reset(f *frame, back []string) string {
	if f.id == 1 && l.r.index > 0 {
		return "!.l = <<>>"
	}
	if len(f.keys) == 0 {
		return ""
	}
	var b strings.Builder
	for i, key := range back {
		b.WriteString("!.l" + l.slotIndex(key) + " = s.l" + l.slotIndex(f.results[i]) + ", ")
	}
	b.WriteString("!.l[" + strconv.Itoa(f.depth) + "] = <<>>")
	return b.String()
}

func (l *localLayout) rewriteFrameEntry(text string, f *frame) (string, bool) {
	// Checks precede the entry. Only the final ELSE initializes this frame.
	body := text
	for strings.HasPrefix(body, "IF ") {
		_, _, next, ok := tla.SplitIf(body)
		if !ok {
			return "", false
		}
		body = next
	}
	state, ok := tla.SingleState(body)
	if !ok || state.PC == "" {
		return "", false
	}
	// The only writes on entry are the callee's parameters and captures.
	// Let a future, unfamiliar entry shape fall back to the flat layout.
	target := "!.l[" + strconv.Itoa(f.depth) + "]"
	var inits []string
	for update, ok := range tla.Updates(state.Writes) {
		if !ok || !strings.HasPrefix(update.Target, target+"[") {
			return "", false
		}
		inits = append(inits, "!"+update.Target[len(target):]+" = "+update.Value)
	}
	init := target + " = " + l.r.frameValue(f.id, inits)
	return text[:len(text)-len(body)] + tla.Transition(state.PC, init), true
}

// At every instruction the call stack is fixed, regardless of the path
// taken to reach it. Empty calls occupy no stack slot.
func (l *localLayout) top(pc int) *frame {
	if pc == 0 {
		return nil
	}
	f := l.r.activeFrame(pc)
	for f.parent != nil && len(f.keys) == 0 {
		f = f.parent
	}
	return f
}

func (l *localLayout) stack(pc int) []int {
	stack := make([]int, l.maxDepth+1)
	for f := l.top(pc); f != nil; f = f.parent {
		stack[f.depth] = f.id
	}
	return stack
}
