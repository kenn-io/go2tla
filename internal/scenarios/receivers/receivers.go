// Package receivers holds the fixtures for a method with a pointer
// receiver called on a value Go takes the address of: a field, an element
// of a slice, or a local.
package receivers

import "sync"

type gate struct {
	mu    sync.Mutex
	pause sync.Mutex
	held  int
}

// acquire counts a holder under the gate's own lock. It reads the count,
// passes a synchronization point, then writes it back, so only the gate's
// lock keeps two holders from losing an update: if each caller locked a
// copy of the gate, both could read 0.
func (g *gate) acquire() {
	g.mu.Lock()
	defer g.mu.Unlock()
	held := g.held
	g.pause.Lock()
	g.pause.Unlock()
	g.held = held + 1
}

// acquireUnlocked is acquire without the gate's lock.
func (g *gate) acquireUnlocked() {
	held := g.held
	g.pause.Lock()
	g.pause.Unlock()
	g.held = held + 1
}

type counter struct{ n int }

func (c *counter) bump()  { c.n++ }
func (c *counter) twice() { c.bump(); c.bump() }

// keep stores its receiver, so it is no other name for a place.
func (c *counter) keep(b *box) { b.saved = c }

type box struct {
	gate  gate
	gates []gate
	rows  []counter
	saved *counter
	// What the rules read.
	n int
}

func fresh() *box { return &box{rows: []counter{{}, {}}} }

// field calls a method on a field held by value: it changes the field.
func (b *box) field() {
	b.gate.acquire()
	b.gate.acquire()
	b.n = b.gate.held
}

// fieldUnlocked counts a holder without the gate's lock.
func (b *box) fieldUnlocked() {
	b.gate.acquireUnlocked()
	b.n = b.gate.held
}

// fieldControl calls it once.
func (b *box) fieldControl() {
	b.gate.acquire()
	b.n = b.gate.held
}

// element calls a method on an element of a slice: it changes the
// element in the array.
func (b *box) element() {
	b.rows[1].bump()
	b.n = b.rows[0].n*10 + b.rows[1].n
}

// elementControl calls it on the other element.
func (b *box) elementControl() {
	b.rows[0].bump()
	b.n = b.rows[0].n*10 + b.rows[1].n
}

// local calls a method that calls another on its receiver, on a local.
func (b *box) local() {
	var c counter
	c.twice()
	b.n = c.n
}

// localControl calls the one that bumps once.
func (b *box) localControl() {
	var c counter
	c.bump()
	b.n = c.n
}

// escaped calls a method on a local whose address is taken: the local is
// an object, and the method changes it.
func (b *box) escaped() {
	var c counter
	p := &c
	c.bump()
	b.n = p.n + 10
}

// escapedControl takes the address after.
func (b *box) escapedControl() {
	var c counter
	p := &c
	b.n = p.n + 10
}

// stored calls a method that keeps its receiver.
func (b *box) stored() {
	var c counter
	c.keep(b)
}

// deferred calls one in a defer.
func (b *box) deferred() {
	var c counter
	defer c.bump()
	b.n = c.n
}

// elementLock takes a lock through an element.
func (b *box) elementLock() {
	b.gates = make([]gate, 1)
	b.gates[0].acquire()
}
