package longsteps

import (
	"sync"
	"sync/atomic"
)

// seats lets in as many callers as there is room for, unless it is held.
type seats struct {
	mu    sync.Mutex
	taken []string
	over  bool
	max   int
	held  bool
}

// claim looks, lets go of the lock, and claims by what it saw. What it saw is
// false both times, which is all of the bug.
func (s *seats) claim(name string) {
	s.mu.Lock()
	full := len(s.taken) >= s.max
	held := s.held
	s.mu.Unlock()
	if full || held {
		return
	}
	s.mu.Lock()
	s.taken = append(s.taken, name)
	s.over = len(s.taken) > s.max
	s.mu.Unlock()
}

// table is a database, which the test stands in for.
type table interface {
	read(key string) int
	write(key string, n int)
}

type counts struct{ rows table }

// add reads a count and writes it back, with nothing to hold the row between.
func (c *counts) add(key string) {
	n := c.rows.read(key)
	c.rows.write(key, n+1)
}

// quota is spent by callers, one at a time.
type quota struct {
	mu   sync.Mutex
	left int
}

// spend takes one, and keeps the lock where there is none to take.
func (q *quota) spend() bool {
	q.mu.Lock()
	if q.left == 0 {
		return false
	}
	q.left--
	q.mu.Unlock()
	return true
}

// resize adds room where it is asked to. Which way it went, its next lock
// does not say.
func (s *seats) resize(more bool) {
	s.mu.Lock()
	if more {
		by := len(s.taken)
		s.max += by
	}
	s.mu.Unlock()
}

// board is read by many and written by one.
type board struct {
	mu   sync.RWMutex
	text string
}

// readTwice takes the read lock again while it has it.
func (b *board) readTwice() string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.text
}

func (b *board) write(text string) {
	b.mu.Lock()
	b.text = text
	b.mu.Unlock()
}

// poll is looked at in a loop, whose every turn starts at one operation.
type poll struct {
	hits  atomic.Int64
	ended atomic.Bool
}

func (p *poll) wait() {
	for range 3 {
		seen := p.hits.Load()
		if seen > 0 {
			return
		}
	}
}

func (p *poll) hit() {
	p.ended.Store(true)
	p.hits.Add(1)
}

// pair has two locks, which its callers take in opposite orders.
type pair struct{ outer, inner sync.RWMutex }

func (p *pair) down() {
	p.outer.Lock()
	p.inner.Lock()
	p.inner.Unlock()
	p.outer.Unlock()
}

func (p *pair) up() {
	p.inner.RLock()
	p.outer.RLock()
	p.outer.RUnlock()
	p.inner.RUnlock()
}
