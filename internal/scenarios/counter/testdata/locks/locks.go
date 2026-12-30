// Package locks holds code that copies a sync.Mutex. go vet reports each
// copy, so the file is under testdata, where it is read and never built.
package locks

import "sync"

type guarded struct {
	mu sync.Mutex
	n  int
}

func fresh() *guarded { return &guarded{} }

func freshMutex() (m sync.Mutex) { return }

// overwrite puts a new mutex over one it holds. In Go a caller waiting on
// the old one waits for ever.
func overwrite(g *guarded) {
	g.mu.Lock()
	g.n = 1
	g.mu = freshMutex()
}

func given(g *guarded) {
	other := &guarded{mu: freshMutex()}
	other.n = 1
}

func alone() (m sync.Mutex) { return }

func locks(m sync.Mutex) { m.Lock() }
