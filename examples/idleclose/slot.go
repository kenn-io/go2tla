// Package idleclose manages one resource while it opens and retires.
package idleclose

import "sync"

type slot struct {
	mu                     sync.Mutex
	ready, retired         chan struct{}
	open, removed, closing bool
	users                  int
}

func (s *slot) finishOpen() {
	s.mu.Lock()
	s.open = true
	s.mu.Unlock()
	close(s.ready)
}

func (s *slot) beginClose() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.users != 0 {
		return false
	}
	s.closing = true
	return true
}

func (s *slot) expire() {
	if s.beginClose() {
		<-s.ready
		s.mu.Lock()
		s.open = false
		s.removed = true
		s.mu.Unlock()
		close(s.retired)
	}
}

// A caller that loses the race must wait before trying a replacement.
func (s *slot) claim() bool {
	s.mu.Lock()
	if s.closing {
		s.mu.Unlock()
		<-s.retired
		return false
	}
	s.users++
	s.mu.Unlock()
	return true
}
