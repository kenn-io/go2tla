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

// Ran is one instruction that a step of a trace ran. Heap has the objects it
// changed, as the checker prints a function from their names to what they hold
// after it. Locals has the slots it may have written.
type Ran struct {
	Actor  string
	PC     int
	Heap   string
	Locals []RanSlot
}

// RanSlot is a slot after an instruction. Where locals are one map, Key names
// it. Where they are one sequence for each call, Depth and Index say where it is
// and Call which call it is of, as Slot has them. Index is 0 where Value is the
// whole sequence of a call, and Depth is 0 too where it is all of the locals.
type RanSlot struct {
	Key          string
	Depth, Index int
	Call, Value  string
}

const (
	// replayMark starts each line of the checker's answer.
	replayMark = "GoReplay "
	// ReplayConfig is the config of the module Replay gives. The checker prints
	// its answer for a step as it goes on to the next one, and has no way on
	// after the last.
	ReplayConfig = "INIT GoReplayInit\nNEXT GoReplayNext\nCHECK_DEADLOCK FALSE\n"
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
	var text strings.Builder
	for _, state := range states {
		text.WriteString(state[variables[heapVar]] + state[variables[localsVar]])
	}
	p.replaying, p.replayedText = needed, text.String()
	defer func() { p.replaying, p.replayedText = nil, "" }()
	module := strings.TrimSuffix(p.Flow("", ""), "====\n")

	var b strings.Builder
	b.WriteString(module)
	var stops, dispatch, ones, writes, touched []string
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
		var one, write, slots []string
		lay := buildLocalLayout(r)
		for _, pc := range slices.Sorted(maps.Keys(needed[index])) {
			body := r.instrs[pc-1].body
			if oneOutcome(body) {
				one = append(one, strconv.Itoa(pc))
			}
			slots = append(slots, strconv.Itoa(pc)+" :> "+touchedSlots(lay.text(pc).body))
			if strings.Contains(body, "!.h") || strings.Contains(body, "GoTimerRestart(") {
				write = append(write, strconv.Itoa(pc))
			}
		}
		fmt.Fprintf(&b, "GoReplaySlots%d == %s\n", index, function(slots))
		touched = append(touched, among+" -> GoReplaySlots"+strconv.Itoa(index)+"[s.pc]")
		ones = append(ones, among+" -> s.pc \\in {"+strings.Join(one, ", ")+"}")
		writes = append(writes, among+" -> s.pc \\in {"+strings.Join(write, ", ")+"}")
	}
	fmt.Fprintf(&b, "GoReplayStop(s) == s.f # \"\" \\/ s.x # \"\" \\/ (CASE %s)\n", strings.Join(stops, " [] "))
	fmt.Fprintf(&b, "GoReplayRun(s) == CASE %s\n", strings.Join(dispatch, " [] "))
	same := "a = b"
	if p.wides || p.unknowns {
		same = "GoReplaySame(a, b)"
	}
	fmt.Fprintf(&b, "GoReplaySame(a, b) == ToString(a) = ToString(b)\nGoReplaySameHeap(a, b) == %s\n", same)
	b.WriteString("\\* The instructions with one outcome, and those that may write an object.\n")
	fmt.Fprintf(&b, "GoReplayTouched(s) == CASE %s\n", strings.Join(touched, " [] "))
	fmt.Fprintf(&b, "GoReplayOne(s) == CASE %s\nGoReplayWrites(s) == CASE %s\n", strings.Join(ones, " [] "), strings.Join(writes, " [] "))
	// The checker goes through the states the steps start in. An instruction may
	// read the state itself, as one that compares times asks where the other
	// callers are.
	// A step changes little, and the checker takes long to read a value. So
	// each value is written once, and so is each part of one.
	b.WriteString("VARIABLE goReplayAt\n")
	values := shared{names: map[string]string{}, out: &b}
	var lines []string
	for _, state := range states {
		var fields []string
		for _, v := range variables {
			fields = append(fields, v+" |-> "+values.name(state[v]))
		}
		lines = append(lines, "["+strings.Join(fields, ", ")+"]")
	}
	b.WriteString("GoReplayStates == <<" + strings.Join(lines, ",\n  "))
	b.WriteString(">>\nGoReplaySteps == <<")
	for i, step := range steps {
		if i > 0 {
			b.WriteString(", ")
		}
		var actors []string
		for _, actor := range step.actors {
			actors = append(actors, quote(actor))
		}
		fmt.Fprintf(&b, "<<%d, <<%s>>>>", step.number, strings.Join(actors, ", "))
	}
	b.WriteString(">>\n" + replayOperators)
	var first, next []string
	for _, v := range variables {
		first = append(first, v+" = GoReplayStates[GoReplaySteps[1][1]]."+v)
		next = append(next, v+"' = GoReplayStates[GoReplaySteps[goReplayAt + 1][1]]."+v)
	}
	fmt.Fprintf(&b, `GoReplayInit ==
  /\ goReplayAt = 1
  /\ %s
GoReplayNext ==
  /\ goReplayAt <= Len(GoReplaySteps)
  /\ LET step == GoReplaySteps[goReplayAt] IN PrintT(%s \o ToString(<<step[1], GoReplayStep(GoReplayStates[step[1]], GoReplayStates[step[1] + 1], step[2])>>))
  /\ goReplayAt' = goReplayAt + 1
  /\ IF goReplayAt = Len(GoReplaySteps) THEN UNCHANGED goData ELSE
     /\ %s
====
`, strings.Join(first, "\n  /\\ "), quote(replayMark), strings.Join(next, "\n     /\\ "))
	return b.String()
}

// shared writes a definition for each value, by its text.
type shared struct {
	names map[string]string
	out   *strings.Builder
}

// name gives the text that stands for a value: its own where that is short, or
// the name of a definition made of its parts.
func (d shared) name(value string) string {
	value = strings.TrimSpace(value)
	if len(value) < 24 || value[0] == '"' {
		return readable(value)
	}
	if name, ok := d.names[value]; ok {
		return name
	}
	text := readable(value)
	for _, form := range []struct{ open, end, between, arrow string }{{"<<", ">>", ",", ""}, {"[", "]", ",", "|->"}, {"(", ")", "@@", ":>"}} {
		body, ok := strings.CutPrefix(value, form.open)
		if !ok || !strings.HasSuffix(body, form.end) || tla.Closing(value, 0) != len(value)-1 {
			continue
		}
		var parts []string
		for part := range tla.Split(strings.TrimSuffix(body, form.end), form.between) {
			if form.arrow == "" {
				parts = append(parts, d.name(part))
				continue
			}
			key, holds, ok := tla.Cut(part, form.arrow)
			if !ok {
				parts = nil
				break
			}
			parts = append(parts, readable(strings.TrimSpace(key))+" "+form.arrow+" "+d.name(holds))
		}
		if parts != nil {
			separator := form.between + " "
			if form.between == "@@" {
				separator = " @@ "
			}
			text = form.open + strings.Join(parts, separator) + form.end
		}
	}
	name := "GoReplayValue" + strconv.Itoa(len(d.names)+1)
	d.names[value] = name
	fmt.Fprintf(d.out, "%s == %s\n", name, text)
	return name
}

// readable writes the least integer of the checker, which it prints and cannot
// read, as a difference. A text that has the same digits stays.
func readable(state string) string {
	const least = "-2147483648"
	out := edits{text: state}
	for i := 0; i < len(state); i++ {
		switch {
		case state[i] == '"':
			i = tla.SkipString(state, i)
		case strings.HasPrefix(state[i:], least):
			out.replace(i, i+len(least), "(-2147483647 - 1)")
			i += len(least) - 1
		}
	}
	return out.result()
}

// replayOperators take one step again. A state t holds the record s the
// instructions work on, the callers that have still to run in the step, and
// whether the next one begins, as an instruction at a synchronization point
// runs only as the first of its step.
//
// Two ways through a step may leave the same memory, as where either of two
// waiting callers goes on. So a way counts only if it leaves all that the step
// did: who is woken and with what, and what the goroutines it started hold.
//
// The front of the search is every state the instructions so far can lead to,
// and the path is read back from the state the step ended in. Each is kept
// behind its text, and texts are compared: the checker fails where it has to
// compare or order a number and a text, and one slot may hold either. An object
// holds values of one kind in one place, unless the program has integers past 32
// bits or values the check does not know, so objects are otherwise compared as
// they are. The text
// of a state takes long to write, so a state that is alone, as most are, goes
// without.
const replayOperators = `GoReplayKeyed(states) == {<<ToString(t), t>> : t \in states}
GoReplayBegin(from, s, actor) == [s EXCEPT !.l = from.goLocals[actor], !.pc = from.goPC[actor], !.a = from.goAlloc[actor], !.me = actor]
GoReplayMet(to, s) == s.pc = to.goPC[s.me] /\ GoReplaySame(s.l, to.goLocals[s.me])
GoReplayRest(t) == ~t.go /\ GoReplayStop(t.s)
GoReplayLast(t) == t.left = <<>> \/ t.s.f # "" \/ t.s.x # ""
GoReplayDone(to, t) ==
  /\ GoReplayRest(t) /\ GoReplayLast(t) /\ GoReplayMet(to, t.s) /\ t.s.f = to.goFatal /\ t.s.x = to.goStop
  /\ GoReplaySameHeap(t.s.h, to.goHeap) /\ GoReplaySame(t.s.k, to.goWake) /\ GoReplaySame(t.s.w, to.goRanged)
  /\ \A g \in DOMAIN t.s.n : g \in DOMAIN to.goLocals /\ GoReplaySame(t.s.n[g], to.goLocals[g])
GoReplayNexts(from, to, t, alone) ==
  IF ~GoReplayRest(t) THEN
    IF alone /\ GoReplayOne(t.s) THEN {<<"", [s |-> CHOOSE s \in GoReplayRun(t.s) : TRUE, left |-> t.left, go |-> FALSE]>>}
    ELSE GoReplayKeyed({[s |-> s, left |-> t.left, go |-> FALSE] : s \in GoReplayRun(t.s)})
  ELSE IF GoReplayLast(t) \/ ~GoReplayMet(to, t.s) THEN {}
  ELSE GoReplayKeyed({[s |-> GoReplayBegin(from, t.s, Head(t.left)), left |-> Tail(t.left), go |-> TRUE]})
RECURSIVE GoReplayWalk(_, _, _, _)
GoReplayWalk(from, to, front, fuel) ==
  LET met == {e \in front : GoReplayDone(to, e[2])} IN
  IF met # {} THEN <<CHOOSE e \in met : TRUE>>
  ELSE IF fuel = 0 \/ front = {} \/ Cardinality(front) > 1000 THEN <<>>
  ELSE LET rest == GoReplayWalk(from, to, UNION {GoReplayNexts(from, to, e[2], Cardinality(front) = 1) : e \in front}, fuel - 1) IN
    IF rest = <<>> THEN <<>>
    ELSE <<IF Cardinality(front) = 1 THEN CHOOSE e \in front : TRUE
           ELSE CHOOSE e \in front : \E n \in GoReplayNexts(from, to, e[2], FALSE) : n[1] = Head(rest)[1]>> \o rest
GoReplaySlot(l, at) ==
  IF Len(at) = 1 THEN <<at[1], IF at[1] \in DOMAIN l THEN l[at[1]] ELSE "">>
  ELSE IF at[1] = 0 THEN <<0, 0, "", l>>
  ELSE IF at[1] \notin DOMAIN l THEN <<at[1], at[2], "", <<>>>>
  ELSE IF at[2] = 0 THEN <<at[1], 0, "", l[at[1]]>>
  ELSE IF at[2] \notin DOMAIN l[at[1]] THEN <<at[1], at[2], "", <<>>>>
  ELSE <<at[1], at[2], l[at[1]][1], l[at[1]][at[2]]>>
GoReplayObjects(old, new) == LET keys == {k \in DOMAIN new : k \notin DOMAIN old \/ ~GoReplaySameHeap(old[k], new[k])} IN [k \in keys |-> new[k]]
GoReplayTold(path, i) == LET t == path[i - 1][2].s u == path[i][2].s IN
  <<t.me, t.pc, IF GoReplayWrites(t) THEN GoReplayObjects(t.h, u.h) ELSE <<>>, IF t.me = u.me THEN LET at == GoReplayTouched(t) IN [n \in 1..Len(at) |-> GoReplaySlot(u.l, at[n])] ELSE <<>>>>
GoReplayStep(from, to, actors) ==
  LET first == [h |-> from.goHeap, l |-> from.goLocals[actors[1]], pc |-> from.goPC[actors[1]], a |-> from.goAlloc[actors[1]], w |-> from.goRanged, f |-> from.goFatal, x |-> from.goStop, k |-> from.goWake,
                me |-> actors[1], n |-> <<>>, y |-> {a \in DOMAIN from.goPC : from.goPC[a] # -1}]
      path == GoReplayWalk(from, to, GoReplayKeyed({[s |-> first, left |-> Tail(actors), go |-> TRUE]}), 20000) IN
  [i \in 1..(IF path = <<>> THEN 0 ELSE Len(path) - 1) |-> GoReplayTold(path, i + 1)]
`

// oneOutcome reports an instruction that leads to one state, whichever way its
// conditions go.
func oneOutcome(body string) bool {
	for strings.HasPrefix(body, "IF ") {
		_, then, next, ok := tla.SplitIf(body)
		if !ok || !oneOutcome(then) {
			return false
		}
		body = next
	}
	if strings.HasPrefix(body, "GoPanic(") {
		return tla.Closing(body, len("GoPanic")) == len(body)-1
	}
	_, ok := tla.SingleState(body)
	return ok
}

// touchedSlots lists the slots that an instruction may write: a key where locals
// are one map, a depth and an index where they are a sequence for each call.
func touchedSlots(body string) string {
	var slots []string
	add := func(slot string) {
		if !slices.Contains(slots, slot) {
			slots = append(slots, slot)
		}
	}
	for i := 0; i < len(body); i++ {
		if body[i] == '"' {
			i = tla.SkipString(body, i)
			continue
		}
		if !strings.HasPrefix(body[i:], "!.l") {
			continue
		}
		at := i + len("!.l")
		if key, _, ok := flatIndexAt(body, at); ok {
			add("<<" + quote(key) + ">>")
		} else if depth, next, ok := numericIndexAt(body, at); ok {
			index, _, _ := numericIndexAt(body, next)
			add(fmt.Sprintf("<<%d, %d>>", depth, index))
		} else {
			add("<<0, 0>>")
		}
	}
	return "<<" + strings.Join(slots, ", ") + ">>"
}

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
		// A goroutine's instructions name the one that runs them.
		if len(f.lay.r.runners()) > 1 || strings.Contains(body, "self") {
			body = "LET self == s.me IN " + body
		}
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
			in := Ran{Actor: actor, PC: pc, Heap: fields[2]}
			for _, slot := range elements(fields[3]) {
				in.Locals = append(in.Locals, ranSlot(elements(slot)))
			}
			ran = append(ran, in)
		}
		if ran != nil {
			steps[number] = ran
		}
	}
	return steps
}

func ranSlot(told []string) RanSlot {
	switch len(told) {
	case 2:
		key, _ := tla.Unquote(told[0])
		return RanSlot{Key: key, Value: told[1]}
	case 4:
		depth, _ := strconv.Atoi(told[0])
		index, _ := strconv.Atoi(told[1])
		return RanSlot{Depth: depth, Index: index, Call: told[2], Value: told[3]}
	}
	return RanSlot{}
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
