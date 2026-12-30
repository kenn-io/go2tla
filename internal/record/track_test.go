package record

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"
)

// Probes of the hand-built plans below.
const (
	root = iota + 1
	lock
	unlock
	branch
	loop
	helper
	other
	deferred
	call // consecutive sites for calls to the same helper
)

// guarded is two actors that each lock, write and unlock:
//
//	1 --Lock--> 2 --write--> 3 --Unlock--> 4 --return--> 0
func guarded() *Plan {
	actor := func(name string, n int) Actor {
		step := func(s, text string, from, to int) Step {
			return Step{Action: "Actor" + string(rune('0'+n)) + "Step" + s, From: from, To: to, Pos: "box.go:" + s, Text: text}
		}
		return Actor{
			Name: name, Start: 1, Root: root,
			Steps: []Step{step("1", "Lock", 1, 2), step("2", "write", 2, 3), step("3", "Unlock", 3, 4), step("4", "return", 4, 0)},
			Marks: []Mark{
				{Site: lock, Kind: Sync, Frame: 1, Steps: []int{0}, Starts: []int{1}},
				{Site: unlock, Kind: Sync, Frame: 1, Steps: []int{2}, Starts: []int{3}},
			},
		}
	}
	return &Plan{
		Actors: []Actor{actor("A", 1), actor("B", 2)},
		Sites:  map[int]Site{root: {"box.go:1", "add"}, lock: {"box.go:2", "b.mu.Lock()"}, unlock: {"box.go:4", "b.mu.Unlock()"}},
	}
}

// follow feeds events to a tracker and fails the test on an error.
func follow(t testing.TB, tr *Tracker, actor string, events ...Event) (stops []bool) {
	t.Helper()
	for _, e := range events {
		stop, err := tr.Event(actor, e)
		if err != nil {
			t.Fatalf("%s %+v: %v", actor, e, err)
		}
		stops = append(stops, stop)
	}
	return stops
}

// Decode the observation the checker receives, independently of the
// recorder's in-memory counters and marks.
type observation struct {
	Action string
	State  struct {
		GoPC                 map[string]int
		GoFatal              *string
		GoDeferred, GoResult map[string]any
	}
}

func observe(t testing.TB, line Line) observation {
	t.Helper()
	var got observation
	if err := json.Unmarshal([]byte(line.JSON), &got); err != nil {
		t.Fatalf("%s: %v", line.JSON, err)
	}
	return got
}

func actions(t testing.TB, tr *Tracker) []string {
	t.Helper()
	var names []string
	for _, line := range tr.Lines()[1:] {
		names = append(names, observe(t, line).Action)
	}
	return names
}

func checkActions(t testing.TB, tr *Tracker, want ...string) {
	t.Helper()
	if got := actions(t, tr); !slices.Equal(got, want) {
		t.Fatalf("want steps %v, got %v", want, got)
	}
}

func mismatch(t testing.TB, err error) *Failure {
	t.Helper()
	failure, ok := errors.AsType[*Failure](err)
	if !ok || failure.Kind != "mismatch" {
		t.Fatalf("want a mismatch, got %v", err)
	}
	return failure
}

// A trace names every step, including steps between probes. Each line
// carries every caller's current counter and the observations of the plan.
func checkTrace(t testing.TB, first, second, observation string) {
	t.Helper()
	plan := guarded()
	plan.Actors[0].Name, plan.Actors[1].Name = first, second
	plan.Observe = map[string]any{"goFatal": observation}
	tr := NewTracker(plan)
	at := map[string]int{first: 1, second: 1}
	check := func(line Line, actor, action string) {
		got := observe(t, line)
		if line.Actor != actor || got.Action != action || !maps.Equal(got.State.GoPC, at) ||
			got.State.GoFatal == nil || *got.State.GoFatal != observation {
			t.Fatalf("want %q %q at %v with goFatal %q, got %+v", actor, action, at, observation, line)
		}
	}
	check(tr.Lines()[0], "", "")
	for i, actor := range []string{first, second} {
		start := len(tr.Lines())
		stops := follow(t, tr, actor, Event{Op: "enter", Site: root},
			Event{Op: "before", Site: lock}, Event{Op: "after", Site: lock},
			Event{Op: "before", Site: unlock}, Event{Op: "after", Site: unlock},
			Event{Op: "leave", Site: root})
		if err := tr.Returned(actor); err != nil {
			t.Fatal(err)
		}
		lines := tr.Lines()[start:]
		if len(lines) != 4 || !slices.Equal(stops, []bool{false, true, false, true, false, false}) {
			t.Fatalf("want four steps and stops before Lock and Unlock, got %v, %v", lines, stops)
		}
		if lines[1].Pos != "box.go:2" || lines[1].Text != "write" {
			t.Errorf("want the write's position and text, got %+v", lines[1])
		}
		for j, pc := range []int{2, 3, 4, 0} {
			at[actor] = pc
			check(lines[j], actor, fmt.Sprintf("Actor%dStep%d", i+1, j+1))
		}
	}
	before := len(tr.Lines())
	tr.Finish()
	end := tr.Lines()[before:]
	if len(end) != 1 || strings.Contains(end[0].JSON, `"action"`) || end[0].Text != "the run ends" {
		t.Fatalf("want a last line naming no step, got %+v", end)
	}
	check(end[0], "", "")
}

func TestStepsBetweenTwoEventsAreWrittenOut(t *testing.T) {
	checkTrace(t, "A", "B", "")
}

// Each true condition must account for the work before the next
// probe. The final false condition exits without another body step.
func checkLoop(t testing.TB, turns int) {
	t.Helper()
	a := Actor{
		Name: "A", Start: 1, Root: root,
		Steps: []Step{
			{Action: "turn", From: 1, To: 2}, {Action: "yes", From: 2, To: 3},
			{Action: "no", From: 2, To: 0}, {Action: "work", From: 3, To: 1},
		},
		Marks: []Mark{
			{Site: loop, Kind: Turn, Frame: 1, Steps: []int{0}},
			{Site: branch, Kind: Cond, Frame: 1, Steps: []int{1, 2}},
		},
	}
	tr := NewTracker(&Plan{Actors: []Actor{a}, Sites: map[int]Site{branch: {"box.go:3", "b.ok"}}})
	follow(t, tr, "A", Event{Op: "enter", Site: root})
	for i := 0; i <= turns; i++ {
		follow(t, tr, "A", Event{Op: "turn", Site: loop}, Event{Op: "cond", Site: branch, Value: i < turns})
	}
	follow(t, tr, "A", Event{Op: "leave", Site: root})
	want := slices.Repeat([]string{"turn", "yes", "work"}, turns)
	checkActions(t, tr, append(want, "turn", "no")...)
}

func TestConditionTakesTheStepForItsValue(t *testing.T) {
	checkLoop(t, 1)
}

// The probe identifies the path only if exactly one way reaches it.
func checkUnlock(t testing.TB, plan *Plan, op, kind string, want ...string) {
	t.Helper()
	tr := NewTracker(plan)
	follow(t, tr, "A", Event{Op: "enter", Site: root})
	stop, err := tr.Event("A", Event{Op: op, Site: unlock})
	if kind == "" {
		if err != nil || stop != (op == "before") {
			t.Fatalf("%s Unlock: stop=%t, err=%v", op, stop, err)
		}
		if stop {
			follow(t, tr, "A", Event{Op: "after", Site: unlock})
		}
		follow(t, tr, "A", Event{Op: "leave", Site: root})
		checkActions(t, tr, want...)
		return
	}
	f, ok := errors.AsType[*Failure](err)
	if !ok || stop || f.Kind != kind || f.Actor != "A" || f.Pos != "box.go:4" || f.Text != "b.mu.Unlock()" {
		t.Fatalf("want %s at the Unlock, got %t, %v", kind, stop, err)
	}
	if kind == "ambiguous" && !strings.Contains(f.Error(), "A at box.go:4 (b.mu.Unlock()): the probes do not show which way the code went") {
		t.Errorf("missing place or reason for ambiguity: %v", f)
	}
	if len(tr.Lines()) != 1 || tr.at["A"] != 1 {
		t.Errorf("failed probe moved A to %d with steps %v", tr.at["A"], actions(t, tr))
	}
}

func unlockPlan(from int, steps ...Step) *Plan {
	a := Actor{Name: "A", Start: 1, Root: root}
	a.Steps = append(steps, Step{Action: "Unlock", From: from, To: 0})
	a.Marks = []Mark{{Site: unlock, Kind: Sync, Frame: 1, Steps: []int{len(steps)}, Starts: []int{from}}}
	return &Plan{Actors: []Actor{a}, Sites: map[int]Site{unlock: {"box.go:4", "b.mu.Unlock()"}}}
}

func TestTwoWaysToTheNextEventFailTheRunThere(t *testing.T) {
	checkUnlock(t, unlockPlan(4,
		Step{Action: "a", From: 1, To: 2}, Step{Action: "b", From: 1, To: 3},
		Step{Action: "c", From: 2, To: 4}, Step{Action: "d", From: 3, To: 4}), "before", "ambiguous")
}

// A multi-value case can be reached by the first matching value or
// by falling through from the previous case. Only comparisons actually
// made by the switch may appear in the trace.
func checkCasePaths(t testing.TB, n, which int) {
	t.Helper()
	body, fall := n+1, n+2
	a := Actor{Name: "A", Root: root, Start: 1}
	m := Mark{Site: branch, Kind: Turn, Frame: 1, Values: n}
	for pc := 1; pc <= n; pc++ {
		next := pc + 1
		if pc == n {
			next = 0
		}
		m.Steps = append(m.Steps, len(a.Steps))
		a.Steps = append(a.Steps,
			Step{Action: fmt.Sprintf("match%d", pc), From: pc, To: body},
			Step{Action: fmt.Sprintf("skip%d", pc), From: pc, To: next})
	}
	m.Steps = append(m.Steps, len(a.Steps))
	a.Steps = append(a.Steps, Step{Action: "falls", From: fall, To: body}, Step{Action: "return", From: body, To: 0})
	a.Marks = []Mark{m}
	start := func(pc int) *Tracker {
		a.Start = pc
		tr := NewTracker(&Plan{Actors: []Actor{a}})
		follow(t, tr, "A", Event{Op: "enter", Site: root})
		return tr
	}
	var skipped []string
	for i := 1; i <= n; i++ {
		skipped = append(skipped, fmt.Sprintf("skip%d", i))
	}
	turn := Event{Op: "turn", Site: branch, Which: which}
	leave := Event{Op: "leave", Site: root}
	tr := start(1)
	follow(t, tr, "A", turn, leave)
	checkActions(t, tr, append(slices.Clip(skipped[:which-1]), fmt.Sprintf("match%d", which), "return")...)
	tr = start(1)
	follow(t, tr, "A", leave)
	checkActions(t, tr, skipped...)
	tr = start(fall)
	follow(t, tr, "A", turn, leave)
	checkActions(t, tr, "falls", "return")
	_, err := start(1).Event("A", Event{Op: "turn", Site: branch, Which: -1})
	mismatch(t, err)
	if _, err := start(1).Event("A", Event{Op: "turn", Site: branch}); err == nil {
		t.Error("accepted a multi-value case probe without a choice")
	}
}

func TestCaseSaysWhichOfItsValuesMatched(t *testing.T) {
	checkCasePaths(t, 2, 1)
	checkCasePaths(t, 2, 2)
}

// doing is one actor at a Do: it runs the function, or finds it done.
//
//	1 --already done--> 2 --return--> 0
//	1 --runs--> 5 --Setup--> 6 --returned--> 2
func doing() *Plan {
	return &Plan{
		Actors: []Actor{{
			Name: "A", Start: 1, Root: root,
			Steps: []Step{
				{Action: "done", From: 1, To: 2}, {Action: "runs", From: 1, To: 5},
				{Action: "Setup", From: 5, To: 6}, {Action: "returned", From: 6, To: 2},
				{Action: "return", From: 2, To: 0},
			},
			Marks: []Mark{
				{Site: call, Kind: Ran, Frame: 1, Steps: []int{1}},
				{Site: lock, Kind: Sync, Frame: 1, Steps: []int{0, 3}, Starts: []int{1}},
			},
		}},
		Sites: map[int]Site{},
	}
}

// The probe around the function says whether Do ran it. Without that
// probe the Do would end the same either way.
func TestRanDecidesWhichWayADoWent(t *testing.T) {
	for _, ran := range []bool{false, true} {
		tr := NewTracker(doing())
		follow(t, tr, "A", Event{Op: "enter", Site: root}, Event{Op: "before", Site: lock})
		if ran {
			follow(t, tr, "A", Event{Op: "ran", Site: call})
		}
		follow(t, tr, "A", Event{Op: "after", Site: lock}, Event{Op: "leave", Site: root})
		if ran {
			checkActions(t, tr, "runs", "Setup", "returned", "return")
		} else {
			checkActions(t, tr, "done", "return")
		}
	}
}

// One helper can be a sync call in one actor's model and nothing in
// another's. The second actor's probe there is not a step and not a stop.
func TestEventTheFrameDoesNotMarkIsIgnored(t *testing.T) {
	tr := NewTracker(guarded())
	stops := follow(t, tr, "A", Event{Op: "enter", Site: root}, Event{Op: "before", Site: other}, Event{Op: "after", Site: other}, Event{Op: "cond", Site: other, Value: true})
	if stops[1] || len(tr.Lines()) != 1 {
		t.Errorf("want no stop and no line, got stops %v and %d lines", stops, len(tr.Lines()))
	}
}

func TestEventTheFrameMarksButCannotReachIsAMismatch(t *testing.T) {
	// The model has the Lock before the Unlock.
	checkUnlock(t, guarded(), "after", "mismatch")
}

// following is one actor that calls a helper the model follows, then a sync
// call:
//
//	1 --call--> 5 --Lock--> 6 --return--> 2 --Unlock--> 0
func following() *Plan {
	return &Plan{
		Actors: []Actor{{
			Name: "A", Start: 1, Root: root,
			Steps: []Step{
				{Action: "call", From: 1, To: 5}, {Action: "Lock", From: 5, To: 6},
				{Action: "return", From: 6, To: 2}, {Action: "Unlock", From: 2, To: 0},
			},
			Marks: []Mark{
				{Site: call, Kind: Call, Frame: 1, Steps: []int{0}, Enter: helper, Callee: 2, Done: 2},
				{Site: lock, Kind: Sync, Frame: 2, Steps: []int{1}, Starts: []int{5}},
				{Site: unlock, Kind: Sync, Frame: 1, Steps: []int{3}, Starts: []int{2}},
			},
		}},
		Sites: map[int]Site{call: {"box.go:2", "b.lock()"}, lock: {"box.go:9", "b.mu.Lock()"}},
	}
}

func TestCallMustBeFollowedByItsEntry(t *testing.T) {
	tr := NewTracker(following())
	follow(t, tr, "A",
		Event{Op: "enter", Site: root}, Event{Op: "call", Site: call}, Event{Op: "enter", Site: helper},
		Event{Op: "before", Site: lock}, Event{Op: "after", Site: lock}, Event{Op: "leave", Site: helper})
	last := observe(t, tr.Lines()[len(tr.Lines())-1])
	if last.State.GoPC["A"] != 2 || last.Action != "return" {
		t.Errorf("want the return to take the actor back to 2, got %+v", last)
	}
	follow(t, tr, "A", Event{Op: "before", Site: unlock}, Event{Op: "after", Site: unlock}, Event{Op: "leave", Site: root})
	checkActions(t, tr, "call", "Lock", "return", "Unlock")

	// The model follows the call into helper. Code that enters another
	// function there, or none, is not what the model read.
	for name, next := range map[string]Event{
		"another function": {Op: "enter", Site: other},
		"no function":      {Op: "before", Site: unlock},
		// The caller returns with the call never having entered anything.
		"a return": {Op: "leave", Site: root},
	} {
		tr := NewTracker(following())
		follow(t, tr, "A", Event{Op: "enter", Site: root}, Event{Op: "call", Site: call})
		_, err := tr.Event("A", next)
		if failure := mismatch(t, err); failure.Pos != "box.go:2" || !strings.Contains(failure.Message, "did not enter") {
			t.Errorf("%s: want the call named, got %+v", name, failure)
		}
	}
}

// A function with probes can run where the model does not follow it: from
// a call the model leaves alone, or from itself. Nothing in it is a step.
func TestEntryWithNoCallIsNotRead(t *testing.T) {
	tr := NewTracker(following())
	stops := follow(t, tr, "A",
		Event{Op: "enter", Site: root},
		Event{Op: "enter", Site: helper}, Event{Op: "before", Site: lock}, Event{Op: "after", Site: lock},
		Event{Op: "enter", Site: helper}, Event{Op: "leave", Site: helper},
		Event{Op: "after", Site: unlock},
		Event{Op: "leave", Site: helper})
	for i, stop := range stops {
		if stop {
			t.Errorf("event %d stopped the actor inside a call the model does not read", i)
		}
	}
	if len(tr.Lines()) != 1 {
		t.Fatalf("want no step from inside that call, got %v", actions(t, tr))
	}
	// Once it has returned, the actor's own probes count again.
	follow(t, tr, "A", Event{Op: "call", Site: call}, Event{Op: "enter", Site: helper})
	checkActions(t, tr, "call")
}

// returning is one actor whose return runs a deferred Unlock when its defer
// statement ran, and is a plain return when it did not:
//
//	1 --true--> 2 --return--> 0
//	1 --false-> 3 --Lock--> 4 --return (runs the Unlock)--> 0
func returning() *Plan {
	return &Plan{
		Actors: []Actor{{
			Name: "A", Start: 1, Root: root,
			Steps: []Step{
				{Action: "yes", From: 1, To: 2}, {Action: "no", From: 1, To: 3},
				{Action: "early", From: 2, To: 0}, {Action: "Lock", From: 3, To: 4}, {Action: "late", From: 4, To: 0},
			},
			Marks: []Mark{
				{Site: branch, Kind: Cond, Frame: 1, Steps: []int{0, 1}},
				{Site: lock, Kind: Sync, Frame: 1, Steps: []int{3}, Starts: []int{3}},
				{Site: deferred, Kind: Sync, Frame: 1, Steps: []int{2, 4}, Starts: []int{2, 4}, Optional: true},
			},
		}},
		Sites: map[int]Site{},
	}
}

func TestOptionalStepIsAPlainReturnWithoutItsEvent(t *testing.T) {
	for _, flagged := range []bool{false, true} {
		plan := returning()
		if flagged {
			plan.Actors[0].Marks[2].Flag = "goDeferred"
		}
		for _, early := range []bool{false, true} {
			tr := NewTracker(plan)
			follow(t, tr, "A", Event{Op: "enter", Site: root}, Event{Op: "cond", Site: branch, Value: early})
			if !early {
				stops := follow(t, tr, "A", Event{Op: "before", Site: lock}, Event{Op: "after", Site: lock},
					Event{Op: "before", Site: deferred}, Event{Op: "after", Site: deferred})
				if !stops[2] {
					t.Error("want the actor to stop before the deferred Unlock")
				}
			}
			follow(t, tr, "A", Event{Op: "leave", Site: root})
			if early {
				checkActions(t, tr, "yes", "early")
			} else {
				checkActions(t, tr, "no", "Lock", "late")
			}
			// Only the return can state whether the deferred call ran.
			for i, line := range tr.Lines() {
				ran, stated := observe(t, line).State.GoDeferred["A"].(bool)
				if stated != (flagged && i == len(tr.Lines())-1) || stated && ran == early {
					t.Fatalf("defer flag for early=%t, flagged=%t: %s", early, flagged, line.JSON)
				}
			}
		}
	}
}

func TestActorThatNeverEnteredIsUnused(t *testing.T) {
	tr := NewTracker(guarded())
	// It ran some other function that has probes.
	follow(t, tr, "A", Event{Op: "enter", Site: other}, Event{Op: "before", Site: lock}, Event{Op: "leave", Site: other})
	var failure *Failure
	if err := tr.Returned("A"); !errors.As(err, &failure) || failure.Kind != "unused" || failure.Actor != "A" || failure.Text != "add" {
		t.Fatalf("want A reported as never running add, got %v", err)
	}
}

func TestActorThatReturnsEarlyIsAMismatch(t *testing.T) {
	tr := NewTracker(guarded())
	follow(t, tr, "A", Event{Op: "enter", Site: root})
	// Every way out of the model's function passes the Lock.
	_, err := tr.Event("A", Event{Op: "leave", Site: root})
	mismatch(t, err)
}

// A caller may reach the root through another instrumented function.
// Either way, it must run the root exactly once.
func checkRootEntry(t testing.TB, depth int) {
	t.Helper()
	tr := NewTracker(guarded())
	enter := func() error {
		for range depth {
			follow(t, tr, "A", Event{Op: "enter", Site: other}, Event{Op: "before", Site: lock})
		}
		_, err := tr.Event("A", Event{Op: "enter", Site: root})
		return err
	}
	if err := enter(); err != nil {
		t.Fatal(err)
	}
	follow(t, tr, "A", Event{Op: "before", Site: lock}, Event{Op: "after", Site: lock},
		Event{Op: "before", Site: unlock}, Event{Op: "after", Site: unlock}, Event{Op: "leave", Site: root})
	for range depth {
		follow(t, tr, "A", Event{Op: "leave", Site: other})
	}
	if err := tr.Returned("A"); err != nil {
		t.Fatal(err)
	}
	checkActions(t, tr, "Actor1Step1", "Actor1Step2", "Actor1Step3", "Actor1Step4")
	err := enter()
	if f, ok := errors.AsType[*Failure](err); !ok || f.Kind != "twice" || f.Actor != "A" || !strings.Contains(f.Message, "a second time") {
		t.Errorf("want the second run refused as the caller's doing, got %v", err)
	}
}

func TestRootEnteredThroughAnotherFunctionStillCounts(t *testing.T) {
	checkRootEntry(t, 0)
	checkRootEntry(t, 1)
}

func TestWayThatLeadsElsewhereIsNoGap(t *testing.T) {
	plan := unlockPlan(2, Step{Action: "a", From: 1, To: 2}, Step{Action: "b", From: 1, To: 3})
	a := &plan.Actors[0]
	a.Steps = append(a.Steps, Step{Action: "Lock", From: 3, To: 0})
	a.Marks = append(a.Marks, Mark{Site: lock, Kind: Sync, Frame: 1, Steps: []int{3}, Starts: []int{3}})
	checkUnlock(t, plan, "before", "", "a", "Unlock")
	// Naming a step twice still describes one path. A different step
	// from the same counter makes the observation ambiguous.
	a.Marks[0].Steps = []int{2, 2}
	checkUnlock(t, plan, "after", "", "a", "Unlock")
	a.Steps = append(a.Steps, Step{Action: "another", From: 2, To: 0})
	a.Marks[0].Steps = append(a.Marks[0].Steps, 4)
	checkUnlock(t, plan, "after", "ambiguous")
	a.Marks[0].Steps = nil
	checkUnlock(t, plan, "after", "mismatch")
}

// The helper always runs the same probes. Only the calls whose frames
// mark Unlock should stop there and record it.
func checkFrames(t testing.TB, unlocks []bool) {
	t.Helper()
	a := Actor{Name: "A", Start: 1, Root: root}
	// Number each counter by the step that starts there.
	var want []string
	for i, marked := range unlocks {
		frame, site := i+2, call+i
		step := func(action string, mark Mark) {
			name := fmt.Sprintf("%s%d", action, i+1)
			pc := len(a.Steps) + 1
			if mark.Kind != "" {
				mark.Steps = []int{len(a.Steps)}
				if mark.Kind == Sync {
					mark.Starts = []int{pc}
				}
				a.Marks = append(a.Marks, mark)
			}
			a.Steps = append(a.Steps, Step{Action: name, From: pc, To: pc + 1})
			want = append(want, name)
		}
		entry := len(a.Marks)
		step("call", Mark{Site: site, Kind: Call, Frame: 1, Enter: helper, Callee: frame})
		step("Lock", Mark{Site: lock, Kind: Sync, Frame: frame})
		if marked {
			step("Unlock", Mark{Site: unlock, Kind: Sync, Frame: frame})
		}
		step("return", Mark{})
		if i == len(unlocks)-1 {
			a.Steps[len(a.Steps)-1].To = 0
		}
		a.Marks[entry].Done = a.Steps[len(a.Steps)-1].To
	}
	tr := NewTracker(&Plan{Actors: []Actor{a}})
	follow(t, tr, "A", Event{Op: "enter", Site: root})
	for i, marked := range unlocks {
		stops := follow(t, tr, "A", Event{Op: "call", Site: call + i}, Event{Op: "enter", Site: helper},
			Event{Op: "before", Site: lock}, Event{Op: "after", Site: lock},
			Event{Op: "before", Site: unlock}, Event{Op: "after", Site: unlock}, Event{Op: "leave", Site: helper})
		if !stops[2] || stops[4] != marked {
			t.Fatalf("call %d: Unlock marked=%t, got stops %v", i, marked, stops)
		}
	}
	follow(t, tr, "A", Event{Op: "leave", Site: root})
	checkActions(t, tr, want...)
}

func TestOneFunctionInTwoFramesTakesEachFramesSteps(t *testing.T) {
	checkFrames(t, []bool{false, true})
}

// One case leads to the Unlock. The other leads through thirty choices to
// somewhere else: a billion ways that the probe rules out. Looking for the
// way to the Unlock must not walk them.
func TestStepsThatLeadElsewhereAreNotWalked(t *testing.T) {
	steps := []Step{{Action: "aside", From: 1, To: 101}, {Action: "direct", From: 1, To: 2}}
	for pc := 101; pc <= 130; pc++ {
		steps = append(steps, Step{Action: "left", From: pc, To: pc + 1}, Step{Action: "right", From: pc, To: pc + 1})
	}
	plan := unlockPlan(2, steps...)
	tr := NewTracker(plan)
	follow(t, tr, "A", Event{Op: "enter", Site: root})
	done := make(chan error, 1)
	go func() {
		_, err := tr.Event("A", Event{Op: "before", Site: unlock})
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
		follow(t, tr, "A", Event{Op: "after", Site: unlock})
		checkActions(t, tr, "direct", "Unlock")
	case <-time.After(10 * time.Second):
		t.Fatal("still walking the steps that lead elsewhere after 10 seconds")
	}
}

// What a Try call returned is something the run showed. Where the model
// keeps the result, the line of that step states it, so a model that
// believes the lock was free when it was not is refused there.
func TestTryStepStatesWhatTheCallReturned(t *testing.T) {
	plan := guarded()
	plan.Results = "goResult"
	plan.Actors[0].Marks[0].Result = "r1"
	for _, got := range []bool{true, false} {
		tr := NewTracker(plan)
		follow(t, tr, "A", Event{Op: "enter", Site: root}, Event{Op: "before", Site: lock}, Event{Op: "after", Site: lock, Value: got})
		line := tr.Lines()[1]
		mine, _ := observe(t, line).State.GoResult["A"].(map[string]any)
		if kept, stated := mine["r1"].(bool); !stated || kept != got {
			t.Errorf("call returned %t: want the line to say so for A, got %s", got, line.JSON)
		}
	}
}

func TestProbeThatCannotTellHowAFunctionEndedFailsTheRun(t *testing.T) {
	for above, want := range map[string]string{
		"runtime.gopanic": "panic", "runtime.Goexit": "exit", "example.com/box.(*box).add": "", "main.main.func1": "", "runtime.deferreturn": "",
		// A runtime that runs deferred calls from somewhere new, or no
		// frame at all.
		"runtime.unwindSomeNewWay": "lost", "": "lost",
	} {
		if got := ended(above); got != want {
			t.Errorf("ended(%q) = %q, want %q", above, got, want)
		}
	}
}

// An abnormal exit from a modeled function must fail at that function
// without recording a return. An unread frame can recover and continue.
func TestAbnormalExit(t *testing.T) {
	for _, tc := range []struct {
		event        Event
		kind, reason string
	}{
		{Event{Op: "panic", Site: root}, "panicked", "left by a panic, which a recording cannot follow"},
		{Event{Op: "lost", Site: root, Above: "runtime.unwindSomeNewWay"}, "lost", `cannot tell how the function ended: its deferred probe was run from "runtime.unwindSomeNewWay"`},
		{Event{Op: "unwind", Site: root}, "panicked", "a panic reached a deferred call of this function, which a recording cannot follow: the call may recover it, and recovering from a panic in a function the model reads is not supported"},
		{Event{Op: "exit", Site: root}, "exited", "runtime.Goexit ended the goroutine"},
	} {
		tr := NewTracker(guarded())
		follow(t, tr, "A", Event{Op: "enter", Site: root}, Event{Op: "before", Site: lock}, Event{Op: "after", Site: lock})
		lines := len(tr.Lines())
		_, err := tr.Event("A", tc.event)
		f, ok := errors.AsType[*Failure](err)
		if !ok || f.Kind != tc.kind || f.Actor != "A" || f.Text != "add" || !strings.Contains(f.Message, tc.reason) || len(tr.Lines()) != lines {
			t.Fatalf("%s: got %v with actions %v", tc.event.Op, err, actions(t, tr))
		}
	}
	for _, op := range []string{"panic", "unwind"} {
		tr := NewTracker(guarded())
		follow(t, tr, "A", Event{Op: "enter", Site: root}, Event{Op: "enter", Site: other}, Event{Op: op, Site: other})
		if op == "unwind" {
			follow(t, tr, "A", Event{Op: "leave", Site: other})
		}
		follow(t, tr, "A", Event{Op: "before", Site: lock}, Event{Op: "after", Site: lock},
			Event{Op: "before", Site: unlock}, Event{Op: "after", Site: unlock}, Event{Op: "leave", Site: root})
		if err := tr.Returned("A"); err != nil {
			t.Errorf("unread %s: %v", op, err)
		}
	}
}
