package order

import (
	"context"
	"sync"
	"sync/atomic"
)

// caller records in trace, one digit each, what finds the function of a call,
// what gives its argument, and the call.
type caller struct {
	trace int
	runs  []func(int)
	hook  func(int)
	other *caller
	sizes []int
	keep  func([]int)
	typed atomic.Int64
	plain int64
	group sync.WaitGroup
}

type runner interface{ run(int) }

type keeper interface{ keepSizes([]int) }

func newCaller() *caller {
	c := &caller{sizes: []int{3}}
	c.runs = []func(int){c.run, c.runOther}
	c.hook = c.run
	return c
}

func (c *caller) add(n int)      { c.trace = c.trace*10 + n }
func (c *caller) run(n int)      { c.add(n) }
func (c *caller) runOther(n int) { c.add(n + 1) }

func (c *caller) arg() int {
	c.add(2)
	return 3
}

func (c *caller) get() *caller {
	c.add(1)
	return c
}

func (c *caller) runner() runner {
	c.add(1)
	return c
}

func (c *caller) pick() func(int) {
	c.add(1)
	return c.run
}

// change puts another function in hook and in runs, beside the call that
// reads one.
func (c *caller) change() int {
	c.hook, c.runs[0] = c.runOther, c.runOther
	return 3
}

func (c *caller) resultCalled()   { c.pick()(c.arg()) }
func (c *caller) resultDeferred() { defer c.pick()(c.arg()) }
func (c *caller) methodCalled()   { c.get().run(c.arg()) }
func (c *caller) methodDeferred() { defer c.get().run(c.arg()) }
func (c *caller) ifaceCalled()    { c.runner().run(c.arg()) }
func (c *caller) ifaceDeferred()  { defer c.runner().run(c.arg()) }

// The argument changes what holds the function, which Go reads after it.
func (c *caller) changedCalled()          { c.hook(c.change()) }
func (c *caller) changedElementCalled()   { c.runs[0](c.change()) }
func (c *caller) changedElementDeferred() { defer c.runs[0](c.change()) }
func (c *caller) changedDeferred()        { defer c.hook(c.change()) }

// A method's receiver is read at the go statement too, before the argument.
func (c *caller) methodStarted() {
	done := make(chan bool)
	go c.get().send(done, c.arg())
	<-done
}

func (c *caller) send(done chan bool, n int) {
	c.add(n)
	done <- true
}

// The receiver is reached through two calls, or through a field of what a call
// gives.
func (c *caller) again() *caller {
	c.add(4)
	return c
}

func (c *caller) nestedCalled()   { c.get().again().run(c.arg()) }
func (c *caller) nestedDeferred() { defer c.get().again().run(c.arg()) }

func (c *caller) selfDeferred() {
	c.other = c
	defer c.get().other.run(c.arg())
}

// A method value given as an argument is made in its place.
func with(f func(int), n int) { f(n) }

func (c *caller) valueCalled()   { with(c.get().run, c.arg()) }
func (c *caller) valueDeferred() { defer with(c.get().run, c.arg()) }

func (c *caller) valueKept() {
	run := c.get().run
	defer run(c.arg())
	c.add(5)
}

// The place an atomic or a wait group is in is found before the argument.
func (c *caller) atomicCalled()   { c.get().typed.Add(int64(c.arg())); c.add(int(c.typed.Load())) }
func (c *caller) atomicDeferred() { defer c.get().typed.Add(int64(c.arg())) }

func (c *caller) addressCalled() {
	atomic.AddInt64(&c.get().plain, int64(c.arg()))
	c.add(int(atomic.LoadInt64(&c.plain)))
}
func (c *caller) addressDeferred() { defer atomic.AddInt64(&c.get().plain, int64(c.arg())) }

func (c *caller) groupDeferred() { defer c.get().group.Add(c.arg()) }

// Finding the function stops the program, and so does the argument.
func (c *caller) bothStopCalled()   { c.runs[5](c.other.trace) }
func (c *caller) bothStopDeferred() { defer c.runs[5](c.other.trace) }
func (c *caller) nilFieldCalled()   { c.other.hook(c.sizes[7]) }
func (c *caller) nilFieldDeferred() { defer c.other.hook(c.sizes[7]) }

func (c *caller) nilMethodCalled()   { c.other.other.run(c.sizes[7]) }
func (c *caller) nilMethodDeferred() { defer c.other.other.run(c.sizes[7]) }

func (c *caller) nilIfaceCalled() {
	var r runner
	r.run(c.sizes[7])
}

func (c *caller) nilIfaceDeferred() {
	var r runner
	defer r.run(c.sizes[7])
}

// The argument makes a slice, which the function keeps and changes.
func (c *caller) keepSizes(sizes []int) {
	c.sizes = sizes
	sizes[0]++
	c.add(c.sizes[0])
}

func (c *caller) madeCalled() {
	c.keep = c.keepSizes
	c.keep([]int{c.arg(), 5})
}

func (c *caller) madeDeferred() {
	c.keep = c.keepSizes
	defer c.keep([]int{c.arg(), 5})
}

func (c *caller) madeThroughInterface() {
	var k keeper = c
	k.keepSizes([]int{c.arg()})
}

// The index in the slice the argument makes stops the program before the
// nil function or interface does.
func (c *caller) nilMadeCalled()   { c.keep([]int{c.sizes[7]}) }
func (c *caller) nilMadeDeferred() { defer c.keep([]int{c.sizes[7]}) }

func (c *caller) nilIfaceMadeCalled() {
	var k keeper
	k.keepSizes(make([]int, c.sizes[7]))
}

func (c *caller) nilContextCalled() {
	var ctx context.Context
	_ = ctx.Value(c.sizes[7])
}

func (c *caller) nilContextDeferred() {
	var ctx context.Context
	defer ctx.Value(c.sizes[7])
}

// What a deferred call runs may be nil: an interface stops the program at
// the defer statement, before the rest of the body, and a function where the
// call runs. A method gets a nil pointer.
func (c *caller) recovered() {
	if recover() != nil {
		c.add(9)
	}
}

func (c *caller) noRunner() runner {
	c.add(1)
	return nil
}

func (c *caller) deferNilIface() {
	defer c.recovered()
	defer c.noRunner().run(c.arg())
	c.add(5)
}

func (c *caller) deferNilFunc() {
	var none func(int)
	defer none(c.arg())
	c.add(5)
}

func (c *caller) deferNilContext() {
	defer c.recovered()
	var ctx context.Context
	defer ctx.Err()
	c.add(5)
}

// absent takes a nil receiver.
type absent struct{ in *caller }

func (a *absent) run(int) {
	if a != nil {
		a.in.add(7)
	}
}

func (c *caller) deferNilPointer() {
	defer c.recovered()
	var a *absent
	defer a.run(c.arg())
	c.add(5)
}

func (c *caller) deferPointerInIface() {
	defer c.recovered()
	var a *absent
	var r runner = a
	defer r.run(c.arg())
	c.add(5)
}

func (c *caller) otherMadeCalled() { c.other.keep([]int{c.sizes[7]}) }
