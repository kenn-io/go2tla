package generic

import (
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

// A kept value that passes a call on to a generic interface, or to one a
// generic type of the package may implement, is refused, since the check
// does not read what an instance does.
func TestAGenericThatAKeptValueMayReachIsRefused(t *testing.T) {
	scenariotest.Refusals(t, fresh, "Any", func(*box) bool { return true }, []scenariotest.Refusal[*box]{
		{(*box).serveSink, "calls Put on an interface, which is generic"},
		{(*box).serveWrapping, "which may hold a generic of some type, which is generic"},
	})
}
