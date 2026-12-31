package leasetunnel

import (
	"testing"

	"go.kenn.io/go2tla"
)

// Both accesses are locked, but the lease can expire between them.
func connectLater(g *gateway) {
	g.mu.Lock()
	l := g.current
	g.mu.Unlock()
	if l != nil {
		g.mu.Lock()
		l.connections++
		g.mu.Unlock()
	}
}

func TestLease(t *testing.T) {
	check := go2tla.Scenario[*gateway]{
		Setup: func() *gateway { return &gateway{current: &lease{}} },
		Actors: map[string]func(*gateway){
			"Client": (*gateway).connect,
			"Admin":  (*gateway).revoke,
		},
		Contract: "Admission.tla",
	}
	check.Verify(t)
	check.Actors["Client"] = connectLater
	t.Log(check.ExpectViolation(t, "OnlyCurrentLease"))
}
