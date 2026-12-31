package tally

import (
	"testing"

	"go.kenn.io/go2tla"
)

func model() go2tla.Model {
	return go2tla.Model{
		File: "tally.go", Function: "tally.count", Actors: []string{"Only"},
		Assigns:    map[string][]string{"s.n++": {"First"}, "s.n += 1": {"Second"}},
		Conditions: map[string]string{"s.n > 1": "n > 1"},
		Sync: map[string]go2tla.Primitive{
			"s.once": {Kind: go2tla.Once},
			"s.mu":   {Kind: go2tla.Mutex},
		},
	}
}

// One trip of the loop takes the tally to two.
func TestCountConforms(t *testing.T) {
	go2tla.Conform(t, model(), "Tally.tla", func() map[string]func() {
		s := &tally{}
		return map[string]func(){"Only": func() { s.count(1) }}
	})
}
