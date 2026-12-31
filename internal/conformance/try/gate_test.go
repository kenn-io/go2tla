package try

import (
	"testing"

	"go.kenn.io/go2tla"
)

func model() go2tla.Model {
	return go2tla.Model{
		File: "gate.go", Function: "gate.put", Actors: []string{"Putter", "Claimer"},
		Processes: map[string]go2tla.Process{"Claimer": {File: "gate.go", Function: "gate.claim"}},
		Assigns:   map[string][]string{"g.n++": {"Inc"}},
		Sync:      map[string]go2tla.Primitive{"g.mu": {Kind: go2tla.Mutex}},
	}
}

func callers() map[string]func() {
	g := &gate{}
	return map[string]func(){"Putter": g.put, "Claimer": g.claim}
}

// One at a time, the lock is free when the claimer tries, and it gets it.
func TestClaimConforms(t *testing.T) {
	go2tla.Conform(t, model(), "Count.tla", callers)
}

// The putter holds the lock when the claimer tries, and the try fails.
func TestClaimConformsWhileTheLockIsHeld(t *testing.T) {
	go2tla.Conform(t, model(), "Count.tla", callers, go2tla.Interleave("Putter", "Putter", "Claimer", "Claimer"))
}
