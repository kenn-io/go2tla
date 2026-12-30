package subslices

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func fromLo(b *box) bool     { return !modelcheck.Done("a") || b.out == 92 && b.n == 3 }
func fromLoToHi(b *box) bool { return !modelcheck.Done("a") || b.out == 23 && b.n == 2 }
func toHi(b *box) bool       { return !modelcheck.Done("a") || b.out == 12 && b.n == 2 }
func ranged(b *box) bool     { return !modelcheck.Done("a") || b.word == "docs/site/" }
func storedThrough(b *box) bool {
	return !modelcheck.Done("a") || b.out == 30
}
func appendedInto(b *box) bool { return !modelcheck.Done("a") || b.out == 20 && b.n == 2 }
func atOffset(b *box) bool     { return !modelcheck.Done("a") || b.out == 30 && b.n == 12 }
func moved(b *box) bool        { return !modelcheck.Done("a") || b.out == 3 && b.n == 3 }
func regrown(b *box) bool      { return !modelcheck.Done("a") || b.out == 3 && b.n == 0 }
func nilOfNil(b *box) bool     { return !modelcheck.Done("a") || b.out == 1 && b.n == 1 }
func anything(b *box) bool     { return true }

// A slice of a slice is the elements of the same array from lo to hi. Each
// rule holds where Go ends as the fixture says, and fails on a control that
// Go ends otherwise.
func TestASliceOfASliceReadsAsGo(t *testing.T) {
	scenariotest.RulesAsGo(t, fresh, "Gives", map[string]scenariotest.RuleCase[*box]{
		"from lo":                 {(*box).tail, (*box).tailControl, fromLo, func(b *box) bool { return b.out == 92 && b.n == 3 }},
		"from lo to hi":           {(*box).middle, (*box).head, fromLoToHi, func(b *box) bool { return b.out == 23 && b.n == 2 }},
		"to hi":                   {(*box).head, (*box).middle, toHi, func(b *box) bool { return b.out == 12 && b.n == 2 }},
		"a range over one":        {(*box).walk, (*box).tail, ranged, func(b *box) bool { return b.word == "docs/site/" }},
		"a store through one":     {(*box).store, (*box).appendMoves, storedThrough, func(b *box) bool { return b.out == 30 }},
		"an append into its room": {(*box).appendInto, (*box).store, appendedInto, func(b *box) bool { return b.out == 20 && b.n == 2 }},
		"an append at an offset":  {(*box).appendAtOffset, (*box).appendMoves, atOffset, func(b *box) bool { return b.out == 30 && b.n == 12 }},
		"an append that moves":    {(*box).appendMoves, (*box).store, moved, func(b *box) bool { return b.out == 3 && b.n == 3 }},
		"up to its capacity":      {(*box).regrow, (*box).tail, regrown, func(b *box) bool { return b.out == 3 && b.n == 0 }},
		"of a nil slice":          {(*box).ofNil, (*box).tail, nilOfNil, func(b *box) bool { return b.out == 1 && b.n == 1 }},
	})
}

// Bounds Go refuses stop the model with Go's message.
func TestSliceBoundsOutOfRangeStopTheModel(t *testing.T) {
	for name, run := range map[string]func(*box){
		"past the capacity":  (*box).pastCapacity,
		"lo past hi":         (*box).lowPastHigh,
		"lo past the length": (*box).lowPastLength,
		"lo below zero":      (*box).belowZero,
		"hi below zero":      (*box).highBelowZero,
	} {
		t.Run(name, func(t *testing.T) {
			want := scenariotest.GoPanic(t, fresh(), run)
			scenariotest.PanicWithPrefix(t, scenariotest.One(fresh, run, "Any", anything), "", want+" at subslices.go:")
		})
	}
}

// Go does not say how much room an append left when it moved a slice, so
// reaching past what the model knows of it ends the check: where the room
// is open, and where a later append found more of it than the model holds
// elements of.
func TestASlicePastWhatAnAppendLeftEndsTheCheck(t *testing.T) {
	for name, test := range map[string]struct {
		run  func(*box)
		want string
	}{
		"open room":        {(*box).unknownRoom, "grown[:at(2)] reaches past the elements of a slice that an append moved"},
		"room found after": {(*box).retained, "kept[:at(2)] reaches past the elements of a slice that an append moved"},
	} {
		t.Run(name, func(t *testing.T) {
			scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, test.run, "Any", anything), "", test.want)
		})
	}
}

// A slice with a capacity is refused, naming it. A slice of a string is
// read: the text package tests it.
func TestWhatSlicesRefuse(t *testing.T) {
	scenariotest.Refused(t, scenariotest.One(fresh, (*box).withCapacity, "Any", anything),
		"a scenario check does not read a slice with a capacity, as b.list[1:2:3], yet")
}
