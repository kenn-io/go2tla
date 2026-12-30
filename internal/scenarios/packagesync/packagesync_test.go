package packagesync

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func once(b *box) bool  { return !modelcheck.Done("a") || !modelcheck.Done("b") || b.n == 1 }
func seven(b *box) bool { return !modelcheck.Done("a") || b.n == 7 }

// A sync.Once declared as a package variable runs its function once for
// every caller, also where a struct with no name wraps it; without it, two
// callers configure twice.
func TestAPackageOnce(t *testing.T) {
	scenariotest.Pair(fresh, (*box).setup, "Once", once).Verify(t, "")
	scenariotest.Pair(fresh, (*box).wrapped, "Once", once).Verify(t, "")
	scenariotest.Pair(fresh, (*box).setupEach, "Once", once).ExpectViolation(t, "", "Once")
}

// A sync.WaitGroup and an errgroup.Group declared as package variables
// wait for what they start; a caller that does not wait may end first.
func TestAPackageWaitGroup(t *testing.T) {
	scenariotest.Verify(t, fresh, (*box).waited, "Seven", seven)
	scenariotest.Breaks(t, fresh, (*box).notWaited, "Seven", seven)
	scenariotest.Verify(t, fresh, (*box).grouped, "Seven", seven)
	scenariotest.Breaks(t, fresh, (*box).notGrouped, "Seven", seven)
}
