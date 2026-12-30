package proxy

import (
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

// A kept handler that passes a call on to an interface it holds is
// refused where it passes along an interface a type of the package that
// writes may be in, or a buffer it holds to fill.
func TestAKeptHandlerThatPassesOnWhatItHoldsIsRefused(t *testing.T) {
	scenariotest.Refusals(t, fresh, "Any", func(*box) bool { return true }, []scenariotest.Refusal[*box]{
		{(*box).serveProxy, "proxyHTTP.ServeHTTP gives p.rw, an interface that may hold a *countingRW"},
		{(*box).serveSource, "sourceHTTP.ServeHTTP gives h.buf to source.Read, which fills it"},
	})
}
