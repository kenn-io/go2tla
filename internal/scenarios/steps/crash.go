package steps

import "sync"

// This file holds a fixture added after steps.go, so that the lines of
// steps.go, which the tests name, stay where they are.

type fragile struct {
	mu   sync.Mutex
	a, b int
	gone *fragile
}

// crash changes a, stops the program through a nil pointer, and never
// changes b.
func (f *fragile) crash() {
	f.mu.Lock()
	f.a++
	f.gone.a = 1
	f.b++
	f.mu.Unlock()
}
