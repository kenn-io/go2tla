package oneway

import (
	"sync"
	"sync/atomic"
)

// gauge has parts that may be missing.
type gauge struct {
	mu    sync.Mutex
	level *atomic.Int64
	child *entry
	byN   map[int]int
	reads int
}

func (g *gauge) read() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.reads++
}

func (g *gauge) fill() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.child = &entry{n: -1}
}

// halls has two pools of its own and two it points to.
type halls struct {
	left, right *pool
	east, west  counter
	meter       *meter
}

// meter counts by a field with the name of the one of a pool.
type meter struct{ running int }

func (m *meter) tick() {
	m.running++
	m.running--
}

type counter struct{ n, max int }

func (h *halls) busyRight() {
	h.right.mu.Lock()
	defer h.right.mu.Unlock()
	h.right.running++
	h.west.n++
	h.west.n--
	h.right.running--
}

// spelled writes n++ and n-- out.
func (p *pool) spelled() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.running = p.running + 1
	p.running = p.running - 1
}
