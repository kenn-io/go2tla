package stm

import (
	"testing"

	"go.kenn.io/go2tla"
)

// noLostUpdate is the rule that once both transactions have committed, the
// cell holds both of their additions.
func noLostUpdate(c *cell) bool {
	if !modelcheck.Done("a") || !modelcheck.Done("b") {
		return true
	}
	return c.value.Load() == 3
}

var rules = map[string]func(*cell) bool{"NoLostUpdate": noLostUpdate}

// Two transactions add 1 and 2 to one cell. The checker tries every order
// of their steps, retries included.
func TestNoLostUpdate(t *testing.T) {
	modelcheck.Scenario[*cell]{
		Setup: newCell,
		Actors: map[string]func(*cell){
			"a": func(c *cell) { c.add(1) },
			"b": func(c *cell) { c.add(2) },
		},
		Rules: rules,
	}.Verify(t, "")
}

// addBlindly stores what it computed, whatever the value is now.
func (c *cell) addBlindly(n int64) {
	old := c.value.Load()
	c.value.Store(old + n)
}

// Control: a store without the compare overwrites an addition the other
// transaction made after this one read.
func TestAStoreWithoutTheCompareLosesAnUpdate(t *testing.T) {
	modelcheck.Scenario[*cell]{
		Setup: newCell,
		Actors: map[string]func(*cell){
			"a": func(c *cell) { c.addBlindly(1) },
			"b": func(c *cell) { c.addBlindly(2) },
		},
		Rules: rules,
	}.ExpectViolation(t, "", "NoLostUpdate")
}
