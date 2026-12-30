package structs

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

// &s of a local struct is the object the local lives in, so a write
// through it is a write to the local; the address of a copy leaves it.
func TestTheAddressOfALocalStruct(t *testing.T) {
	scenariotest.Results(t, freshTally, func(b *tally) int { return b.n }, "Holds", "Fails", []scenariotest.ResultCase[*tally, int]{
		{"filled", (*tally).filled, 7, tallySeven, tallyZero},
		{"pointed", (*tally).pointed, 3, tallyThree, tallyOne},
		{"copied", (*tally).copied, 0, tallyZero, tallySeven},
	})
}

func tallyZero(t *tally) bool  { return !t.done || t.n == 0 }
func tallyOne(t *tally) bool   { return !t.done || t.n == 1 }
func tallyThree(t *tally) bool { return !t.done || t.n == 3 }
func tallySeven(t *tally) bool { return !t.done || t.n == 7 }

// noSevenSpot holds where no spot holds 7.
func noSevenSpot(t *tally) bool {
	for _, s := range modelcheck.All[*spot]() {
		if s.n == 7 {
			return false
		}
	}
	return true
}

// The object a local struct lives in is one of its type, so a rule over
// every object of the type sees it.
func TestALocalStructsObjectIsOneOfItsType(t *testing.T) {
	scenariotest.Breaks(t, freshTally, (*tally).filled, "NoSevenSpot", noSevenSpot)
	scenariotest.Breaks(t, freshTally, (*tally).copied, "NoSevenSpot", noSevenSpot)
	scenariotest.Verify(t, freshTally, (*tally).pointed, "NoSevenSpot", noSevenSpot)
}
