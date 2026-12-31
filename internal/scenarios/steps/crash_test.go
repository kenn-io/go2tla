package steps

import (
	"strings"
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

// noting is a test that notes its failure and goes on, to show that a check
// fails a test.
type noting struct {
	testing.TB
	failed int
}

func (n *noting) Helper()               {}
func (n *noting) Fatalf(string, ...any) { n.failed++ }
func (n *noting) Fatal(...any)          { n.failed++ }

// A program that stops part way through a step leaves a state no rule was
// written for. The result is the stop, and it names no rule. So a crash
// meets no control: not one that waits for its rule to break, and not one
// that waits for callers to block each other.
func TestAStoppedProgramMeetsNoControl(t *testing.T) {
	contract := scenariotest.Contract(t, "Together",
		"EXTENDS GoData\nTogether == goHeap[goRoot][\"a\"] = goHeap[goRoot][\"b\"]\n", "INVARIANT Together")
	crashing := scenariotest.TwoActors(func() *fragile { return &fragile{} }, (*fragile).crash, (*fragile).crash)
	// The stopped state has a changed and b not, which is what the rule
	// forbids. The rule it breaks is kept apart from the name, for a rule
	// written about how a program may stop.
	failure := scenariotest.StopBreaks(t, scenariotest.WithContract(crashing, contract), "Together")
	if failure.Name != "" || !strings.Contains(failure.Error(), "the program stopped") || !strings.Contains(failure.State["fatal error"], "nil pointer dereference") {
		t.Errorf("want the program stopped by a nil pointer and no rule named, got %v", failure)
	}
	free := scenariotest.Contract(t, "Free", anything, "INVARIANT Anything")
	if got := scenariotest.Panic(t, scenariotest.WithContract(crashing, free)); got.Broke != "" {
		t.Errorf("want no rule broken under a contract that allows every state, got %q", got.Broke)
	}
	for _, waited := range []string{"Together", ""} {
		control := &noting{TB: t}
		if got := scenariotest.WithContract(crashing, contract).ExpectViolation(control, waited); got != nil || control.failed == 0 {
			t.Errorf("a control that waits for %q was met by the crash: %v", waited, got)
		}
	}
	// Control: the rule does break, by name, where the lock is let go
	// between the two changes. TestCallersThatLockInOppositeOrderDeadlock
	// is the control for the empty name: a deadlock meets it.
	scenariotest.WithContract(scenariotest.TwoActors(func() *pair { return &pair{} }, (*pair).split, (*pair).split), contract).ExpectViolation(t, "Together")
}
