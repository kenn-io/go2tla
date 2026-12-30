package rules

import (
	"testing"

	"go.kenn.io/go2tla"
)

// shared holds the rules several checks of a package use, as a package
// variable holds them: function literals, and one that reads only
// modelcheck.All and so leaves its parameter unnamed.
var shared = map[string]func(*box) bool{
	"Counted": func(b *box) bool {
		return b.n >= 0 && b.n <= 2
	},
	"Positive": func(*box) bool {
		for _, c := range modelcheck.All[*cell]() {
			if c.v <= 0 {
				return false
			}
		}
		return true
	},
}

// A rule written as a function literal in a package variable is read as
// one written in the test is, with or without a name for its parameter:
// each holds where the program keeps it, and fails on a variant that breaks
// it.
func TestARuleHeldInAPackageVariable(t *testing.T) {
	check := func(actors map[string]func(*box)) modelcheck.Scenario[*box] {
		return modelcheck.Scenario[*box]{Setup: fresh, Actors: actors, Rules: shared}
	}
	check(map[string]func(*box){"First": (*box).addOne, "Second": (*box).addTwo}).Verify(t, "")
	check(map[string]func(*box){"First": (*box).addOne, "Second": (*box).addNegative}).ExpectViolation(t, "", "Positive")
	check(map[string]func(*box){"First": (*box).addOne, "Second": (*box).addTwo, "Third": (*box).addThree}).ExpectViolation(t, "", "Counted")
}

// held is a whole scenario as package variables hold it: Setup, the
// callers and a stub are function literals too.
var held = modelcheck.Scenario[*box]{
	Setup: func() *box { return &box{} },
	Actors: map[string]func(*box){
		"First": func(b *box) { b.addOne() },
		"Second": func(b *box) {
			b.add(value(), "two")
		},
	},
	Rules: shared,
	Stubs: map[string]any{
		"value": func() int { return 2 },
	},
}

// value is what the second caller adds, which the stub stands in for.
func value() int { return 0 }

// Setup, a caller and a stub written as function literals in a package
// variable are read as those written in the test are. The stub's value
// keeps the rule, and the function's own breaks it.
func TestAScenarioHeldInAPackageVariable(t *testing.T) {
	held.Verify(t, "")
	unstubbed := held
	unstubbed.Stubs = nil
	unstubbed.ExpectViolation(t, "", "Positive")
}
