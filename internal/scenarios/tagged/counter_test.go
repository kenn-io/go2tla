//go:build feature

package tagged

import (
	"testing"

	"go.kenn.io/go2tla"
)

func TestTaggedCounter(t *testing.T) {
	check := modelcheck.Scenario[*counter]{
		Setup:  func() *counter { return &counter{} },
		Actors: map[string]func(*counter){"A": (*counter).add},
		Rules: map[string]func(*counter) bool{
			"Added": func(c *counter) bool { return !modelcheck.Done("A") || c.n == 1 },
		},
	}
	check.Verify(t, "")
	check.Actors["A"] = (*counter).idle
	check.ExpectViolation(t, "", "Added")
}
