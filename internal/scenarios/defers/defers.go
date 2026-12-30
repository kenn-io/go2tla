// Package defers holds the fixtures for defer in a scenario check.
package defers

import (
	"strconv"
	"sync"
)

type counter struct {
	mu  sync.Mutex
	n   int
	out int
}

func fresh() *counter { return &counter{} }

// add holds the lock from the read to the write, and lets it go when it
// returns.
func (c *counter) add() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.n++
}

// addRelocked lets the lock go between the read and the write: two callers
// can lose an update.
func (c *counter) addRelocked() {
	c.mu.Lock()
	n := c.n
	c.mu.Unlock()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.n = n + 1
}

// get returns n under the lock, which it lets go after the result is read.
func (c *counter) get() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.n
}

// addViaGet adds through a call that returns with a deferred unlock.
func (c *counter) addViaGet() {
	n := c.get()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.n = n + 1
}

// push writes a digit to out.
func (c *counter) push(d int) { c.out = c.out*10 + d }

// The last defer runs first.
func (c *counter) twoDefers() {
	defer c.push(1)
	defer c.push(2)
	c.push(4)
}

// A defer that did not run arms nothing.
func (c *counter) skipped() {
	if c.n > 0 {
		defer c.push(9)
	}
	defer c.push(4)
	c.push(2)
}

// The deferred calls run on every way out of the function.
func (c *counter) early() {
	defer c.push(2)
	c.push(4)
	if c.out > 0 {
		return
	}
	c.push(7)
}

// Each call of a function arms its own defers.
func (c *counter) twice() {
	c.early()
	c.early()
}

// A deferred literal that unlocks after the update holds the lock to the
// end of it.
func (c *counter) addInALiteral() {
	c.mu.Lock()
	defer func() {
		c.n++
		c.mu.Unlock()
	}()
}

// One that writes what was read under an earlier hold of the lock lets
// two callers lose an update.
func (c *counter) addAfterTheUnlock() {
	c.mu.Lock()
	n := c.n
	defer func() {
		c.mu.Lock()
		c.n = n + 1
		c.mu.Unlock()
	}()
	c.mu.Unlock()
}

// A deferred literal sets a named result after the return gave it a value.
func (c *counter) result() (n int) {
	defer func() { n = n*10 + 7 }()
	return 3
}

func (c *counter) storeResult() { c.out = c.result() }

// A literal reads a variable when it runs, not when it is deferred, and a
// return in it ends the literal alone.
func (c *counter) readsLate() {
	x := 1
	defer func() {
		if c.n > 0 {
			return
		}
		c.push(x)
	}()
	x = 2
	c.push(4)
}

// The literal returns early, skips its push, and the defer before it still
// runs.
func (c *counter) returnsEarly() {
	c.n = 1
	defer c.push(1)
	defer func() {
		if c.n > 0 {
			return
		}
		c.push(9)
	}()
	c.push(4)
}

// A constant of another package is a constant.
func (c *counter) importedConstant() {
	defer c.push(strconv.IntSize / 16)
	c.push(1)
}

// Go reads the receiver and the arguments at the defer statement: what
// changes after it does not reach the call.
func (c *counter) receiverChanges() {
	defer c.push(1)
	c = &counter{}
	c.push(2)
}

func (c *counter) argumentIsAField() {
	c.n = 2
	defer c.push(c.n)
	c.n = 3
}

type item struct{ n int }

func (c *counter) save(v item) { c.out = v.n }

func (c *counter) structChanges() {
	v := item{n: 1}
	defer c.save(v)
	v.n = 2
}

// The return gives n its value after the defer read it.
func (c *counter) namedResult() (n int) {
	n = 5
	defer c.push(n)
	return 4
}

func (c *counter) callNamedResult() { c.namedResult() }

// A literal's parameter is given at the defer, and the variable it closes
// over is read when it runs.
func (c *counter) literalWithAParameter() {
	x := 1
	defer func(d int) { c.push(d*10 + x) }(x)
	x = 2
}

// A mutex in a struct the function holds is locked and let go where it is.
func (c *counter) localLock() {
	var v struct {
		mu sync.Mutex
		n  int
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	v.n++
	c.out = v.n
}

// A defer in an else branch, or in a case, runs after one written below
// the if or the switch.
func (c *counter) elseThenAfter() {
	if c.n > 0 {
		defer c.push(3)
	} else {
		defer c.push(1)
	}
	defer c.push(2)
}

func (c *counter) caseThenAfter() {
	switch c.n {
	case 1:
		defer c.push(3)
	default:
		defer c.push(1)
	}
	defer c.push(2)
}
