package madeup

import (
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func atMostOne(b *box) bool { return !b.done || b.n == 0 || b.n == 1 }
func notNil(b *box) bool    { return !b.done || !b.isNil }
func isNil(b *box) bool     { return !b.done || b.isNil }
func zero(b *box) bool      { return !b.done || b.n == 0 }
func notMinus(b *box) bool  { return !b.done || b.n == 0 || b.n == 1 }
func sample(b *box) bool    { return !b.done || b.n == 0 || b.n == -1 }

// A map the policy makes up is nil, or holds one entry whose key and value
// it makes up: a slice of one element in a url.Values.
func TestAMadeUpMapHoldsOneEntry(t *testing.T) {
	scenariotest.Verify(t, fresh, (*box).query, "AtMostOne", atMostOne)
	// The map may be nil, and may not be.
	scenariotest.Breaks(t, fresh, (*box).query, "NotNil", notNil)
	scenariotest.Breaks(t, fresh, (*box).query, "IsNil", isNil)
	scenariotest.Breaks(t, fresh, (*box).params, "NotNil", notNil)
	scenariotest.Breaks(t, fresh, (*box).query, "Zero", zero)
	emptyKey := func(b *box) bool { return !b.done || b.key == "" }
	scenariotest.Breaks(t, fresh, (*box).query, "EmptyKey", emptyKey)
	scenariotest.Verify(t, fresh, (*box).params, "AtMostOne", atMostOne)
	scenariotest.Breaks(t, fresh, (*box).params, "Zero", zero)
	// Its key is a made-up text, which may be the one the code looks up.
	notFound := func(b *box) bool { return !b.found }
	scenariotest.Breaks(t, fresh, (*box).params, "NotFound", notFound)
	scenariotest.Breaks(t, fresh, (*box).params, "Found", func(b *box) bool { return !b.done || b.found })
}

// A pointer to an integer the policy makes up is nil, or a new cell of a
// value the policy makes up, which may be any number.
func TestAMadeUpPointerToAValue(t *testing.T) {
	scenariotest.Breaks(t, fresh, (*box).pointed, "Small", sample)
	scenariotest.Breaks(t, fresh, (*box).pointed, "NotNil", notNil)
	scenariotest.Breaks(t, fresh, (*box).pointed, "IsNil", isNil)
	// A pointer to an array is nil, or a new array of made-up elements.
	scenariotest.Breaks(t, fresh, (*box).paired, "NotNil", notNil)
	scenariotest.Breaks(t, fresh, (*box).paired, "IsNil", isNil)
	scenariotest.Breaks(t, fresh, (*box).paired, "Zero", zero)
	scenariotest.Breaks(t, fresh, (*box).pointed, "NotMinus", notMinus)
}
