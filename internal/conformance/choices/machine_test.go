package choices

import (
	"testing"

	"go.kenn.io/go2tla"
)

func applyModel() modelcheck.Model {
	return modelcheck.Model{
		File: "machine.go", Function: "machine.apply", Actors: []string{"Only"},
		Assigns: map[string][]string{"m.n++": {"Up"}, "m.n--": {"Down"}},
		Sync:    map[string]modelcheck.Primitive{"m.mu": {Kind: modelcheck.Mutex}},
	}
}

// Four trips of a loop with a three-way switch and a select in it: the
// first case, the second by each of its values, and the default.
func TestSwitchInALoopConforms(t *testing.T) {
	modelcheck.Conform(t, applyModel(), "Count.tla", func() map[string]func() {
		m := &machine{}
		return map[string]func(){"Only": func() { m.apply([]int{1, 2, 9, 3}) }}
	})
}

// One caller enters the case by its value, and the other through the
// default, which falls into it.
func TestDefaultThatFallsThroughConforms(t *testing.T) {
	model := modelcheck.Model{
		File: "machine.go", Function: "machine.route", Actors: []string{"Direct", "Through"},
		Assigns: map[string][]string{"m.n++": {"Up"}, "m.n--": {"Down"}},
	}
	modelcheck.Conform(t, model, "Count.tla", func() map[string]func() {
		m := &machine{}
		return map[string]func(){"Direct": func() { m.route(1) }, "Through": func() { m.route(5) }}
	})
}

// The code falls into a case one of whose values equals the switch's. No
// comparison led there, and the trace must have the fall, not that value.
func TestFallIntoACaseWithAnEqualValueConforms(t *testing.T) {
	model := modelcheck.Model{
		File: "machine.go", Function: "machine.overlap", Actors: []string{"Only"},
		Assigns: map[string][]string{"m.n++": {"Up"}, "m.n--": {"Down"}},
	}
	modelcheck.Conform(t, model, "Count.tla", func() map[string]func() {
		m := &machine{}
		return map[string]func(){"Only": func() { m.overlap(3, 3) }}
	})
}

// Seven calls of Do in one run: one runs the function and six find it done.
func TestSevenCallsOfDoConform(t *testing.T) {
	model := modelcheck.Model{
		File: "machine.go", Function: "machine.warm", Actors: []string{"Only"},
		Sync: map[string]modelcheck.Primitive{"m.once": {Kind: modelcheck.Once}},
	}
	modelcheck.Conform(t, model, "Count.tla", func() map[string]func() {
		m := &machine{}
		return map[string]func(){"Only": m.warm}
	})
}

// Four callers with two calls of Do each: whoever goes first runs both
// functions, and the other three find both done.
func TestFourCallersWithTwoCallsOfDoConform(t *testing.T) {
	model := modelcheck.Model{
		File: "machine.go", Function: "machine.both", Actors: []string{"First", "Second", "Third", "Fourth"},
		Sync: map[string]modelcheck.Primitive{"m.a": {Kind: modelcheck.Once}, "m.b": {Kind: modelcheck.Once}},
	}
	modelcheck.Conform(t, model, "Count.tla", func() map[string]func() {
		m := &machine{}
		return map[string]func(){"First": m.both, "Second": m.both, "Third": m.both, "Fourth": m.both}
	})
}
