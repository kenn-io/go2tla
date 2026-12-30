// Package copy copies a typed atomic, which go vet reports, so it is under
// testdata, where it is read and never built.
package copy

import "sync/atomic"

type counter struct{ n atomic.Int64 }

func fresh() *counter { return &counter{} }

func copyIt(c *counter) {
	n := c.n
	_ = n.Load()
}

func copyIntoSlice(c *counter) {
	var history []atomic.Int64
	history = append(history, c.n)
	_ = history
}

func copyThroughPointer(c *counter) {
	p := new(atomic.Int64)
	n := *p
	_ = n.Load()
}
