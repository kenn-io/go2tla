package order

type adder interface{ add(int) }

// silent adds nothing.
type silent struct{}

func (silent) add(int) {}

// hooked holds functions and an interface that an argument's call may replace.
type hooked struct {
	hooks []func(int)
	hook  func(int)
	r     adder
	// others holds objects of a concrete type.
	others []*hooked
	// sent is what the last call of send was given.
	sent, trace int
}

// filled holds send in both elements, one of which the literal gives discard.
func filled() *hooked {
	b := &hooked{}
	b.hooks = []func(int){b.discard, b.send}
	b.hooks[0] = b.send
	b.hook = b.send
	b.r = b
	b.others = []*hooked{b, b}
	return b
}

func (b *hooked) add(n int)     { b.trace = b.trace*10 + n }
func (b *hooked) send(n int)    { b.sent = n }
func (b *hooked) discard(n int) { b.add(8) }

func (b *hooked) slot() int { return 0 }

func (b *hooked) take() int {
	b.hooks[0] = b.discard
	return 7
}

func (b *hooked) index() int {
	b.add(1)
	return 0
}

func (b *hooked) arg() int {
	b.add(2)
	return 3
}

func (b *hooked) get() *hooked {
	b.add(1)
	return b
}

func (b *hooked) none() *hooked {
	b.add(1)
	return nil
}

func (b *hooked) install() int {
	b.add(2)
	b.r = b
	return 3
}

func (b *hooked) replace() int {
	b.hooks[0], b.hooks[1], b.hook = b.discard, b.discard, b.discard
	return 7
}

func (b *hooked) recovered() {
	if recover() != nil {
		b.add(9)
	}
}

// The argument replaces the element the call has found.
func (b *hooked) takenCalled()   { b.hooks[b.slot()](b.take()) }
func (b *hooked) takenDeferred() { defer b.hooks[b.slot()](b.take()) }

// The element is not there, so the argument's call may not run.
func (b *hooked) outOfRangeCalled() {
	defer b.recovered()
	b.hooks[b.index()](b.arg())
}

func (b *hooked) outOfRangeDeferred() {
	defer b.recovered()
	defer b.hooks[b.index()](b.arg())
}

// The argument sets the interface the call is made on.
func (b *hooked) installedCalled() {
	defer b.recovered()
	b.get().r.add(b.install())
	b.add(5)
}

func (b *hooked) installedDeferred() {
	defer b.recovered()
	defer b.get().r.add(b.install())
	b.add(5)
}

// The interface is behind a pointer a call gives.
func (b *hooked) place() *adder { return &b.r }

func (b *hooked) silence() int {
	b.r = silent{}
	return 7
}

func (b *hooked) pointerCalled()   { (*b.place()).add(b.silence()) }
func (b *hooked) pointerDeferred() { defer (*b.place()).add(b.silence()) }

func (b *hooked) fieldCalled()   { b.get().hook(b.replace()) }
func (b *hooked) fieldDeferred() { defer b.get().hook(b.replace()) }
func (b *hooked) fieldStarted()  { go b.get().hook(b.replace()) }

// The field is behind a nil pointer.
func (b *hooked) noBaseCalled() {
	defer b.recovered()
	b.none().hook(b.arg())
}

func (b *hooked) noBaseInterface() {
	defer b.recovered()
	defer b.none().r.add(b.arg())
}

// Go reads an index with a len in it as one with a call.
func (b *hooked) lastCalled()   { b.hooks[len(b.hooks)-1](b.replace()) }
func (b *hooked) lastDeferred() { defer b.hooks[len(b.hooks)-1](b.replace()) }

// reset gives the box other slices.
func (b *hooked) reset() int {
	b.add(3)
	b.hooks = []func(int){b.discard, b.discard}
	b.others = []*hooked{{}, {}}
	return 7
}

// Go takes the part of the slice before the argument's call.
func (b *hooked) partCalled()   { b.hooks[1:][0](b.reset()) }
func (b *hooked) partDeferred() { defer b.hooks[1:][0](b.reset()) }

// There is no part to take, so the argument's call does not run.
func (b *hooked) noPartCalled() {
	defer b.recovered()
	b.hooks = nil
	b.hooks[1:][0](b.reset())
}

// Go fills the map before the argument's call.
func (b *hooked) litCalled() {
	map[bool]adder{true: b.r, false: silent{}}[b.sent == 0].add(b.silence())
}

func (b *hooked) litDeferred() {
	defer map[bool]adder{true: b.r, false: silent{}}[b.sent == 0].add(b.silence())
}

// The same holds for what a method of a concrete type is called on.
func (b *hooked) otherPart()         { b.others[1:][0].add(b.reset()) }
func (b *hooked) otherPartDeferred() { defer b.others[1:][0].add(b.reset()) }

func (b *hooked) lastOther() {
	defer b.recovered()
	b.others = nil
	b.others[len(b.others)-1].add(b.reset())
}

// The functions below fix the order, or have one Go and the model share.

func (b *hooked) replacedCalled()   { b.hooks[0](b.replace()) }
func (b *hooked) replacedDeferred() { defer b.hooks[0](b.replace()) }

// The slice is another one when its element is read.
func (b *hooked) resetCalled()   { b.hooks[1](b.reset()) }
func (b *hooked) resetDeferred() { defer b.hooks[1](b.reset()) }

// A concrete type's method may be called on what a call helps to reach.
func (b *hooked) otherByCall() {
	b.get().others[b.slot()].add(b.reset())
	b.sent = b.others[0].trace
}

func (b *hooked) partFirst() {
	part := b.hooks[1:]
	part[0](b.reset())
}

func (b *hooked) foundFirst() {
	send := b.hooks[len(b.hooks)-1]
	send(b.replace())
}

func (b *hooked) foundFirstDeferred() {
	hook := b.get().hook
	defer hook(b.replace())
}

func (b *hooked) argumentFirst() {
	n := b.replace()
	b.get().hook(n)
}

func (b *hooked) pointerFirst() {
	r := *b.place()
	r.add(b.silence())
}

// noCallInArgument has nothing that could change the interface.
func (b *hooked) noCallInArgument() { b.get().r.add(len(b.hooks)) }
