package shapes

import "sync"

// Calls into other functions. Sync gives its meaning only in the function an
// actor runs and in methods called directly on its receiver.

func helpOnce(b *onceBox) { b.once.Do(work) }

// A local each call makes anew.
func localThroughHelper() {
	var b onceBox
	helpOnce(&b)
}

type owner struct {
	box    onceBox
	boxPtr *onceBox
}

// A field of the actor's own receiver.
func (s *owner) receiverThroughHelper() { helpOnce(&s.box) }

// A pointer field, which can point elsewhere.
func (s *owner) pointerThroughHelper() { helpOnce(s.boxPtr) }

var shared onceBox

// A package variable.
func globalThroughHelper() { helpOnce(&shared) }

// A literal called in place judges its parameters by what the call passes.
func literalLocal() {
	var b onceBox
	func(p *onceBox) { p.once.Do(work) }(&b)
}

func (s *owner) literalReceiver() {
	func(p *onceBox) { p.once.Do(work) }(&s.box)
}

// Two actors' receivers of two types pass two values.
type left struct{ state onceBox }

type right struct{ state onceBox }

func (x *left) run()  { helpOnce(&x.state) }
func (x *right) run() { helpOnce(&x.state) }

// A method expression, and a function held in a field.
func (s *owner) helpM(b *onceBox) { b.once.Do(work) }

func (s *owner) methodExpression() { (*owner).helpM(s, &s.box) }

type caller struct {
	box    onceBox
	invoke func(*onceBox)
}

func (c *caller) throughField() { c.invoke(&c.box) }

// Methods called on the actor's own receiver, and on through theirs.
type keeper struct{ mu sync.Mutex }

func (k *keeper) add()     { k.locked() }
func (k *keeper) addDeep() { k.outer() }
func (k *keeper) outer()   { k.locked() }

func (k *keeper) locked() {
	k.mu.Lock()
	k.update()
	k.mu.Unlock()
}

func (k *keeper) update() {
	n := read()
	write(n + 1)
}

// A method called on another variable, and one called through an interface.
func (s *owner) useBox() { s.box.once.Do(work) }

func (s *owner) otherVariable(o *owner) { o.useBox() }

type doer interface{ do() }

func (b *onceBox) do() { b.once.Do(work) }

var h doer

func viaInterface() { h.do() }

// A method promoted from an embedded field runs on that field, not on the
// receiver itself.
type base struct{ once sync.Once }

func (b *base) useOnce() { b.once.Do(work) }

type wrapper struct{ base }

func (w *wrapper) viaEmbedded() { w.useOnce() }

// A value receiver is a copy, so a method called on it runs on that copy,
// not on what the actor shares.
type copyS struct{ once sync.Once }

func (s copyS) run() { s.use() }

func (s *copyS) use() { s.once.Do(work) }

// A pointer receiver calls a value method, which calls a pointer one.
func (s *copyS) viaValue() { s.middle() }

func (s copyS) middle() { s.use() }

// A package variable does not depend on the receiver.
var globalOnce sync.Once

func (s copyS) global() { s.useGlobal() }

func (s *copyS) useGlobal() { globalOnce.Do(work) }

// A method whose receiver has no name.
func (*copyS) unnamed() { globalOnce.Do(work) }

func (s *copyS) viaUnnamed() { s.unnamed() }

// A copy stays a copy through the methods called on it after.
func (s copyS) runDeep() { s.useDeep() }

func (s *copyS) useDeep() { s.use() }

func (s copyS) globalDeep() { s.relay() }

func (s *copyS) relay() { s.useGlobal() }
