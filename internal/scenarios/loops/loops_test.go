package loops

import (
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func fresh() *spinner { return &spinner{} }

func counted(t *testing.T, n string) string {
	return scenariotest.Contract(t, "Counted",
		"EXTENDS GoData\nCounted == GoDone(\"A\") => goHeap[goRoot][\"n\"] = "+n+"\n", "INVARIANT Counted")
}

// A step runs from one call on a sync type to the next, in one transition of
// the checker, which cannot count states inside it. A loop with no such call
// in it would run for ever there, so the step stops itself and the check
// names the loop.
func TestALoopInsideOneStepIsStoppedAndNamed(t *testing.T) {
	for _, test := range []struct {
		name string
		run  func(*spinner)
		loop string
	}{
		{"a loop that counts", (*spinner).spin, "loops.go:15:2"},
		{"a loop that changes nothing", (*spinner).idle, "loops.go:22:2"},
		{"a loop in a function the caller calls", (*spinner).inHelper, "loops.go:70:2"},
	} {
		t.Run(test.name, func(t *testing.T) {
			stopped := scenariotest.UnfinishedBecause(t, scenariotest.WithContract(scenariotest.Actor(fresh, test.run), counted(t, "0")),
				"caller A ran 1,000 instructions in one step", "inside the loop at "+test.loop)
			if len(stopped.Loops) != 1 || stopped.Loops[0].Pos.String() != test.loop {
				t.Errorf("loops %v, want the one at %s", stopped.Loops, test.loop)
			}
		})
	}
}

// A loop that keeps counting across calls on a sync type makes a new state
// on each turn, which the limit on states stops.
func TestALoopAcrossStepsEndsAtTheStateLimit(t *testing.T) {
	stopped := scenariotest.Unfinished(t, scenariotest.WithContract(scenariotest.Actor(fresh, (*spinner).across), counted(t, "0")), go2tla.MaxStates(200))
	if stopped.Limit != 200 || stopped.States <= 200 || stopped.Reason != "" {
		t.Errorf("limit %d, states %d, reason %q; want a search stopped by the limit of 200", stopped.Limit, stopped.States, stopped.Reason)
	}
	if len(stopped.Loops) != 1 || stopped.Loops[0].Pos.String() != "loops.go:29:2" || stopped.Loops[0].Function != "spinner.across" {
		t.Errorf("loops %v, want the one in spinner.across at loops.go:29:2", stopped.Loops)
	}
	if message := stopped.Error(); !strings.Contains(message, "loops.go:29:2  spinner.across") {
		t.Errorf("the message does not list the loop:\n%s", message)
	}
}

// A loop that comes back to a state it was in makes no new states, so the
// search ends, and the rule is tested in every state of the loop.
func TestALoopThroughTheSameStatesIsExploredInFull(t *testing.T) {
	scenariotest.WithContract(scenariotest.Actor(fresh, (*spinner).around), counted(t, "0")).Verify(t)

	// Control: the same search finds a rule that a state of the loop breaks.
	held := scenariotest.Contract(t, "Free",
		"EXTENDS GoData\nFree == goHeap[goRoot][\"mu\"] = \"\"\n", "INVARIANT Free")
	scenariotest.WithContract(scenariotest.Actor(fresh, (*spinner).around), held).ExpectViolation(t, "Free")
}

// A loop that ends inside one step is run to its end.
func TestALoopThatEndsInsideOneStepIsRun(t *testing.T) {
	scenariotest.WithContract(scenariotest.Actor(fresh, (*spinner).ten), counted(t, "10")).Verify(t)
	scenariotest.WithContract(scenariotest.Actor(fresh, (*spinner).eleven), counted(t, "10")).ExpectViolation(t, "Counted")
}
