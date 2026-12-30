// Package ignored is a fixture that runs: code in which probes fire where
// the model has no step. Its test checks that such a probe is left out of
// the recording and does not fail it.
package ignored

import "sync"

type box struct {
	mu sync.Mutex
	n  int
}

// run reaches step three ways: followed by the model, through audit, which
// the model does not read, and through retry, which calls itself.
func (c *box) run() {
	c.step()
	c.audit()
	c.retry(1)
}

func (c *box) step() {
	c.lock()
	c.n++
	c.mu.Unlock()
}

func (c *box) lock() { c.mu.Lock() }

func (c *box) audit() { c.step() }

func (c *box) retry(n int) {
	if n > 0 {
		c.retry(n - 1)
	}
	c.mu.Lock()
	c.n++
	c.mu.Unlock()
}

// watch names its receiver k, so the mutex that run's model knows as c.mu
// is k.mu here, and the model gives it no meaning.
func (k *box) watch() {
	k.lock()
	k.n++
	k.mu.Unlock()
}
