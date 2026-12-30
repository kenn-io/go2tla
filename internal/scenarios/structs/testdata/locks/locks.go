// Package locks holds code that copies a struct with a sync.Mutex in it.
// go vet reports each copy, so the file is under testdata, where it is read
// and never built.
package locks

import "sync"

type guarded struct {
	mu sync.Mutex
	n  int
}

func fresh() *guarded { return &guarded{} }

// whole copies a struct that holds a mutex, and the mutex with it.
func whole(g *guarded) {
	var a guarded
	b := a
	b.mu.Lock()
	g.n = b.n
}

func count(c guarded) int { return c.n }

// passed hands such a struct to a function.
func passed(g *guarded) {
	var a guarded
	g.n = count(a)
}

// inPlace locks a mutex in a struct the function holds, where it is.
func inPlace(g *guarded) {
	var a guarded
	a.mu.Lock()
	a.n = 1
	a.mu.Unlock()
	g.n = a.n
}
