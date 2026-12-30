package extract

import (
	"strconv"

	"go.kenn.io/go2tla/internal/tla"
)

// A step runs a caller's instructions one at a time through GoRun, which
// finds each instruction in a CASE over the program counter and collects the
// states after it in sets. Most instructions have one state after them and
// name the next instruction, so GoFrom runs straight on into it instead. The
// states a step ends in, and the program counters they hold, are the same.

// fused says whether the instruction at pc has a GoFrom operator that the
// instructions before it run on into. Because state() only follows strictly
// forward jumps (k > pc), instructions inside a loop body fuse into a single
// pass per iteration while every back-edge (k <= pc) still returns to GoRun
// and decrements GoDepth.
func (r *routine) fused(pc int) bool {
	if pc < 1 || pc > len(r.instrs) {
		return false
	}
	return r.instrs[pc-1].stop == nil
}

// A fusedStep is either a tail call with its EXCEPT clauses, or a
// complete TLA+ expression. Keep the destination until we know which
// calls survive coalescing.
type fusedStep struct {
	text     string
	nextPC   int
	needsRun bool // an unresolved, cyclic or set-valued transition
}

func (s fusedStep) render(r *routine) string {
	if s.nextPC != 0 {
		return r.fromCall(s.nextPC, s.text)
	}
	return s.text
}

// fuse rewrites the states the instruction at pc gives, written over s, so
// that each one that goes on to an instruction after it runs that instruction
// at once. It rewrites only a set of one state, {[s EXCEPT ..., !.pc = n]},
// which neither stops the program nor the model. Anything else it leaves for
// GoRun.
func (f *routineFlow) fuse(text string, pc int) fusedStep {
	out := edits{text: text}
	needsRun := tla.SetValued(text)
	for state, ok := range tla.States(text) {
		if !ok {
			needsRun = true
			continue
		}
		original := text[state.Start:state.End]
		replacement := f.state(original, state.Writes, state.PC, pc)
		needsRun = needsRun || replacement.needsRun
		if state.Start == 0 && state.End == len(text) {
			replacement.needsRun = needsRun
			return replacement
		}
		if replacement.nextPC == 0 && replacement.text == original {
			continue
		}
		f.unfused(text[out.start:state.Start])
		out.replace(state.Start, state.End, replacement.render(f.lay.r))
	}
	f.unfused(text[out.start:])
	return fusedStep{text: out.result(), needsRun: needsRun}
}

func (r *routine) fromPrefix() string {
	return "GoFrom" + strconv.Itoa(r.index) + "_"
}

// fromCall passes the updated state directly to the next instruction.
func (r *routine) fromCall(pc int, clauses string) string {
	if clauses == "" {
		return r.fromPrefix() + strconv.Itoa(pc) + "(s)"
	}
	return r.fromPrefix() + strconv.Itoa(pc) + "([s EXCEPT " + clauses + "])"
}

func stopped(clauses string) bool {
	return tla.Index(clauses, "!.f =") >= 0 || tla.Index(clauses, "!.x =") >= 0
}

// Classify a transition while its destination is known. Only back
// edges and unresolved jumps need dispatch through GoRun.
func (f *routineFlow) state(original, rest, to string, pc int) fusedStep {
	lay := f.lay
	r := lay.r
	halt := stopped(rest)
	j, ok := tla.ParseJump(to)
	if !ok || halt {
		f.unfused(original)
		return fusedStep{text: original, needsRun: !halt || tla.Index(original, "!.pc = IF ") >= 0}
	}

	// Only forward calls can run inline. GoRun handles back edges.
	on := func(k int) bool { return k > pc && r.fused(k) }
	run := func(k int) bool { return k < 0 || k > len(r.instrs) || r.fused(k) }
	advance := func(k int) fusedStep {
		if !on(k) {
			f.target(k)
			return fusedStep{text: tla.Transition(strconv.Itoa(k), rest), needsRun: run(k)}
		}
		return lay.tailCall(k, rest)
	}
	yes := r.followJumps(pc, j.Target, lay)
	if j.Cond == "" {
		if !on(yes) && yes == j.Target {
			f.target(yes)
			return fusedStep{text: original, needsRun: run(yes)}
		}
		return advance(yes)
	}
	no := r.followJumps(pc, j.ElsePC, lay)
	if !on(yes) && !on(no) && yes == j.Target && no == j.ElsePC {
		f.target(yes)
		f.target(no)
		return fusedStep{text: original, needsRun: true}
	}
	left, right := advance(yes), advance(no)
	return fusedStep{text: "(IF " + j.Cond + " THEN " + left.render(r) + " ELSE " + right.render(r) + ")", needsRun: left.needsRun || right.needsRun}
}

// followJumps follows any chain of strictly forward pure no-op jumps
// `{[s EXCEPT !.pc = m]}` starting from target (when target > pc and fused).
// If the chain ends at a pure jump to a non-fused target or a back-edge
// (m <= pc), it returns m directly so callers emit the final jump without a
// trampoline GoFrom operator.
func (r *routine) followJumps(pc, target int, lay *localLayout) int {
	cur := target
	for cur > pc && r.fused(cur) {
		m, ok := tla.JumpOnly(lay.text(cur).body)
		if !ok {
			break
		}
		if m > cur {
			cur = m
			continue
		}
		// Pure jump to a sync point, exit (0), or backward target <= pc:
		// jumping straight to m returns to GoRun without a trampoline.
		if !r.fused(m) || m <= pc {
			return m
		}
		break
	}
	return cur
}

// A tail call may omit the pc write only if the callee cannot observe
// it, including through a panic or halt. Both optimizers use this rule.
func (lay *localLayout) tailCall(pc int, writes string) fusedStep {
	if pc < 1 || pc > len(lay.r.instrs) || observesPC(lay.text(pc).body) {
		writes = tla.WithPC(writes, strconv.Itoa(pc))
	}
	return fusedStep{nextPC: pc, text: writes}
}

func observesPC(body string) bool {
	return tla.Index(body, "GoPanic(") >= 0 || tla.Index(body, "GoHalt(") >= 0 ||
		stopped(body) || tla.Index(body, "s.pc") >= 0
}

// All GoFrom calls go forward, so a suffix shared by multiple actions
// needs only one check. A back edge or a set on any path requires GoRun.
func (f *routineFlow) acyclicFused(body fusedStep) bool {
	if body.needsRun {
		return false
	}
	for n, err := range body.calls(f.prefix) {
		if err != nil || !f.lay.r.fused(n) {
			return false
		}
		step := f.step(n)
		if !step.checked {
			next := f.body(n)
			// Until the suffix is proven safe, a cycle must use GoRun.
			step.checked, step.needsRun = true, true
			step.needsRun = !f.acyclicFused(next)
		}
		if step.needsRun {
			return false
		}
	}
	return true
}

// joins says whether a caller runs its start in GoStarts, with the other
// callers. A caller that can return before its first synchronization point
// does not: GoDone tells a contract when it returned, and it may return
// before another caller starts, or after another has returned. It takes a
// step of its own, as a goroutine does. So does a caller whose next
// instruction the walk cannot read.
func (r *routine) joins() bool {
	if r.instances != nil || len(r.instrs) == 0 || r.instrs[0].stop == nil {
		return false
	}
	seen := map[int]bool{}
	todo, ok := tla.AppendSuccessors(make([]int, 0, 2), r.instrs[0].body)
	for ok && len(todo) > 0 {
		pc := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		switch {
		case pc == 0:
			return false
		case seen[pc]:
			continue
		case pc < 1 || pc > len(r.instrs):
			return false
		}
		seen[pc] = true
		if in := r.instrs[pc-1]; in.stop == nil {
			todo, ok = tla.AppendSuccessors(todo, in.body)
		}
	}
	return ok
}
