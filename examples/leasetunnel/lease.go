// Package leasetunnel counts connections admitted under a revocable lease.
package leasetunnel

import "sync"

type lease struct{ connections int }

type gateway struct {
	mu      sync.Mutex
	current *lease
}

func (g *gateway) revoke() {
	g.mu.Lock()
	g.current = nil
	g.mu.Unlock()
}

func (g *gateway) connect() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if l := g.current; l != nil {
		l.connections++
	}
}
