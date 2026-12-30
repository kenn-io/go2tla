package steps

import "sync"

// This file holds fixtures added after steps.go, so that the lines of
// steps.go, which the tests name, stay where they are.

type guarded struct {
	mu, turn sync.Mutex
	a, b     int
	held     bool
}

// keep takes the lock and returns with it held.
func (g *guarded) keep() {
	g.mu.Lock()
	g.a++
}

// hold takes the lock, says so under turn, and returns with it held.
func (g *guarded) hold() {
	g.turn.Lock()
	g.mu.Lock()
	g.held = true
	g.turn.Unlock()
}

// release frees the lock when hold has taken it. The lock it frees is
// another caller's, which Go allows. It reads who holds the lock from held
// and not from TryLock, which may fail on a free mutex too.
func (g *guarded) release() {
	g.turn.Lock()
	if g.held {
		g.mu.Unlock()
	}
	g.turn.Unlock()
}

// releaseAnyway is the control for release: it unlocks whether or not
// anybody holds the lock.
func (g *guarded) releaseAnyway() {
	g.turn.Lock()
	g.mu.Unlock()
	g.turn.Unlock()
}

type stack struct {
	mu  sync.Mutex
	top *entry
}

type entry struct{ below *entry }

// push puts a new entry on the stack.
func (s *stack) push() {
	s.mu.Lock()
	s.top = &entry{below: s.top}
	s.mu.Unlock()
}

// idle is the control for push: it adds nothing.
func (s *stack) idle() {
	s.mu.Lock()
	s.mu.Unlock()
}

type seen struct {
	mu          sync.Mutex
	n           int
	done, found int
}

// finish sets n under the lock, and done after it has let the lock go.
func (s *seen) finish() {
	s.mu.Lock()
	s.n = 1
	s.mu.Unlock()
	s.done = 1
}

// finishRelocked is the control for finish: it takes the lock again before
// it sets done, so there is a synchronization point between the two.
func (s *seen) finishRelocked() {
	s.mu.Lock()
	s.n = 1
	s.mu.Unlock()
	s.mu.Lock()
	s.done = 1
	s.mu.Unlock()
}

// find sets found when it sees n set, under the lock.
func (s *seen) find() {
	s.mu.Lock()
	if s.n == 1 {
		s.found = 1
	}
	s.mu.Unlock()
}

// lockTwice waits for a lock it holds itself.
func (g *guarded) lockTwice() {
	g.mu.Lock()
	g.mu.Lock()
}
