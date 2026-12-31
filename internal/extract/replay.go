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
// up from the code could be wrong. So the checker is asked: it searches for every
// way from the state before a step to the state after it, on which each
// instruction is a step of its own, and prints what each one wrote. Two ways may
// end alike, as where either of two ready channels has a select go on and both
// cases do the same. The states then do not say which one it was.

// Ran is one instruction on a way that a step of a trace may have taken. It leads
// from one point of the step to another: WayStart is where the step began and
// WayEnd where it ended. A step with one way has one instruction from each point.
// Heap has the objects it changed, as the checker prints a function from their
// names to what they hold after it. Locals has the slots it may have written.
type Ran struct {
	From, To int
	Actor    string
	PC       int
	Heap     string
	Locals   []RanSlot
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

// The points where each way through a step starts and ends.
const (
	WayStart = iota
	WayEnd
)

const (
	// replayMark starts each line the checker prints, for an instruction or, with
	// replayEnd, for the end of a step.
	replayMark = "GoReplay "
	replayEnd  = "GoReplayed "
	// replayFirst stands for the state a step begins in.
	replayFirst = "<<0, 0>>"
	// ReplayConfig is the config of the module Replay gives.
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
// caller takes one. actions names the step to each state, as the checker does. It
// leaves out a step whose instructions it does not find.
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
		if slices.ContainsFunc(step.actors, func(actor string) bool {
			r, at := p.routineOf(actor), pcs[i-1][actor]
			return r == nil || at < 1 || at > len(r.instrs)
		}) {
			continue
		}
		for _, actor := range step.actors {
			r, at := p.routineOf(actor), pcs[i-1][actor]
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
	// The instructions are those of the search, with the marks of the log.
	b.WriteString(p.marks.Start())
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
	var begin []string
	for _, v := range variables {
		begin = append(begin, v+" = GoReplayFrom(goReplayAt)."+v)
	}
	fmt.Fprintf(&b, `GoReplayInit ==
  /\ goReplayAt \in 1..Len(GoReplaySteps) /\ goReplayGo = TRUE /\ goReplayId = %s
  /\ goReplayT = GoReplayFirst(goReplayAt) /\ goReplayLeft = Tail(GoReplaySteps[goReplayAt][3])
  /\ %s
GoReplayNext ==
  IF GoReplayDone THEN PrintT(%s \o ToString(<<GoReplaySteps[goReplayAt][1], goReplayId>>)) /\ FALSE
  ELSE GoReplayBegin \/ GoReplayInstruction
====
`, replayFirst, strings.Join(begin, "\n  /\\ "), quote(replayEnd))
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

// replayOperators take the steps again, each from its own initial state. goReplayT
// is the record the instructions work on, in the step at goReplayAt. goReplayLeft
// has the callers that have still to run in it, and goReplayGo is TRUE where the
// next instruction is the first of a caller, which alone may be one at a
// synchronization point. goReplayId stands for the record the last instruction
// left: two hashes of 32 bits, which the checker works out from the value alone,
// so ways that come to one record go on as one. The checker prints for each
// instruction what stands for the record after it and before it, the number of
// the step, who ran it, its program counter, the objects it may have written, and
// the slots.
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
// hold.
//
// Values are compared by their texts where the checker might have to compare a
// number and a text, at which it fails. One slot may hold either. An object holds
// values of one kind in one place, unless the program has integers past 32 bits
// or values the check does not know.
const replayOperators = `VARIABLES goReplayT, goReplayGo, goReplayLeft, goReplayId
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
        /\ goReplayId' = <<TLCFP(goReplayT'), TLCFP(<<goReplayT', "again">>)>>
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
		what := fmt.Sprintf("<<%s, %s, %s, %s>>", body, writtenObjects(body), touchedSlots(body), boolText(in.stop != nil))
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

// Replayed reads what the checker printed for the module of Replay: the
// instructions on every way through each step, by its number. all says that the
// checker went through all there is. Where it was cut off, a step that may have
// more ways is left out, and so is one it found no way through.
func Replayed(printed []byte, all bool) map[int][]Ran {
	type point struct {
		step int
		id   string
	}
	type instruction struct {
		from, to point
		Ran
	}
	into := map[point][]instruction{}
	ends, went := map[point]bool{}, map[point]bool{}
	var points []point
	var last point
	for line := range strings.Lines(string(printed)) {
		text, ok := tla.Unquote(strings.TrimSpace(line))
		if !ok {
			continue
		}
		if end, ok := strings.CutPrefix(text, replayEnd); ok {
			if fields := elements(end); len(fields) == 2 {
				if in := numbers(fields[:1]); in != nil {
					ends[point{in[0], fields[1]}] = true
				}
			}
		} else if one, ok := strings.CutPrefix(text, replayMark); ok {
			fields := elements(one)
			if len(fields) != 7 {
				continue
			}
			in := numbers([]string{fields[2], fields[4]})
			actor, ok := tla.Unquote(fields[3])
			if len(in) != 2 || !ok {
				continue
			}
			it := instruction{from: point{in[0], fields[1]}, to: point{in[0], fields[0]}, Ran: Ran{Actor: actor, PC: in[1], Heap: fields[5]}}
			for _, slot := range elements(fields[6]) {
				it.Locals = append(it.Locals, ranSlot(elements(slot)))
			}
			if into[it.to] == nil {
				points = append(points, it.to)
			}
			into[it.to] = append(into[it.to], it)
			went[it.from], last = true, it.from
		}
	}
	unsure := map[int]bool{}
	if !all {
		// It may have been about to go on from a point, or to go another way
		// from the last.
		unsure[last.step] = true
		for _, at := range points {
			if !went[at] && !ends[at] {
				unsure[at.step] = true
			}
		}
	}
	steps := map[int][]Ran{}
	number := map[point]int{}
	var next []point
	for _, at := range points {
		if ends[at] && !unsure[at.step] {
			number[at] = WayEnd
			next = append(next, at)
		}
	}
	for made := WayEnd; len(next) > 0; next = next[1:] {
		for _, it := range into[next[0]] {
			if _, ok := number[it.from]; !ok {
				number[it.from] = WayStart
				if it.from.id != replayFirst {
					made++
					number[it.from] = made
				}
				next = append(next, it.from)
			}
			it.From, it.To = number[it.from], number[it.to]
			steps[it.to.step] = append(steps[it.to.step], it.Ran)
		}
	}
	for _, ran := range steps {
		slices.Reverse(ran)
	}
	return steps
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
