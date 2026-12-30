package values

import (
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

// The reference lists two limits of a contract. These tests hold it to them.

// The names that start with Go or go are the generated modules'. A contract
// that defines one replaces it in its own rules, and nothing reports it:
// the tool reads no TLA+.
func TestAContractThatDefinesAGeneratedNameReplacesIt(t *testing.T) {
	const rule = "Stored == GoDone(\"A\") => goHeap[goRoot][\"out\"] = 1\n"
	plain := scenariotest.Contract(t, "Plain", "EXTENDS GoData\n"+rule, "INVARIANT Stored")
	scenariotest.Actor(fresh, (*box).ifElse).ExpectViolation(t, plain, "Stored")
	// With GoDone replaced, the same rule says nothing, and passes.
	replaced := scenariotest.Contract(t, "Replaced", "EXTENDS GoData\nGoDone(a) == FALSE\n"+rule, "INVARIANT Stored")
	scenariotest.Actor(fresh, (*box).ifElse).Verify(t, replaced)
}

// The model takes no fairness: a caller may stay where it is for ever. So a
// rule that says something eventually happens fails, also for a caller that
// always returns.
func TestARuleThatSomethingEventuallyHappensCannotPass(t *testing.T) {
	ends := scenariotest.Contract(t, "Ends", "EXTENDS GoData\nEnds == <>GoDone(\"A\")\n", "PROPERTY Ends")
	if failure := scenariotest.Actor(fresh, (*box).ifElse).ExpectViolation(t, ends, "Ends"); failure.Status != "liveness" {
		t.Errorf("want the rule broken as liveness, got %v", failure)
	}
	// Control: the caller does return, so a rule that says it never has
	// fails too.
	never := scenariotest.Contract(t, "Never", "EXTENDS GoData\nNever == ~GoDone(\"A\")\n", "INVARIANT Never")
	scenariotest.Actor(fresh, (*box).ifElse).ExpectViolation(t, never, "Never")
}
