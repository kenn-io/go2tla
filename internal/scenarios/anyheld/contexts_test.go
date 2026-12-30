package anyheld

import (
	"net/http"
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

const unknownContext = "another package gave the context, and the check does not know the values it holds: give the call that gave it a stub"

// A library gives back a context that holds a value the program put in an
// earlier one. The check does not follow it there, so a lookup ends it.
func TestAValueOfAContextALibraryGivesBackStops(t *testing.T) {
	if n := count(near, (*state).contextGivenBack); n != 1 {
		t.Fatalf("Go runs the method %d times", n)
	}
	scenariotest.UnfinishedBecause(t, scenariotest.One(near, (*state).contextGivenBack, "Never", never), "", unknownContext)
}

func TestAValueAddedToAContextALibraryGivesBackIsFound(t *testing.T) {
	scenariotest.Verify(t, reading, (*state).contextAddedTo, "Ends", ends)
	scenariotest.Breaks(t, reading, (*state).contextAddedTo, "NotEnds", notEnds)
}

func fresh() *visit { return &visit{} }

func isZero(v *visit) bool  { return !v.done || v.n == 0 }
func isSeven(v *visit) bool { return !v.done || v.n == 7 }
func isEmpty(v *visit) bool { return !v.done || v.text == "" }
func isSpelt(v *visit) bool { return !v.done || v.text == "seven" }

// The value is an ordinary number or text. Whatever the rule says of it, the
// check must not answer.
func TestANumberOrATextOfARequestsContextStops(t *testing.T) {
	for name, tc := range map[string]struct {
		run         func(*visit)
		wrong, true func(*visit) bool
	}{
		"number":         {(*visit).number, isZero, isSeven},
		"text":           {(*visit).words, isEmpty, isSpelt},
		"WithContext":    {func(v *visit) { v.replaced(&http.Request{}) }, isZero, isSeven},
		"WithoutCancel":  {(*visit).uncancelled, isZero, isSeven},
		"behind another": {(*visit).behindAnother, isZero, isSeven},
	} {
		t.Run(name, func(t *testing.T) {
			if v := scenariotest.Run(t, fresh, tc.run); !v.done || tc.wrong(v) || !tc.true(v) {
				t.Fatalf("Go read %d and %q", v.n, v.text)
			}
			scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, tc.run, "Wrong", tc.wrong), "", unknownContext)
			scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, tc.run, "True", tc.true), "", unknownContext)
		})
	}
}

// What the package adds later is found, and a context nothing is asked of
// reads as before.
func TestAContextOfARequestStillReads(t *testing.T) {
	for name, run := range map[string]func(*visit){
		"added later": (*visit).addedLater,
		"passed on":   (*visit).passedOn,
	} {
		t.Run(name, func(t *testing.T) {
			if v := scenariotest.Run(t, fresh, run); !v.done || v.n != 7 || v.text != "seven" {
				t.Fatalf("Go read %d and %q", v.n, v.text)
			}
			scenariotest.Verify(t, fresh, run, "Seven", isSeven)
			scenariotest.Verify(t, fresh, run, "Spelt", isSpelt)
			scenariotest.Breaks(t, fresh, run, "Zero", isZero)
			scenariotest.Breaks(t, fresh, run, "Empty", isEmpty)
		})
	}
}
