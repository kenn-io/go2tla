// Package unlocked is a fixture: code that reads or writes shared state
// without holding its lock. Each check of it must fail.
package unlocked

import "sync"

type state struct {
	mu     sync.Mutex
	cur    int
	closed bool
	a, b   bool
}

func (s *state) work() {}
func (s *state) bad()  {}

// each writes s.cur once per element before it takes the lock.
func (s *state) each(items []int) {
	for _, s.cur = range items {
	}
	s.mu.Lock()
	s.cur = 0
	s.mu.Unlock()
}

// use reads s.closed in a var declaration before it takes the lock.
func (s *state) use(retry bool) {
	var closed = s.closed
	if retry {
		s.mu.Lock()
		closed = s.closed
		s.mu.Unlock()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !closed {
		s.work()
	}
}

func (s *state) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
}

// reader reads s.a, then s.b. A writer can run between the two reads.
func (s *state) reader() {
	if s.a && s.b {
		s.bad()
	}
}

func (s *state) writer() {
	s.a = false
	s.b = true
}

// either reads s.a, then s.b only when s.a was false.
func (s *state) either() {
	if s.a || s.b {
		return
	}
	s.bad()
}

func (s *state) swap() {
	s.b = false
	s.a = true
}

func get() {}

func (s *state) get() {}

type lease struct{ tunnels int }

type proxy struct {
	mu     sync.Mutex
	leases map[string]*lease
	labels map[string]string
}

// open looks a lease up, lets the lock go, and counts a tunnel on what it
// found. The second ok is another variable, for another lookup.
func (p *proxy) open(id string) {
	p.mu.Lock()
	l, ok := p.leases[id]
	p.mu.Unlock()

	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.labels[id]; ok {
		return
	}
	if !ok {
		return
	}
	l.tunnels++
}

func (p *proxy) revoke(id string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.leases, id)
}

type shared struct{ v int }

// twice assigns to one field through two closures of one name. The key
// starts with a call, so it names no variable to tell apart.
func twice(s *shared) {
	{
		get := func() *shared { return s }
		get().v = 1
	}
	{
		get := func() *shared { return s }
		get().v = 2
	}
}
