package probe_test

import (
	"encoding/json"
	"runtime"
	"strings"
	"testing"

	"go.kenn.io/go2tla/internal/record"
	"go.kenn.io/go2tla/probe"
)

// Each probe reports the event the recorder expects, and gives back what a
// rewrite puts it around.
func TestProbesReportToTheRecording(t *testing.T) {
	plan := &record.Plan{
		Actors: []record.Actor{{
			Name: "A", Start: 1, Root: 1,
			Steps: []record.Step{
				{Action: "call", From: 1, To: 5}, {Action: "turn", From: 5, To: 6}, {Action: "yes", From: 6, To: 7}, {Action: "no", From: 6, To: 0},
				{Action: "try", From: 7, To: 8}, {Action: "deferred", From: 8, To: 9}, {Action: "back", From: 9, To: 2}, {Action: "end", From: 2, To: 0},
			},
			Marks: []record.Mark{
				{Site: 2, Kind: record.Call, Frame: 1, Steps: []int{0}, Enter: 3, Callee: 2, Done: 2},
				{Site: 4, Kind: record.Turn, Frame: 2, Steps: []int{1}},
				{Site: 5, Kind: record.Cond, Frame: 2, Steps: []int{2, 3}},
				{Site: 6, Kind: record.Sync, Frame: 2, Steps: []int{4}, Starts: []int{7}},
				{Site: 7, Kind: record.Run, Frame: 2, Steps: []int{5}},
			},
		}},
	}
	helper := func() int {
		probe.Enter(3)
		defer probe.Leave(3)
		probe.Turn(4)
		if !probe.Cond(5, true) {
			return 0
		}
		got := probe.Value(probe.Before(6), 41)
		probe.Before(7)
		return got + 1
	}
	var result int
	callers := func() map[string]func() {
		return map[string]func(){"A": func() {
			probe.Enter(1)
			defer probe.Leave(1)
			result = probe.Pass(probe.Call(2), helper())
		}}
	}
	rec := record.Runs(plan, []record.Order{{}}, callers)[0]
	if rec.Failure != nil {
		t.Fatal(rec.Failure)
	}
	if result != 42 {
		t.Errorf("want the wrapped values passed through, got %d", result)
	}
	var got []string
	// Between the start and the run's end, each line is a step.
	for _, line := range rec.Lines[1 : len(rec.Lines)-1] {
		var observed struct{ Action string }
		if err := json.Unmarshal([]byte(line.JSON), &observed); err != nil {
			t.Fatal(err)
		}
		got = append(got, observed.Action)
	}
	want := []string{"call", "turn", "yes", "try", "deferred", "back", "end"}
	if len(got) != len(want) {
		t.Fatalf("want %v, got %v", want, got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("want %v, got %v", want, got)
		}
	}
}

// Case says which of a case's values the switch's own value equals, by
// their order, as the kind of value the switch is on.
func TestCaseSaysWhichValueMatched(t *testing.T) {
	type level int8
	plan := &record.Plan{
		Actors: []record.Actor{{
			Name: "A", Start: 1, Root: 1,
			Steps: []record.Step{
				{Action: "low", From: 1, To: 2}, {Action: "notLow", From: 1, To: 3}, {Action: "high", From: 3, To: 2},
				{Action: "end", From: 2, To: 0},
			},
			Marks: []record.Mark{{Site: 2, Kind: record.Turn, Frame: 1, Steps: []int{0, 2}, Values: 2}},
		}},
	}
	for kept, want := range map[level]string{1: "low", 2: "notLow"} {
		callers := func() map[string]func() {
			return map[string]func(){"A": func() {
				probe.Enter(1)
				defer probe.Leave(1)
				// Each comparison is one the copy writes out, so Go gives
				// the constants the kind of the kept value.
				probe.Case(2, func() bool { return kept == 1 }, func() bool { return kept == 2 })
			}}
		}
		rec := record.Runs(plan, []record.Order{{}}, callers)[0]
		if rec.Failure != nil {
			t.Fatal(rec.Failure)
		}
		var first struct{ Action string }
		if err := json.Unmarshal([]byte(rec.Lines[1].JSON), &first); err != nil || first.Action != want {
			t.Errorf("kept %d: want the first step %s, got %s (%v)", kept, want, rec.Lines[1].JSON, err)
		}
	}
}

// The code can reach a case by falling into it, with values the switch
// never compared. One of those comparisons may be one Go cannot make, and
// the probe must not stop a program that the switch did not.
func TestCaseSurvivesAComparisonTheSwitchNeverMade(t *testing.T) {
	var kept, value any = []int{1}, []int{1}
	defer func() {
		if thrown := recover(); thrown != nil {
			t.Errorf("the probe panicked: %v", thrown)
		}
	}()
	probe.Case(1, func() bool { return kept == value }, func() bool { return kept == nil })
}

// A panic passes through Leave unchanged: the caller that recovers gets the
// value that was thrown. The recording learns the function was left by it.
func TestLeavePassesAPanicOn(t *testing.T) {
	plan := &record.Plan{
		Actors: []record.Actor{{Name: "A", Start: 1, Root: 1, Steps: []record.Step{{Action: "end", From: 1, To: 0}}}},
		Sites:  map[int]record.Site{1: {Pos: "box.go:1", Text: "work"}},
	}
	var caught any
	callers := func() map[string]func() {
		return map[string]func(){"A": func() {
			defer func() { caught = recover() }()
			func() {
				probe.Enter(1)
				defer probe.Leave(1)
				panic("thrown")
			}()
		}}
	}
	rec := record.Runs(plan, []record.Order{{}}, callers)[0]
	if rec.Failure == nil || rec.Failure.Kind != "panicked" || rec.Failure.Text != "work" {
		t.Fatalf("want the run failed as left by a panic, got %+v", rec.Failure)
	}
	// Outside a recording the panic goes on to whoever recovers it.
	func() {
		defer func() { caught = recover() }()
		func() {
			probe.Enter(1)
			defer probe.Leave(1)
			panic("thrown")
		}()
	}()
	if caught != "thrown" {
		t.Errorf("want the panic passed on with its value, got %v", caught)
	}
}

func catch() { _ = recover() }

// A deferred call of the function can stop a panic before Leave runs, and
// Leave then sees a return. The steps the panic skipped did not run, and a
// recording that worked them out from the return would have made them up.
// Unwind is deferred after each defer statement, so it runs before the call
// that would recover, and the run fails there.
func TestPanicADeferredCallRecoversFailsTheRun(t *testing.T) {
	plan := &record.Plan{
		Actors: []record.Actor{{Name: "A", Start: 1, Root: 1, Steps: []record.Step{{Action: "saved", From: 1, To: 2}, {Action: "end", From: 2, To: 0}}}},
		Sites:  map[int]record.Site{1: {Pos: "box.go:1", Text: "work"}},
	}
	const recovered = "recovering from a panic in a function the model reads is not supported"
	for name, test := range map[string]struct {
		work func()
		want string
	}{
		"a literal recovers": {func() {
			probe.Enter(1)
			defer probe.Leave(1)
			defer func() { _ = recover() }()
			defer probe.Unwind(1)
			panic("thrown")
		}, recovered},
		"a named function recovers": {func() {
			probe.Enter(1)
			defer probe.Leave(1)
			defer catch()
			defer probe.Unwind(1)
			panic("thrown")
		}, recovered},
		"a deferred call panics and an earlier one recovers": {func() {
			probe.Enter(1)
			defer probe.Leave(1)
			defer catch()
			defer probe.Unwind(1)
			defer func() { panic("late") }()
			defer probe.Unwind(1)
		}, recovered},
		// Deferred calls the compiler cannot run in line, in a loop or
		// more than eight of them, are run by the runtime on a return too.
		"no panic, with deferred calls in a loop": {func() {
			probe.Enter(1)
			defer probe.Leave(1)
			for range 3 {
				defer catch()
				defer probe.Unwind(1)
			}
		}, ""},
		"no panic, with ten deferred calls": {func() {
			probe.Enter(1)
			defer probe.Leave(1)
			defer catch()
			defer catch()
			defer catch()
			defer catch()
			defer catch()
			defer catch()
			defer catch()
			defer catch()
			defer catch()
			defer probe.Unwind(1)
		}, ""},
		// The control: with no panic the probes say nothing.
		"no panic": {func() {
			probe.Enter(1)
			defer probe.Leave(1)
			defer catch()
			defer probe.Unwind(1)
		}, ""},
	} {
		rec := record.Runs(plan, []record.Order{{}}, func() map[string]func() { return map[string]func(){"A": test.work} })[0]
		var steps []string
		for _, l := range rec.Lines {
			steps = append(steps, l.JSON)
		}
		made := strings.Contains(strings.Join(steps, "\n"), `"saved"`)
		if test.want == "" {
			if rec.Failure != nil || !made {
				t.Errorf("%s: want the run recorded with its step, got %+v and %q", name, rec.Failure, steps)
			}
			continue
		}
		if rec.Failure == nil || rec.Failure.Kind != "panicked" || rec.Failure.Text != "work" || !strings.Contains(rec.Failure.Message, test.want) {
			t.Errorf("%s: want the run failed with %q, got %+v", name, test.want, rec.Failure)
		}
		if made {
			t.Errorf("%s: the trace has a step the panic skipped: %q", name, steps)
		}
	}
	// Outside a recording the deferred call still recovers the value thrown.
	var caught any
	func() {
		probe.Enter(1)
		defer probe.Leave(1)
		defer func() { caught = recover() }()
		defer probe.Unwind(1)
		panic("thrown")
	}()
	if caught != "thrown" {
		t.Errorf("want the panic passed on with its value, got %v", caught)
	}
}

// runtime.Goexit ends a goroutine and runs its deferred calls, and recover
// has nothing to return for it. t.Fatal and t.FailNow end a caller that
// way. Leave would take it for a return, and the steps to the function's
// return, which never ran, for run. A deferred call that Goexit runs has
// Goexit above it, and the probes look.
func TestGoexitInAModeledFunctionFailsTheRun(t *testing.T) {
	plan := &record.Plan{
		Actors: []record.Actor{{Name: "A", Start: 1, Root: 1, Steps: []record.Step{{Action: "saved", From: 1, To: 2}, {Action: "end", From: 2, To: 0}}}},
		Sites:  map[int]record.Site{1: {Pos: "box.go:1", Text: "work"}},
	}
	work := func(then func()) {
		probe.Enter(1)
		defer probe.Leave(1)
		then()
	}
	for name, test := range map[string]struct {
		call   func()
		at     string
		record bool
	}{
		"in the function": {func() { work(runtime.Goexit) }, "work", false},
		"before a deferred call of it": {func() {
			probe.Enter(1)
			defer probe.Leave(1)
			defer catch()
			defer probe.Unwind(1)
			runtime.Goexit()
		}, "work", false},
		// A function that a deferred call calls while the goroutine ends
		// returns like any other. The caller around it still never does.
		"around a function that returns": {func() {
			defer work(func() {})
			runtime.Goexit()
		}, "", true},
	} {
		rec := record.Runs(plan, []record.Order{{}}, func() map[string]func() { return map[string]func(){"A": test.call} })[0]
		if rec.Failure == nil || rec.Failure.Kind != "exited" || rec.Failure.Text != test.at || !strings.Contains(rec.Failure.Message, "runtime.Goexit") {
			t.Errorf("%s: want the run failed as ended by Goexit at %q, got %+v", name, test.at, rec.Failure)
		}
		var steps []string
		for _, l := range rec.Lines {
			steps = append(steps, l.JSON)
		}
		if made := strings.Contains(strings.Join(steps, "\n"), `"saved"`); made != test.record {
			t.Errorf("%s: want the function's steps on the trace: %t, got %q", name, test.record, steps)
		}
	}
}

func TestProbesDoNothingOutsideARecording(t *testing.T) {
	probe.Enter(1)
	defer probe.Leave(1)
	probe.Turn(2)
	probe.After(3)
	if probe.Before(4) != 4 || probe.Call(5) != 5 || !probe.Cond(6, true) || probe.Value(7, "v") != "v" || probe.Pass(8, 9) != 9 {
		t.Error("a probe changed the value it was given")
	}
}
