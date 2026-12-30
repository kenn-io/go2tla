// Package semaphores holds the fixtures for golang.org/x/sync/semaphore's
// Weighted in a scenario check.
package semaphores

import (
	"context"
	"sync"

	"golang.org/x/sync/semaphore"
)

type slots struct {
	held  *semaphore.Weighted
	pause sync.Mutex
	n     int
	// keys holds one semaphore for each key, made when it is first asked
	// for, as a lock per record.
	mu   sync.Mutex
	keys map[string]*semaphore.Weighted
	// What the rules read.
	busy int
	ok   bool
}

func one() *slots { return &slots{held: semaphore.NewWeighted(1)} }
func two() *slots { return &slots{held: semaphore.NewWeighted(2)} }

func empty() *slots { return &slots{} }

// count adds one to n. It reads n, passes a synchronization point, then
// writes it back, so two callers that run it at once can lose an update.
func (s *slots) count() {
	n := s.n
	s.pause.Lock()
	s.pause.Unlock()
	s.n = n + 1
}

// add counts one while it holds a slot.
func (s *slots) add() {
	if err := s.held.Acquire(context.Background(), 1); err != nil {
		return
	}
	defer s.held.Release(1)
	s.count()
}

// try counts one where it gets a slot at once, and counts busy where not.
func (s *slots) try() {
	if !s.held.TryAcquire(1) {
		s.mu.Lock()
		s.busy++
		s.mu.Unlock()
		return
	}
	s.count()
	s.held.Release(1)
}

// lockFor gives the semaphore of a key, made the first time it is asked
// for.
func (s *slots) lockFor(key string) *semaphore.Weighted {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.keys == nil {
		s.keys = make(map[string]*semaphore.Weighted)
	}
	lock := s.keys[key]
	if lock == nil {
		lock = semaphore.NewWeighted(1)
		s.keys[key] = lock
	}
	return lock
}

// keyed counts one under the key's semaphore, released by the function
// the acquire gives back.
func (s *slots) keyed() {
	release, err := s.acquire(context.Background(), "a")
	if err != nil {
		return
	}
	defer release()
	s.count()
}

func (s *slots) acquire(ctx context.Context, key string) (func(), error) {
	lock := s.lockFor(key)
	if err := lock.Acquire(ctx, 1); err != nil {
		return nil, err
	}
	return func() { lock.Release(1) }, nil
}

// keyedB counts under another key, which does not exclude key "a".
func (s *slots) keyedB() {
	release, err := s.acquire(context.Background(), "b")
	if err != nil {
		return
	}
	defer release()
	s.count()
}

// leak takes a slot and never gives it back.
func (s *slots) leak() {
	if err := s.held.Acquire(context.Background(), 1); err != nil {
		return
	}
	s.ok = true
}

// overRelease gives back a slot it does not hold.
func (s *slots) overRelease() {
	s.held.Release(1)
}

// heavy asks for two slots at once.
func (s *slots) heavy() {
	if s.held.TryAcquire(2) {
		s.ok = true
	}
}

// swapped takes the semaphore held points to, defers its release, then
// points held at another: Go releases the one the defer statement read, so
// the first is free again.
func (s *slots) swapped() {
	first := s.held
	s.swap()
	s.ok = first.TryAcquire(1)
}

func (s *slots) swap() {
	if err := s.held.Acquire(context.Background(), 1); err != nil {
		return
	}
	defer s.held.Release(1)
	s.held = semaphore.NewWeighted(1)
}

// kept is swapped with no release: the first stays taken.
func (s *slots) kept() {
	first := s.held
	if err := s.held.Acquire(context.Background(), 1); err != nil {
		return
	}
	s.held = semaphore.NewWeighted(1)
	s.ok = first.TryAcquire(1)
}

// taken is a Setup that takes the one slot.
func taken() *slots {
	s := one()
	if err := s.held.Acquire(context.Background(), 1); err != nil {
		return nil
	}
	return s
}

// stuck is a Setup that would wait for good.
func stuck() *slots {
	s := taken()
	if err := s.held.Acquire(context.Background(), 1); err != nil {
		return nil
	}
	return s
}
