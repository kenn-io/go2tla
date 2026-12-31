package lookalike

// testLedger is code under check that lives in a test file. Its mu is a
// gate, which only looks like a mutex.
type testLedger struct {
	mu      gate
	balance int
}

func (l *testLedger) deposit() {
	l.mu.Lock()
	balance := l.balance
	l.balance = balance + 1
	l.mu.Unlock()
}
