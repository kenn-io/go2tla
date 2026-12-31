package extract

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"go.kenn.io/go2tla/internal/tla"
)

// A counterexample has the states before and after each step, and a step runs
// every instruction from one synchronization point to the next. Which of them
// ran, and which one made a change, the states do not say, and an answer made
// up from the code could be wrong. So the checker is asked: it takes each step
// of the trace again, one instruction at a time, and prints what each changed.

// Ran is one instruction that a step of a trace ran, with the objects and the
// locals it changed, each as the checker prints a function from their names to
// what they hold after it.
type Ran struct {
	Actor        string
	PC           int
	Heap, Locals string
}

const (
	// replayMark starts each line of the checker's answer.
	replayMark = "GoReplay "
	// ReplayConfig is the config of the module Replay gives. The checker prints
	// its answer while it builds the one state there is.
	ReplayConfig = "INIT GoReplayInit\nNEXT GoReplayNext\n"
)

// replayed is one step of a trace to take again.
type replayed struct {
	// number counts the steps from 1, the one after the initial state.
	number int
	// actors are the callers that run in it, one after another.
	actors []string
}

// Replay gives the module that takes the steps of a trace again, or "" where no
// caller takes one. actions names the step to each state, as the checker does.
func (p *Program) Replay(actions []string, states []map[string]string) string {
	var steps []replayed
	pcs := make([]map[string]int, len(states))
	for i, state := range states {
		pcs[i] = counters(state["goPC"])
	}
	// The instructions each routine may run, by its index.
	needed := map[int]map[int]bool{}
	for i := 1; i < len(states); i++ {
		step := replayed{number: i}
		if actor, _ := p.Action(actions[i]); actor != "" {
			step.actors = []string{actor}
		} else if actions[i] == StartStep {
			for _, stop := range p.Starts() {
				step.actors = append(step.actors, stop.Actor)
			}
		}
		for _, actor := range step.actors {
			r, from := p.routineOf(actor), pcs[i-1][actor]
			if r == nil || from < 1 || from > len(r.instrs) {
				return ""
			}
			if needed[r.index] == nil {
				needed[r.index] = map[int]bool{}
			}
			for _, pc := range p.reachable(r, from) {
				needed[r.index][pc] = true
			}
		}
		if len(step.actors) > 0 {
			steps = append(steps, step)
		}
	}
	if len(steps) == 0 {
		return ""
	}
	p.replaying = needed
	defer func() { p.replaying = nil }()
	module := strings.TrimSuffix(p.Flow("", ""), "====\n")

	var b strings.Builder
	b.WriteString(module)
	var stops, dispatch []string
	for _, index := range slices.Sorted(maps.Keys(needed)) {
		r := p.routines[index]
		at := []string{"0"}
		for i, in := range r.instrs {
			if in.stop != nil {
				at = append(at, strconv.Itoa(i+1))
			}
		}
		var names []string
		for _, runner := range r.runners() {
			names = append(names, quote(runner))
		}
		among := "s.me \\in {" + strings.Join(names, ", ") + "}"
		stops = append(stops, among+" -> s.pc \\in {"+strings.Join(at, ", ")+"}")
		dispatch = append(dispatch, among+" -> "+replayName(index)+"(s)")
	}
	fmt.Fprintf(&b, "GoReplayStop(s) == s.f # \"\" \\/ s.x # \"\" \\/ (CASE %s)\n", strings.Join(stops, " [] "))
	fmt.Fprintf(&b, "GoReplayRun(s) == CASE %s\n", strings.Join(dispatch, " [] "))
	last := -1
	for _, step := range steps {
		for _, i := range []int{step.number - 1, step.number} {
			if i > last {
				fmt.Fprintf(&b, "GoReplayState%d == [h |-> %s, l |-> %s, pc |-> %s, a |-> %s, w |-> %s, f |-> %s, x |-> %s, k |-> %s]\n", i,
					states[i]["goHeap"], states[i]["goLocals"], states[i]["goPC"], states[i]["goAlloc"], states[i]["goRanged"], states[i]["goFatal"], states[i]["goStop"], states[i]["goWake"])
				last = i
			}
		}
	}
	b.WriteString(replayOperators)
	// The instructions read what Setup returned from the state itself.
	var first []string
	for _, v := range variables {
		value := "<<>>"
		if v == variables[rootVar] {
			value = states[0][v]
		}
		first = append(first, v+" = "+value)
	}
	for _, step := range steps {
		var actors []string
		for _, actor := range step.actors {
			actors = append(actors, quote(actor))
		}
		first = append(first, fmt.Sprintf("PrintT(%s \\o ToString(<<%d, GoReplayStep(GoReplayState%d, GoReplayState%d, <<%s>>)>>))", quote(replayMark), step.number, step.number-1, step.number, strings.Join(actors, ", ")))
	}
	fmt.Fprintf(&b, "GoReplayInit ==\n  /\\ %s\nGoReplayNext == UNCHANGED goData\n====\n", strings.Join(first, "\n  /\\ "))
	return b.String()
}

// replayOperators take one step again. A state t holds the record s the
// instructions work on, the callers that have still to run in the step, and
// whether the next one begins, as an instruction at a synchronization point
// runs only as the first of its step.
//
// The front of the search is every state the instructions so far can lead to,
// and the path is read back from the state the step ended in. Each is kept
// behind its text, and texts are compared: the checker fails where it has to
// compare or order a number and a text, and one slot may hold either.
const replayOperators = `GoReplaySame(a, b) == ToString(a) = ToString(b)
GoReplayKeyed(states) == {<<ToString(t), t>> : t \in states}
GoReplayBegin(from, s, actor) == [s EXCEPT !.l = from.l[actor], !.pc = from.pc[actor], !.a = from.a[actor], !.me = actor]
GoReplayMet(to, s) == s.pc = to.pc[s.me] /\ GoReplaySame(s.l, to.l[s.me])
GoReplayRest(t) == ~t.go /\ GoReplayStop(t.s)
GoReplayLast(t) == t.left = <<>> \/ t.s.f # "" \/ t.s.x # ""
GoReplayDone(to, t) == GoReplayRest(t) /\ GoReplayLast(t) /\ GoReplayMet(to, t.s) /\ GoReplaySame(t.s.h, to.h)
GoReplayNexts(from, to, t) ==
  IF ~GoReplayRest(t) THEN GoReplayKeyed({[s |-> s, left |-> t.left, go |-> FALSE] : s \in GoReplayRun(t.s)})
  ELSE IF GoReplayLast(t) \/ ~GoReplayMet(to, t.s) THEN {}
  ELSE GoReplayKeyed({[s |-> GoReplayBegin(from, t.s, Head(t.left)), left |-> Tail(t.left), go |-> TRUE]})
RECURSIVE GoReplayWalk(_, _, _, _)
GoReplayWalk(from, to, front, fuel) ==
  LET met == {e \in front : GoReplayDone(to, e[2])} IN
  IF met # {} THEN <<CHOOSE e \in met : TRUE>>
  ELSE IF fuel = 0 \/ front = {} \/ Cardinality(front) > 1000 THEN <<>>
  ELSE LET rest == GoReplayWalk(from, to, UNION {GoReplayNexts(from, to, e[2]) : e \in front}, fuel - 1) IN
    IF rest = <<>> THEN <<>>
    ELSE <<IF Cardinality(front) = 1 THEN CHOOSE e \in front : TRUE
           ELSE CHOOSE e \in front : \E n \in GoReplayNexts(from, to, e[2]) : n[1] = Head(rest)[1]>> \o rest
GoReplayChanged(old, new) == LET keys == {k \in DOMAIN new : k \notin DOMAIN old \/ ~GoReplaySame(old[k], new[k])} IN [k \in keys |-> new[k]]
GoReplayTold(path, i) == LET t == path[i - 1][2].s u == path[i][2].s IN
  <<t.me, t.pc, GoReplayChanged(t.h, u.h), IF t.me = u.me THEN GoReplayChanged(t.l, u.l) ELSE <<>>>>
GoReplayStep(from, to, actors) ==
  LET first == [h |-> from.h, l |-> from.l[actors[1]], pc |-> from.pc[actors[1]], a |-> from.a[actors[1]], w |-> from.w, f |-> from.f, x |-> from.x, k |-> from.k,
                me |-> actors[1], n |-> <<>>, y |-> {a \in DOMAIN from.pc : from.pc[a] # -1}]
      path == GoReplayWalk(from, to, GoReplayKeyed({[s |-> first, left |-> Tail(actors), go |-> TRUE]}), 20000) IN
  [i \in 1..(IF path = <<>> THEN 0 ELSE Len(path) - 1) |-> GoReplayTold(path, i + 1)]
`

func replayName(routine int) string { return "GoReplay" + strconv.Itoa(routine) }

// replay adds the instructions of a routine a trace may have run, one operator
// for each.
func (f *routineFlow) replay(b *strings.Builder, pcs map[int]bool) {
	if len(pcs) == 0 {
		return
	}
	name := replayName(f.lay.r.index)
	list := slices.Sorted(maps.Keys(pcs))
	for _, pc := range list {
		body := f.lay.text(pc).body
		f.markFrames(body)
		fmt.Fprintf(b, "%s_%d(s) == %s\n", name, pc, body)
	}
	fmt.Fprintf(b, "%s(s) == ", name)
	writeDispatch(b, "s.pc", list, func(pc int) int { return pc }, func(pc int) string { return fmt.Sprintf("%s_%d(s)", name, pc) })
	b.WriteByte('\n')
}

// Replayed reads what the checker printed for the module of Replay: for each
// step of the trace by its number the instructions it ran. A step the checker
// could not take again is not there.
func Replayed(printed []byte) map[int][]Ran {
	steps := map[int][]Ran{}
	for line := range strings.Lines(string(printed)) {
		text, ok := tla.Unquote(strings.TrimSpace(line))
		if !ok {
			continue
		}
		if text, ok = strings.CutPrefix(text, replayMark); !ok {
			continue
		}
		parts := elements(text)
		if len(parts) != 2 {
			continue
		}
		number, err := strconv.Atoi(parts[0])
		if err != nil {
			continue
		}
		var ran []Ran
		for _, told := range elements(parts[1]) {
			fields := elements(told)
			if len(fields) != 4 {
				ran = nil
				break
			}
			actor, ok := tla.Unquote(fields[0])
			pc, err := strconv.Atoi(fields[1])
			if !ok || err != nil {
				ran = nil
				break
			}
			ran = append(ran, Ran{Actor: actor, PC: pc, Heap: fields[2], Locals: fields[3]})
		}
		if ran != nil {
			steps[number] = ran
		}
	}
	return steps
}

// elements splits a tuple.
func elements(text string) []string {
	body, ok := strings.CutPrefix(text, "<<")
	if !ok || !strings.HasSuffix(body, ">>") {
		return nil
	}
	body = strings.TrimSpace(strings.TrimSuffix(body, ">>"))
	if body == "" {
		return nil
	}
	var all []string
	for part := range tla.Split(body, ",") {
		all = append(all, strings.TrimSpace(part))
	}
	return all
}

// counters reads the program counter of each caller in a state.
func counters(text string) map[string]int {
	all := map[string]int{}
	body, between, arrow := "", "", ""
	switch {
	case strings.HasPrefix(text, "[") && strings.HasSuffix(text, "]"):
		body, between, arrow = text[1:len(text)-1], ",", "|->"
	case strings.HasPrefix(text, "(") && strings.HasSuffix(text, ")"):
		body, between, arrow = text[1:len(text)-1], "@@", ":>"
	}
	if body == "" {
		return all
	}
	for item := range tla.Split(body, between) {
		key, value, _ := tla.Cut(item, arrow)
		key = strings.TrimSpace(key)
		if name, ok := tla.Unquote(key); ok {
			key = name
		}
		if pc, err := strconv.Atoi(strings.TrimSpace(value)); err == nil {
			all[key] = pc
		}
	}
	return all
}

func (p *Program) routineOf(actor string) *routine {
	for _, r := range p.routines {
		if slices.Contains(r.runners(), actor) {
			return r
		}
	}
	return nil
}

// reachable lists the instructions a step may run that starts at a program
// counter, up to the next synchronization points.
func (p *Program) reachable(r *routine, from int) []int {
	steps := p.traced(r).steps
	seen := map[int]bool{}
	for next := []int{from}; len(next) > 0; {
		at := next[len(next)-1]
		next = next[:len(next)-1]
		if at < 1 || at > len(steps) || seen[at] || at != from && r.instrs[at-1].stop != nil {
			continue
		}
		seen[at] = true
		next = append(next, steps[at-1].next...)
	}
	return slices.Sorted(maps.Keys(seen))
}
