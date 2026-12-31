package go2tla

import "testing"

// The documentation shows ExampleScenario. It names no Output for go test to
// compare, because it would then fail on a machine with no checker, where a
// check skips. This test holds the example to what its comments say.
func TestTheScenarioExample(t *testing.T) {
	twoWithdrawals(func(a *account) { a.withdraw(80) }).Verify(t, "")
	twoWithdrawals(func(a *account) { a.withdrawInTwoSteps(80) }).ExpectViolation(t, "", "NeverOverdrawn")
}
