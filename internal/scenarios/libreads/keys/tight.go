package keys

import (
	"fmt"
	"io"
	"sort"
	"sync/atomic"
)

// Each function here passes what it is given on to one that does more
// than read it in a way that looks like a read.

type set map[*Counter]bool

// SetEach keys a map of a named map type with the counter, and zeroes each
// key.
func SetEach(c *Counter) { setEach(c) }

func setEach(c *Counter) {
	m := set{c: true}
	for p := range m {
		p.N = 0
	}
}

// CopyOut copies the counters into a slice of its own and zeroes the first.
func CopyOut(cs []*Counter) { copyOut(cs) }

func copyOut(cs []*Counter) {
	dst := make([]*Counter, len(cs))
	copy(dst, cs)
	dst[0].N = 0
}

// ZeroSecond passes the counter on to a variadic function that zeroes it.
func ZeroSecond(c *Counter) { zeroAll(nil, c) }

func zeroAll(cs ...*Counter) { cs[1].N = 0 }

// SwapFirst swaps the numbers through a conversion to sort.IntSlice.
func SwapFirst(xs []int) { swapFirst(xs) }

func swapFirst(xs []int) { sort.IntSlice(xs).Swap(0, 1) }

// Meter counts what is written to it.
type Meter struct{ N int }

func (m *Meter) Write(p []byte) (int, error) {
	m.N++
	return len(p), nil
}

// Measure passes the meter on as an io.Writer, which calls its Write.
func Measure(m *Meter) { write(m) }

func write(w io.Writer) { _, _ = w.Write(nil) }

// Printed passes the meter on to fmt.Fprint, which calls its Write.
func Printed(m *Meter) { printTo(m) }

func printTo(m *Meter) { fmt.Fprint(m, "x") }

// Flag holds an atomic.
type Flag struct{ On atomic.Bool }

// Raise stores into the atomic the flag holds.
func Raise(f *Flag) { raise(f) }

func raise(f *Flag) { f.On.Store(true) }

// Shown passes the counter on to a function of the package named print.
func Shown(c *Counter) { show(c) }

func show(c *Counter) { print(c) }

func print(c *Counter) { c.N++ }
