package once

import (
	"testing"

	"go.kenn.io/go2tla"
)

func model() modelcheck.Model {
	return modelcheck.Model{
		File: "service.go", Function: "service.use", Actors: []string{"First", "Second", "Reader"},
		Processes:  map[string]modelcheck.Process{"Reader": {File: "service.go", Function: "service.peek"}},
		Calls:      map[string][]string{"s.once.Do": {"Setup"}},
		Conditions: map[string]string{"s.inits > 1": "inits > 1"},
		Sync: map[string]modelcheck.Primitive{
			"s.once": {Kind: modelcheck.Once},
			"s.rw":   {Kind: modelcheck.RWMutex},
		},
	}
}

// The first caller of Do runs the setup and the second finds it done. A
// probe around the setup says which, and the model must take the same step.
func TestUseConforms(t *testing.T) {
	modelcheck.Conform(t, model(), "Setup.tla", func() map[string]func() {
		s := &service{}
		return map[string]func(){"First": s.use, "Second": s.use, "Reader": func() { s.peek() }}
	})
}

// started belongs to the package, not to what the callers build. Each run
// must still find it not yet done.
func TestBootConforms(t *testing.T) {
	model := modelcheck.Model{
		File: "service.go", Function: "service.boot", Actors: []string{"First", "Second"},
		Sync: map[string]modelcheck.Primitive{"started": {Kind: modelcheck.Once}},
	}
	modelcheck.Conform(t, model, "Setup.tla", func() map[string]func() {
		s := &service{}
		return map[string]func(){"First": s.boot, "Second": s.boot}
	})
}
