package fieldcells

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func TestAKeptFieldAddressOfAGenericType(t *testing.T) {
	fresh := func() *generic { return &generic{} }
	closed := func(g *generic) bool { return !modelcheck.Done("a") || g.ok }
	if !scenariotest.Run(t, fresh, (*generic).chains).ok || scenariotest.Run(t, fresh, (*generic).loose).ok {
		t.Fatal("Go does not close the chains it keeps whole, or closes a loose one")
	}
	scenariotest.Verify(t, fresh, (*generic).chains, "Closed", closed)
	scenariotest.Breaks(t, fresh, (*generic).loose, "Closed", closed)
}
