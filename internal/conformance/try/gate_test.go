package try

import (
	"testing"

	"go.kenn.io/go2tla"
)

func model() modelcheck.Model {
	return modelcheck.Model{
		File: "gate.go", Function: "gate.put", Actors: []string{"Putter", "Claimer"},
		Processes: map[string]modelcheck.Process{"Claimer": {File: "gate.go", Function: "gate.claim"}},
		Assigns:   map[string][]string{"g.n++": {"Inc"}},
		Sync:      map[string]modelcheck.Primitive{"g.mu": {Kind: modelcheck.Mutex}},
	}
}

func callers() map[string]func() {
	g := &gate{}
	return map[string]func(){"Putter": g.put, "Claimer": g.claim}
}

// One at a time, the lock is free when the claimer tries, and it gets it.
func TestClaimConforms(t *testing.T) {
	modelcheck.Conform(t, model(), "Count.tla", callers)
}

// The putter holds the lock when the claimer tries, and the try fails.
func TestClaimConformsWhileTheLockIsHeld(t *testing.T) {
	modelcheck.Conform(t, model(), "Count.tla", callers, modelcheck.Interleave("Putter", "Putter", "Claimer", "Claimer"))
}
