package jwks

import (
	"testing"

	"go.kenn.io/go2tla"
)

func TestRefresh(t *testing.T) {
	m := modelcheck.Model{
		File: "refresh.go", Function: "window.refresh",
		Actors:     []string{"First", "Second"},
		Sync:       map[string]modelcheck.Primitive{"w.mu": {Kind: modelcheck.Mutex}},
		Conditions: map[string]string{"w.started": "reserved"},
		Assigns:    map[string][]string{"w.started": {"Reserve"}},
		Calls:      map[string][]string{"fetch": {"Request"}},
		Closes:     map[string][]string{"w.done": {"Publish"}},
		Receives:   map[string][]string{"w.done": {"Join"}},
	}
	modelcheck.Verify(t, m, "Refresh.tla")

	// Ignore the reservation so both callers fetch.
	m.Assigns = nil
	t.Log(modelcheck.ExpectViolation(t, m, "Refresh.tla", "SingleRefresh"))

	// Move the request into the critical section at the reservation.
	m.Assigns = map[string][]string{"w.started": {"Reserve", "Request"}}
	m.Calls = nil
	t.Log(modelcheck.ExpectViolation(t, m, "Refresh.tla", "UnlockedRequest"))
}
