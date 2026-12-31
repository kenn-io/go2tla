package values

import (
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func TestTheModelStoresWhatGoStoresAtItsLimits(t *testing.T) {
	scenariotest.Stores42(t, fresh, func(b *box) int { return b.out }, []scenariotest.StoreCase[*box]{
		{"as many objects as one place may make", (*box).sixteen, (*box).sixteenControl},
		{"a division whose rounded-down product leaves the checker's range", (*box).largeDivision, (*box).largeDivisionControl},
	})
}

// One caller may make 16 objects at one place. One more ends the check
// without a verdict: the model has no object to give, and it does not reuse
// one or go on without it.
func TestAPlaceThatMakesTooManyObjectsEndsTheCheckUnfinished(t *testing.T) {
	// Go runs the function to its end.
	if got := scenariotest.Run(t, fresh, (*box).seventeen).out; got != 16 {
		t.Fatalf("Go stores %d, and the fixture is written to store 16", got)
	}
	scenariotest.UnfinishedBecause(t, scenariotest.WithContract(scenariotest.Actor(fresh, (*box).seventeen), scenariotest.Stored(t, 16)),
		"this place made 16 objects", "limits.go:7:10")
}
