package steps

import (
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func callers(first, second func(*guarded)) go2tla.Scenario[*guarded] {
	return scenariotest.TwoActors(func() *guarded { return &guarded{} }, first, second)
}

// A caller that returns with a lock held leaves every other caller that
// wants the lock waiting for ever. The run has not ended while one caller
// has still to return.
func TestACallerThatReturnsHoldingALockLeavesTheOtherWaiting(t *testing.T) {
	contract := scenariotest.Contract(t, "Held", anything, "INVARIANT Anything")
	failure := scenariotest.Deadlock(t, scenariotest.WithContract(callers((*guarded).keep, (*guarded).keep), contract))
	if len(failure.Waiting) != 1 || !strings.Contains(failure.Waiting[0], " waits at held.go:16:2  g.mu.Lock") {
		t.Errorf("want one caller waiting at held.go:16:2, got %q", failure.Waiting)
	}
	// Control: one such caller alone returns, and the run ends.
	go2tla.Scenario[*guarded]{
		Setup:    func() *guarded { return &guarded{} },
		Actors:   map[string]func(*guarded){"First": (*guarded).keep},
		Contract: contract,
	}.Verify(t)
}

// Go lets any goroutine unlock a mutex that is held, whoever locked it.
func TestACallerMayUnlockALockAnotherHolds(t *testing.T) {
	contract := scenariotest.Contract(t, "Free", anything, "INVARIANT Anything")
	scenariotest.WithContract(callers((*guarded).hold, (*guarded).release), contract).Verify(t)
	// The second caller does free the first one's lock: a rule that says
	// the first still holds it at the end fails.
	kept := scenariotest.Contract(t, "Kept",
		"EXTENDS GoData\nKept == GoDone(\"First\") /\\ GoDone(\"Second\") => goHeap[goRoot][\"mu\"] = \"First\"\n", "INVARIANT Kept")
	scenariotest.WithContract(callers((*guarded).hold, (*guarded).release), kept).ExpectViolation(t, "Kept")

	// Control: an unlock that finds the lock free stops the program.
	scenariotest.PanicWithPrefix(t, scenariotest.WithContract(callers((*guarded).hold, (*guarded).releaseAnyway), contract),
		"sync: unlock of unlocked mutex")
}

// Two callers that make an object at one place in the source make two
// objects. An object is named by its place and by the caller that made it.
func TestTwoCallersMakeTwoObjectsAtOnePlace(t *testing.T) {
	contract := scenariotest.Contract(t, "Stacked", "EXTENDS GoData, FiniteSets\n"+
		"Two == GoDone(\"First\") /\\ GoDone(\"Second\") =>\n"+
		"  LET top == goHeap[goRoot][\"top\"] IN\n"+
		"  /\\ Cardinality(GoObjects(\"entry\")) = 2\n"+
		"  /\\ top # \"\" /\\ goHeap[top][\"below\"] \\notin {\"\", top}\n"+
		"  /\\ goHeap[goHeap[top][\"below\"]][\"below\"] = \"\"\n", "INVARIANT Two")
	fresh := func() *stack { return &stack{} }
	scenariotest.WithContract(scenariotest.TwoActors(fresh, (*stack).push, (*stack).push), contract).Verify(t)
	// Control: with one caller that adds nothing there is one entry.
	scenariotest.WithContract(scenariotest.TwoActors(fresh, (*stack).push, (*stack).idle), contract).ExpectViolation(t, "Two")
}

// A rule is tested in the states where every caller is at a synchronization
// point, has not started, or has returned. See "What a rule is tested on" in
// docs/reference.md.
//
// finish lets the lock go and then sets done. In Go, find can run between
// the two, so the program passes through a state with found set and done
// not. No goroutine can see that state without a data race: a read of done
// beside finish's write is one. The model has no such state, because the
// write of done is in the step that starts at the unlock. So a rule that
// forbids the state passes. This test holds that on purpose: it is what the
// step rule means, and a rule is reliable over state the callers guard with
// the lock.
func TestARuleIsTestedWhereEveryCallerIsAtASynchronizationPoint(t *testing.T) {
	contract := scenariotest.Contract(t, "Seen",
		"EXTENDS GoData\nDoneFirst == goHeap[goRoot][\"found\"] = 1 => goHeap[goRoot][\"done\"] = 1\n", "INVARIANT DoneFirst")
	check := go2tla.Scenario[*seen]{
		Setup:  func() *seen { return &seen{} },
		Actors: map[string]func(*seen){"Finisher": (*seen).finish, "Finder": (*seen).find},
	}
	scenariotest.WithContract(check, contract).Verify(t)
	// Control: with a synchronization point between the unlock and the
	// write, the state is one the model has, and the rule fails.
	check.Actors["Finisher"] = (*seen).finishRelocked
	scenariotest.WithContract(check, contract).ExpectViolation(t, "DoneFirst")
}

// A caller may have any name. The counterexample finds each caller in the
// checker's text, which writes a quote and a backslash escaped.
func TestACallerWithAQuoteInItsNameIsStillNamed(t *testing.T) {
	const name = `A"B\C`
	contract := scenariotest.Contract(t, "Held", anything, "INVARIANT Anything")
	failure := scenariotest.Deadlock(t, go2tla.Scenario[*guarded]{
		Setup:    func() *guarded { return &guarded{} },
		Actors:   map[string]func(*guarded){name: (*guarded).lockTwice},
		Contract: contract,
	})
	if len(failure.Waiting) != 1 || !strings.HasPrefix(failure.Waiting[0], name+" waits at held.go:") {
		t.Errorf("want the caller %s listed as waiting, got %q", name, failure.Waiting)
	}
	// Alone it stops the program, and the stop says where.
	scenariotest.PanicWithPrefix(t, go2tla.Scenario[*guarded]{
		Setup:    func() *guarded { return &guarded{} },
		Actors:   map[string]func(*guarded){name: (*guarded).releaseAnyway},
		Contract: contract,
	}, "sync: unlock of unlocked mutex")
}
