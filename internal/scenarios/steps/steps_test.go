package steps

import (
	"slices"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

// The code from one call on the mutex to the next is one step, so no state
// of the model has a changed and b not.
func TestAStepHidesTheStatesInsideIt(t *testing.T) {
	contract := scenariotest.Contract(t, "Together",
		"EXTENDS GoData\nTogether == goHeap[goRoot][\"a\"] = goHeap[goRoot][\"b\"]\n", "INVARIANT Together")
	fresh := func() *pair { return &pair{} }
	scenariotest.WithContract(scenariotest.TwoActors(fresh, (*pair).both, (*pair).both), contract).Verify(t)

	// Control: with the lock let go between the two changes, the state in
	// between is one the model has.
	failure := scenariotest.WithContract(scenariotest.TwoActors(fresh, (*pair).split, (*pair).split), contract).ExpectViolation(t, "Together")
	// The rule breaks at the first lock: its step runs up to the unlock.
	scenariotest.StepWith(t, failure.Steps[len(failure.Steps)-1:], 0, "steps.go:23:2  p.mu.Lock")
}

// A rule that says nothing: the checks below are of what always fails a
// check, a caller that can never take its next step.
const anything = "EXTENDS GoData\nAnything == TRUE\n"

func TestCallersThatLockInOppositeOrderDeadlock(t *testing.T) {
	contract := scenariotest.Contract(t, "Order", anything, "INVARIANT Anything")
	check := go2tla.Scenario[*two]{
		Setup: func() *two { return &two{} },
		Actors: map[string]func(*two){
			"Left":  (*two).leftThenRight,
			"Right": (*two).rightThenLeft,
		},
	}
	failure := scenariotest.Deadlock(t, scenariotest.WithContract(check, contract))
	want := []string{
		"Left waits at steps.go:35:2  t.right.Lock, held by Right",
		"Right waits at steps.go:42:2  t.left.Lock, held by Left",
	}
	if !slices.Equal(failure.Waiting, want) {
		t.Errorf("waiting:\n%q\nwant:\n%q", failure.Waiting, want)
	}

	// Control: callers that take the locks in one order always finish.
	check.Actors["Right"] = (*two).leftThenRight
	scenariotest.WithContract(check, contract).Verify(t)
}

// A mutex reached through a pointer kept in another object is the mutex of
// the object that pointer names.
func TestAMutexReachedThroughAPointerField(t *testing.T) {
	contract := scenariotest.Contract(t, "Inner",
		"EXTENDS GoData\nCounted == GoDone(\"First\") /\\ GoDone(\"Second\") => goHeap[goHeap[goRoot][\"cur\"]][\"n\"] = 2\n", "INVARIANT Counted")
	fresh := func() *outer { return &outer{cur: &inner{}} }
	scenariotest.WithContract(scenariotest.TwoActors(fresh, (*outer).bump, (*outer).bumpParenthesized), contract).Verify(t)

	// Control: the lock is let go between the read and the write.
	scenariotest.WithContract(scenariotest.TwoActors(fresh, (*outer).bumpRelocked, (*outer).bumpRelocked), contract).ExpectViolation(t, "Counted")
}
