package extract

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.kenn.io/go2tla/internal/tla"
)

// A counterexample has the states before and after each step, and a step runs
// every instruction from one synchronization point to the next. Which of them
// ran, and which one made a change, the states do not say, and an answer made
// up from the code could be wrong. So the checker is asked: it searches for a way
// from the first state of the trace to its last, on which each instruction is a
// step of its own, and prints what each one wrote. Each has a number, and tells
// that of the one before it, so the way is read back from its end.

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
	// replayMark starts each line the checker prints, for an instruction or, with
	// replayEnd, for the end of a step.
	replayMark = "GoReplay "
	replayEnd  = "GoReplayed "
	// ReplayConfig is the config of the module Replay gives. Two ways to one state
	// go on as one, whatever numbers they have.
	ReplayConfig = "INIT GoReplayInit\nNEXT GoReplayNext\nVIEW GoReplayView\nCHECK_DEADLOCK FALSE\n"
)

// replayed is one step of a trace to take again.
type replayed struct {
	// number counts the steps from 1, the one after the initial state.
	number int
	// actors are the callers that run in it, one after another.
	actors []string
}

// Replay gives the module that takes the steps of a trace again from the one to
// the state at from up to the one before to, or "" where no caller takes one.
// actions names the step to each state, as the checker does.
func (p *Program) Replay(actions []string, states []map[string]string, from, to int) string {
	var steps []replayed
	pcs := make([]map[string]int, len(states))
	for i, state := range states {
		pcs[i] = counters(state["goPC"])
	}
	// The instructions each routine may run, by its index.
	needed := map[int]map[int]bool{}
	for i := max(1, from); i < to; i++ {
		step := replayed{number: i}
		if actor, _ := p.Action(actions[i]); actor != "" {
			step.actors = []string{actor}
		} else if actions[i] == StartStep {
			for _, stop := range p.Starts() {
				step.actors = append(step.actors, stop.Actor)
			}
		}
		for _, actor := range step.actors {
			r, at := p.routineOf(actor), pcs[i-1][actor]
			if r == nil || at < 1 || at > len(r.instrs) {
				return ""
			}
			if needed[r.index] == nil {
				needed[r.index] = map[int]bool{}
			}
			for _, pc := range p.between(r, at, pcs[i][actor]) {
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
	var dispatch []string
	for _, index := range slices.Sorted(maps.Keys(needed)) {
		var names []string
		for _, runner := range p.routines[index].runners() {
			names = append(names, quote(runner))
		}
		dispatch = append(dispatch, "s.me \\in {"+strings.Join(names, ", ")+"} -> "+replayName(index)+"(s)")
	}
	fmt.Fprintf(&b, "GoReplayRun(s) == CASE %s\n", strings.Join(dispatch, " [] "))
	same := "a = b"
	if p.wides || p.unknowns {
		same = "GoReplaySame(a, b)"
	}
	fmt.Fprintf(&b, "GoReplaySame(a, b) == ToString(a) = ToString(b)\nGoReplaySameHeap(a, b) == %s\n", same)
	// The checker goes through the states the steps start in. An instruction may
	// read the state itself, as one that compares times asks where the other
	// callers are.
	// A step changes little, and the checker takes long to read a value. So
	// each value is written once, and so is each part of one.
	b.WriteString("VARIABLE goReplayAt\n")
	values := shared{names: map[string]string{}, out: &b}
	var lines []string
	first, last := steps[0].number-1, steps[len(steps)-1].number
	for _, state := range states[first : last+1] {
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
		fmt.Fprintf(&b, "<<%d, %d, <<%s>>>>", step.number, step.number-first, strings.Join(actors, ", "))
	}
	b.WriteString(">>\n" + replayOperators)
	var begin, next []string
	for _, v := range variables {
		begin = append(begin, v+" = GoReplayStates[GoReplaySteps[1][2]]."+v)
		next = append(next, v+"' = GoReplayStates[GoReplaySteps[goReplayAt + 1][2]]."+v)
	}
	fmt.Fprintf(&b, `GoReplayInit ==
  /\ goReplayAt = 1 /\ goReplayGo = TRUE /\ goReplayId = 0 /\ TLCSet(GoReplayCount, 0)
  /\ goReplayT = GoReplayFirst(1) /\ goReplayLeft = Tail(GoReplaySteps[1][3])
  /\ %s
GoReplayOn ==
  /\ PrintT(%s \o ToString(<<GoReplaySteps[goReplayAt][1], goReplayId>>))
  /\ goReplayAt' = goReplayAt + 1 /\ goReplayGo' = TRUE /\ UNCHANGED goReplayId
  /\ IF goReplayAt = Len(GoReplaySteps) THEN goReplayT' = [pc |-> 0] /\ goReplayLeft' = <<>> /\ UNCHANGED goData /\ TLCSet("exit", TRUE) ELSE
     /\ goReplayT' = GoReplayFirst(goReplayAt + 1) /\ goReplayLeft' = Tail(GoReplaySteps[goReplayAt + 1][3])
     /\ %s
GoReplayNext == goReplayAt <= Len(GoReplaySteps) /\ (IF GoReplayDone THEN GoReplayOn ELSE GoReplayBegin \/ GoReplayInstruction)
====
`, strings.Join(begin, "\n  /\\ "), quote(replayEnd), strings.Join(next, "\n     /\\ "))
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

// replayOperators take the steps again. goReplayT is the record the instructions
// work on, in the step at goReplayAt. goReplayLeft has the callers that have still
// to run in it, and goReplayGo is TRUE where the next instruction is the first of
// a caller, which alone may be one at a synchronization point. goReplayId is the
// number of the last instruction. The checker prints for each its number, that of
// the one before it, the number of the step, who ran it, its program counter, the
// objects it may have written, and the slots.
//
// The variables of the state hold what they do where the step starts. An
// instruction may read them, as one that compares times asks where the other
// callers are.
//
// What an instruction does is <<the states it leads to, the objects it may write,
// the slots it may write, whether it is at a synchronization point>>. Among the
// objects, "+" stands for one it makes, and "*" for any.
//
// Two ways through a step may leave the same memory, as where either of two
// waiting callers goes on. So a way counts only if it leaves all that the step
// did: who is woken and with what, which goroutines it started, and what they
// hold. Of two ways that leave all of that alike it takes one.
//
// Values are compared by their texts where the checker might have to compare a
// number and a text, at which it fails. One slot may hold either. An object holds
// values of one kind in one place, unless the program has integers past 32 bits
// or values the check does not know.
const replayOperators = `VARIABLES goReplayT, goReplayGo, goReplayLeft, goReplayId
GoReplayView == <<goReplayAt, goReplayT, goReplayGo, goReplayLeft>>
GoReplayCount == 1000100
GoReplayFrom(at) == GoReplayStates[GoReplaySteps[at][2]]
GoReplayTo == GoReplayStates[GoReplaySteps[goReplayAt][2] + 1]
GoReplayFirst(at) == LET from == GoReplayFrom(at) me == GoReplaySteps[at][3][1] IN
  [h |-> from.goHeap, l |-> from.goLocals[me], pc |-> from.goPC[me], a |-> from.goAlloc[me], w |-> from.goRanged, f |-> from.goFatal, x |-> from.goStop, k |-> from.goWake,
   me |-> me, n |-> <<>>, y |-> {g \in DOMAIN from.goPC : from.goPC[g] # -1}]
GoReplayMet == ~goReplayGo /\ goReplayT.pc = GoReplayTo.goPC[goReplayT.me] /\ GoReplaySame(goReplayT.l, GoReplayTo.goLocals[goReplayT.me])
GoReplayDone ==
  /\ GoReplayMet /\ (goReplayLeft = <<>> \/ goReplayT.f # "" \/ goReplayT.x # "")
  /\ goReplayT.f = GoReplayTo.goFatal /\ goReplayT.x = GoReplayTo.goStop
  /\ DOMAIN goReplayT.n = {g \in DOMAIN GoReplayTo.goPC : GoReplayTo.goPC[g] # -1} \ goReplayT.y
  /\ GoReplaySameHeap(goReplayT.h, GoReplayTo.goHeap) /\ GoReplaySame(goReplayT.k, GoReplayTo.goWake) /\ GoReplaySame(goReplayT.w, GoReplayTo.goRanged)
  /\ \A g \in DOMAIN goReplayT.n : GoReplaySame(goReplayT.n[g], GoReplayTo.goLocals[g])
GoReplaySlot(l, at) ==
  IF Len(at) = 1 THEN <<at[1], IF at[1] \in DOMAIN l THEN l[at[1]] ELSE "">>
  ELSE IF at[1] = 0 THEN <<0, 0, "", l>>
  ELSE IF at[1] \notin DOMAIN l THEN <<at[1], at[2], "", <<>>>>
  ELSE IF at[2] = 0 THEN <<at[1], 0, "", l[at[1]]>>
  ELSE IF at[2] \notin DOMAIN l[at[1]] THEN <<at[1], at[2], "", <<>>>>
  ELSE <<at[1], at[2], l[at[1]][1], l[at[1]][at[2]]>>
GoReplayObjects(ids, old, new) ==
  IF ids = {} THEN <<>>
  ELSE [k \in (IF "*" \in ids THEN DOMAIN new ELSE (ids \cap DOMAIN new) \cup (IF "+" \in ids THEN DOMAIN new \ DOMAIN old ELSE {})) |-> new[k]]
GoReplayInstruction ==
  /\ goReplayT.f = "" /\ goReplayT.x = ""
  /\ \E run \in {GoReplayRun(goReplayT)} :
     /\ run[4] => goReplayGo
     /\ \E s \in run[1] :
        /\ goReplayT' = s
        /\ TLCSet(GoReplayCount, TLCGet(GoReplayCount) + 1) /\ goReplayId' = TLCGet(GoReplayCount)
        /\ PrintT("GoReplay " \o ToString(<<goReplayId', goReplayId, GoReplaySteps[goReplayAt][1], goReplayT.me, goReplayT.pc, GoReplayObjects(run[2], goReplayT.h, s.h), [n \in 1..Len(run[3]) |-> GoReplaySlot(s.l, run[3][n])]>>))
  /\ goReplayGo' = FALSE
  /\ UNCHANGED <<goReplayAt, goReplayLeft, goData>>
GoReplayBegin ==
  /\ goReplayLeft # <<>> /\ GoReplayMet
  /\ LET from == GoReplayFrom(goReplayAt) me == Head(goReplayLeft) IN
     goReplayT' = [goReplayT EXCEPT !.l = from.goLocals[me], !.pc = from.goPC[me], !.a = from.goAlloc[me], !.me = me]
  /\ goReplayGo' = TRUE /\ goReplayLeft' = Tail(goReplayLeft)
  /\ UNCHANGED <<goReplayAt, goReplayId, goData>>
`

// writtenObjects gives the set of the objects an instruction may write.
func writtenObjects(body string) string {
	if strings.Contains(body, "GoTimerRestart(") {
		return `{"*"}`
	}
	ids := map[string]bool{}
	for i := 0; i < len(body); i++ {
		if body[i] == '"' {
			i = tla.SkipString(body, i)
			continue
		}
		if !strings.HasPrefix(body[i:], "!.h") {
			continue
		}
		at := body[i+len("!.h"):]
		if strings.HasPrefix(at, " = (new :> ") || strings.HasPrefix(at, " = LET made == ") {
			ids[`"+"`] = true
			continue
		}
		// An object named by a slot is known before the instruction runs. Any
		// other expression may have names of the instruction's own, or no value.
		id, _ := indexAt(at, 0)
		if _, whole, ok := flatIndexAt(id, len("s.l")); strings.HasPrefix(id, "s.l[") && ok && whole == len(id) || nestedSlot.MatchString(id) || strings.HasPrefix(id, `"`) {
			ids[id] = true
			continue
		}
		return `{"*"}`
	}
	return "{" + strings.Join(slices.Sorted(maps.Keys(ids)), ", ") + "}"
}

var nestedSlot = regexp.MustCompile(`^s\.l\[\d+\]\[\d+\](?:\.a)?$`)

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
		in, body := f.lay.r.instrs[pc-1], f.lay.text(pc).body
		f.markFrames(body)
		what := fmt.Sprintf("<<%s, %s, %s, %s>>", body, writtenObjects(body), touchedSlots(body), truth(in.stop != nil))
		// A goroutine's instructions name the one that runs them.
		if strings.Contains(body, "self") {
			what = "LET self == s.me IN " + what
		}
		fmt.Fprintf(b, "%s_%d(s) == %s\n", name, pc, what)
	}
	// An instruction that is not there is on no way to where the step ended.
	fmt.Fprintf(b, "%s(s) == ", name)
	writeDispatch(b, "s.pc", list, func(pc int) int { return pc }, func(pc int) string {
		return fmt.Sprintf("(IF s.pc = %d THEN %s_%[1]d(s) ELSE <<{}, {}, <<>>, FALSE>>)", pc, name)
	})
	b.WriteByte('\n')
}

// Replayed reads what the checker printed for the module of Replay, and adds the
// instructions each step ran to steps, by its number. It gives the last step the
// checker found a way through, or 0.
func Replayed(printed []byte, steps map[int][]Ran) int {
	type told struct {
		before int
		text   []string
	}
	ran, last, at := map[int]told{}, 0, 0
	for line := range strings.Lines(string(printed)) {
		text, ok := tla.Unquote(strings.TrimSpace(line))
		if !ok {
			continue
		}
		if end, ok := strings.CutPrefix(text, replayEnd); ok {
			if fields := numbers(elements(end)); len(fields) == 2 && fields[0] > last {
				// The first way to the end of a step is the one that goes on.
				last, at = fields[0], fields[1]
			}
		} else if one, ok := strings.CutPrefix(text, replayMark); ok {
			if fields := elements(one); len(fields) == 7 {
				if ids := numbers(fields[:2]); len(ids) == 2 {
					ran[ids[0]] = told{ids[1], fields[2:]}
				}
			}
		}
	}
	way := map[int][]Ran{}
	for ; at > 0; at = ran[at].before {
		fields := ran[at].text
		if fields == nil {
			return 0
		}
		in := numbers([]string{fields[0], fields[2]})
		actor, ok := tla.Unquote(fields[1])
		if len(in) != 2 || !ok {
			return 0
		}
		one := Ran{Actor: actor, PC: in[1], Heap: fields[3]}
		for _, slot := range elements(fields[4]) {
			one.Locals = append(one.Locals, ranSlot(elements(slot)))
		}
		way[in[0]] = append(way[in[0]], one)
	}
	for number, ran := range way {
		slices.Reverse(ran)
		steps[number] = ran
	}
	return last
}

// numbers reads texts that are all numbers, or gives none.
func numbers(texts []string) []int {
	var all []int
	for _, text := range texts {
		n, err := strconv.Atoi(text)
		if err != nil {
			return nil
		}
		all = append(all, n)
	}
	return all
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

// replayNeeds reports a routine that a replay runs, or that an instruction it runs
// may start.
func (p *Program) replayNeeds(r *routine) bool {
	if p.replaying[r.index] != nil {
		return true
	}
	start := "GoStart" + strconv.Itoa(r.index)
	for index, pcs := range p.replaying {
		for pc := range pcs {
			for i, text := 0, p.routines[index].instrs[pc-1].body; ; {
				at := strings.Index(text[i:], start)
				if at < 0 {
					break
				}
				if i += at + len(start); i == len(text) || text[i] < '0' || text[i] > '9' {
					return true
				}
			}
			if strings.Contains(p.routines[index].instrs[pc-1].body, "GoTimerRestart(") {
				return true
			}
		}
	}
	return false
}

// between lists the instructions on the ways a step can go from one program
// counter to another, without a synchronization point in between.
func (p *Program) between(r *routine, from, to int) []int {
	steps := p.traced(r).steps
	seen, before := map[int]bool{}, map[int][]int{}
	for next := []int{from}; len(next) > 0; {
		at := next[len(next)-1]
		next = next[:len(next)-1]
		if at < 1 || at > len(steps) || seen[at] || at != from && r.instrs[at-1].stop != nil {
			continue
		}
		seen[at] = true
		for _, on := range steps[at-1].next {
			before[on] = append(before[on], at)
			next = append(next, on)
		}
	}
	leads := map[int]bool{}
	next := slices.Clone(before[to])
	if seen[to] {
		// The program stopped at this instruction.
		next = append(next, to)
	}
	for len(next) > 0 {
		at := next[len(next)-1]
		next = next[:len(next)-1]
		if leads[at] {
			continue
		}
		leads[at] = true
		next = append(next, before[at]...)
	}
	return slices.Sorted(maps.Keys(leads))
}

func truth(b bool) string {
	if b {
		return "TRUE"
	}
	return "FALSE"
}
