// Package atomicbump holds functions of the module given a counter: one
// adds to an atomic field of it, and one asks a method of the package
// whose name starts with Read whether it is ready.
package atomicbump

import "sync/atomic"

// Counter counts saves.
type Counter struct {
	N      atomic.Int64
	closed bool
}

// Bump adds one to c.
func Bump(c *Counter) { c.N.Add(1) }

// Ready reports whether c is open, through a method whose name reads as
// a decoder's.
func Ready(c *Counter) bool { return c.ReadOpen() }

// ReadOpen reads whether c is open.
func (c *Counter) ReadOpen() bool { return !c.closed }
