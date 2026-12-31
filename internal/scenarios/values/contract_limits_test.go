package values

import (
	"errors"
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

// The reference lists two limits of a contract. These tests hold it to them.

// A contract that defines a name of the module it extends is refused, as TLC
// refuses it. Were the name replaced, GoDone below would say that no caller
// ends, and the rule would pass with nothing to test.
func TestAContractThatDefinesAGeneratedNameIsRefused(t *testing.T) {
	const rule = "Stored == GoDone(\"A\") => goHeap[goRoot][\"out\"] = 1\n"
	plain := scenariotest.Contract(t, "Plain", "EXTENDS GoData\n"+rule, "INVARIANT Stored")
	scenariotest.WithContract(scenariotest.Actor(fresh, (*box).ifElse), plain).ExpectViolation(t, "Stored")
	for name, definition := range map[string]string{"GoDone": "GoDone(a) == FALSE\n", "goStop": "goStop == \"mine\"\n"} {
		contract := scenariotest.Contract(t, "Replaced", "EXTENDS GoData\n"+definition+rule, "INVARIANT Stored")
		err := scenariotest.WithContract(scenariotest.Actor(fresh, (*box).ifElse), contract).Check(t.Context())
		if errors.Is(err, go2tla.ErrNoChecker) {
			scenariotest.WithContract(scenariotest.Actor(fresh, (*box).ifElse), contract).Verify(t)
		}
		if err == nil || !strings.Contains(err.Error(), "Operator "+name+" already defined or declared") {
			t.Errorf("want the contract's %s refused, got %v", name, err)
		}
	}
}

// The model takes no fairness: a caller may stay where it is for ever. So a
// rule that says something eventually happens fails, also for a caller that
// always returns.
func TestARuleThatSomethingEventuallyHappensCannotPass(t *testing.T) {
	ends := scenariotest.Contract(t, "Ends", "EXTENDS GoData\nEnds == <>GoDone(\"A\")\n", "PROPERTY Ends")
	if failure := scenariotest.WithContract(scenariotest.Actor(fresh, (*box).ifElse), ends).ExpectViolation(t, "Ends"); failure.Status != "liveness" {
		t.Errorf("want the rule broken as liveness, got %v", failure)
	}
	// Control: the caller does return, so a rule that says it never has
	// fails too.
	never := scenariotest.Contract(t, "Never", "EXTENDS GoData\nNever == ~GoDone(\"A\")\n", "INVARIANT Never")
	scenariotest.WithContract(scenariotest.Actor(fresh, (*box).ifElse), never).ExpectViolation(t, "Never")
}
