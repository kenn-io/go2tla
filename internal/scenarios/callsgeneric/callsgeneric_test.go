package callsgeneric

import (
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

// A literal that calls a method of an interface on its parameter is
// refused where a generic type of the package may implement the
// interface, as an instance of failure is an error whose Error counts.
func TestACallbackThatMayRunAGenericTypesMethodIsRefused(t *testing.T) {
	b := fresh()
	before := rendered
	b.reportRendered()
	if rendered-before != 2 {
		t.Fatalf("Go renders the failure %d times", rendered-before)
	}
	s := scenariotest.One(fresh, (*box).reportRendered, "Any", func(*box) bool { return true })
	const want = "which the call may run, and the check does not follow"
	scenariotest.Refused(t, s, want)
}
