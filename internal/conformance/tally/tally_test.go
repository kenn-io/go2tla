package tally

import (
	"testing"

	"go.kenn.io/go2tla"
)

func model() modelcheck.Model {
	return modelcheck.Model{
		File: "tally.go", Function: "tally.count", Actors: []string{"Only"},
		Assigns:    map[string][]string{"s.n++": {"First"}, "s.n += 1": {"Second"}},
		Conditions: map[string]string{"s.n > 1": "n > 1"},
		Sync: map[string]modelcheck.Primitive{
			"s.once": {Kind: modelcheck.Once},
			"s.mu":   {Kind: modelcheck.Mutex},
		},
	}
}

// One trip of the loop takes the tally to two.
func TestCountConforms(t *testing.T) {
	modelcheck.Conform(t, model(), "Tally.tla", func() map[string]func() {
		s := &tally{}
		return map[string]func(){"Only": func() { s.count(1) }}
	})
}
