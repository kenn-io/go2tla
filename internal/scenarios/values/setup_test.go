package values

import (
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

// Whether Setup reached its end is read from where the run is, and not
// from what Setup returned. A result with a name holds an object before
// Setup has ended, and a Setup that ended may return nil.
func TestWhetherSetupEndedIsNotReadFromItsResult(t *testing.T) {
	// The named result has its object when Setup stops, and a rule that
	// the object breaks is still not tested there.
	one := scenariotest.Contract(t, "One", "EXTENDS GoData\nOne == goHeap[goRoot][\"out\"] = 1\n", "INVARIANT One")
	if failure := scenariotest.Panic(t, scenariotest.WithContract(scenariotest.Actor(setupNamedThenPanics, (*box).ifElse), one)); failure.Broke != "" {
		t.Errorf("want no rule tested where Setup stopped, got %v", failure)
	}
	// After a Setup that returned nil, a caller that stops is held to the
	// contract's rules as after any Setup.
	running := scenariotest.Contract(t, "Running", "EXTENDS GoData\nRunning == goFatal = \"\"\n", "INVARIANT Running")
	scenariotest.StopBreaks(t, scenariotest.WithContract(scenariotest.Actor(setupNil, (*box).storeOne), running), "Running")
	// Control: after a Setup that makes the object, the same caller runs
	// to its end.
	scenariotest.WithContract(scenariotest.Actor(fresh, (*box).storeOne), running).Verify(t)
}

// A contract's own rule with the name of the rule the model adds for Setup
// keeps its name in the result.
func TestAContractsRuleNamedAsTheSetupRuleKeepsItsName(t *testing.T) {
	never := scenariotest.Contract(t, "Never", "EXTENDS GoData\nGoSetUp == FALSE\n", "INVARIANT GoSetUp")
	scenariotest.WithContract(scenariotest.Actor(fresh, (*box).ifElse), never).ExpectViolation(t, "GoSetUp")
}

// What Setup returns need not be a pointer.
func TestASetupMayReturnANumber(t *testing.T) {
	setup := func() int { return 7 }
	check := scenariotest.Actor(setup, func(n int) {})
	scenariotest.WithContract(check, scenariotest.Contract(t, "Seven", "EXTENDS GoData\nSeven == goRoot = 7\n", "INVARIANT Seven")).Verify(t)
	// Control: the number is read.
	scenariotest.WithContract(check, scenariotest.Contract(t, "Eight", "EXTENDS GoData\nEight == goRoot = 8\n", "INVARIANT Eight")).ExpectViolation(t, "Eight")
}
