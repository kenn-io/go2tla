package steps

import (
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func ledgers(posts ...func(*ledger)) go2tla.Scenario[*ledger] {
	actors := map[string]func(*ledger){}
	for i, post := range posts {
		actors[[]string{"A", "B", "C"}[i]] = post
	}
	return go2tla.Scenario[*ledger]{Setup: func() *ledger { return &ledger{} }, Actors: actors}
}

// What a caller does before its first synchronization point, no other
// caller sees. So every caller runs it in one step after Setup, and a state
// in which some callers have run it and some have not is not a state of the
// model. Three callers that each lock once have 20 states where each is at
// its Lock, holds the lock, or has returned, and one more where Setup has
// ended and no caller has run. A step of its own for each caller's start
// would make 54.
func TestCallersRunWhatComesBeforeTheirFirstLockInOneStep(t *testing.T) {
	contract := scenariotest.Contract(t, "Posted",
		"EXTENDS GoData\nPosted == GoDone(\"A\") /\\ GoDone(\"B\") /\\ GoDone(\"C\") => goHeap[goRoot][\"total\"] = 6\n", "INVARIANT Posted")
	three := ledgers((*ledger).post, (*ledger).post, (*ledger).post)
	scenariotest.WithContract(three, contract).Verify(t, go2tla.MaxStates(21))
	// Control: one state fewer is not enough.
	stopped := scenariotest.Unfinished(t, scenariotest.WithContract(three, contract), go2tla.MaxStates(20))
	if stopped.Reason != "" || stopped.States <= 20 {
		t.Errorf("want the search stopped by the limit of 20 states, got %d states: %q", stopped.States, stopped.Reason)
	}
	// Control: the rule reads the entries the callers built before they
	// locked. Let go of the lock between the read and the write, and an
	// update is lost.
	scenariotest.WithContract(ledgers((*ledger).post, (*ledger).postRelocked, (*ledger).post), contract).ExpectViolation(t, "Posted")
}

// A caller that stops the program before its first synchronization point
// stops it in the step every caller starts in. The result names where.
func TestAStopBeforeTheFirstLockSaysWhere(t *testing.T) {
	free := scenariotest.Contract(t, "Free", anything, "INVARIANT Anything")
	failure := scenariotest.Panic(t, scenariotest.WithContract(ledgers((*ledger).post, (*ledger).postNil, (*ledger).post), free))
	if got := failure.State["fatal error"]; got != "panic: runtime error: invalid memory address or nil pointer dereference at starts.go:42:2" {
		t.Errorf("fatal error %q, want the nil pointer at starts.go:42:2", got)
	}
	last := failure.Steps[len(failure.Steps)-1]
	for _, want := range []string{"A  starts.go:19:1  starts", "B  starts.go:40:1  starts"} {
		if !strings.Contains(last, want) {
			t.Errorf("the last step %q has no %q", last, want)
		}
	}
	// C comes after B, which stopped the program, so C never started.
	if strings.Contains(last, "C  starts.go") {
		t.Errorf("the last step %q says C started", last)
	}
	// Control: the same callers with no nil pointer pass.
	scenariotest.WithContract(ledgers((*ledger).post, (*ledger).post, (*ledger).post), free).Verify(t)
}

// A caller that can return before its first synchronization point starts in
// a step of its own. GoDone says when it returned, and it may return after
// another caller has, so a rule that it returns first fails.
func TestACallerThatReturnsBeforeAnyLockStartsAlone(t *testing.T) {
	contract := scenariotest.Contract(t, "Order",
		"EXTENDS GoData\nNotedFirst == GoDone(\"B\") => GoDone(\"A\")\n", "INVARIANT NotedFirst")
	failure := scenariotest.WithContract(ledgers((*ledger).note, (*ledger).post), contract).ExpectViolation(t, "NotedFirst")
	if last := failure.Steps[len(failure.Steps)-1]; !strings.HasPrefix(last, "B  starts.go:24:2  l.mu.Unlock") {
		t.Errorf("want B's unlock with A not started as the last step, got %q", last)
	}
	// Control: the rule reads what A does once it has returned.
	noted := scenariotest.Contract(t, "Noted",
		"EXTENDS GoData\nNoted == GoDone(\"A\") => goHeap[goRoot][\"noted\"]\n", "INVARIANT Noted")
	scenariotest.WithContract(ledgers((*ledger).note, (*ledger).post), noted).Verify(t)
}
