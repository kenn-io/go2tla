package idleclose

import (
	"testing"

	"go.kenn.io/go2tla"
)

func TestRetirement(t *testing.T) {
	check := modelcheck.Scenario[*slot]{
		Setup: func() *slot {
			return &slot{ready: make(chan struct{}), retired: make(chan struct{})}
		},
		Actors: map[string]func(*slot){
			"Open":    (*slot).finishOpen,
			"Timer":   (*slot).expire,
			"Request": func(s *slot) { s.claim() },
		},
		Rules: map[string]func(*slot) bool{
			"OpenIsRegistered": func(s *slot) bool { return !s.open || !s.removed },
			"ClosingIsIdle":    func(s *slot) bool { return !s.closing || s.users == 0 },
		},
	}
	check.Verify(t, "")

	check.Actors["Timer"] = expireEarly
	t.Log(check.ExpectViolation(t, "", "OpenIsRegistered"))
	check.Actors["Timer"] = (*slot).expire
	check.Actors["Request"] = claimRegardless
	t.Log(check.ExpectViolation(t, "", "ClosingIsIdle"))
	check.Actors["Request"] = func(s *slot) { s.claim() }
	check.Actors["Timer"] = forgetSignal
	t.Log(check.ExpectViolation(t, "", ""))
}

// Without the wait an open can finish after removal.
func expireEarly(s *slot) {
	if s.beginClose() {
		s.mu.Lock()
		s.open = false
		s.removed = true
		s.mu.Unlock()
		close(s.retired)
	}
}

func claimRegardless(s *slot) {
	s.mu.Lock()
	s.users++
	s.mu.Unlock()
}

func forgetSignal(s *slot) {
	if s.beginClose() {
		<-s.ready
		s.mu.Lock()
		s.open = false
		s.removed = true
		s.mu.Unlock()
	}
}
