package scenario

// The scenario's functions are in a file other than the one the test names.

func fresh() *tally { return &tally{} }

// add counts one under the lock.
func add(t *tally) {
	t.mu.Lock()
	n := t.n
	t.n = n + 1
	t.mu.Unlock()
}

// addRelocked lets go of the lock between the read and the write.
func addRelocked(t *tally) {
	t.mu.Lock()
	n := t.n
	t.mu.Unlock()
	t.mu.Lock()
	t.n = n + 1
	t.mu.Unlock()
}
