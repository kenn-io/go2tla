// Package jwks shares a signing-key refresh for one issuer during one cooldown.
package jwks

import "sync"

type window struct {
	mu      sync.Mutex
	started bool
	done    chan struct{}
}

func newWindow() *window { return &window{done: make(chan struct{})} }

// On a key miss, join an existing refresh even if it already finished.
func (w *window) refresh(fetch func()) {
	w.mu.Lock()
	if w.started {
		w.mu.Unlock()
		<-w.done
		return
	}
	w.started = true
	w.mu.Unlock()
	fetch()
	close(w.done)
}
