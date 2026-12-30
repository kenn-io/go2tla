package stubs

import (
	"crypto/sha256"
	"io"

	"go.kenn.io/go2tla/internal/scenarios/stubs/feed"
)

// crate is a generic type of the package, whose methods a stub can stand in
// for.
type crate[T any] struct {
	held T
	// opened is closed by a stub, and by no code of the package.
	opened chan struct{}
}

func (c *crate[T]) get() T { return c.held }

// again calls another method of its own receiver.
func (c *crate[T]) again() T { return c.get() }

// chest is another name of crate.
type chest[T any] = crate[T]

// ranked takes a key Go can compare. No code calls its method.
type ranked[K comparable, V any] struct {
	key  K
	held V
}

func (r ranked[K, V]) value() V { return r.held }

// supply is a generic interface no type of the package implements.
type supply[T any] interface{ next() T }

// lot has get by embedding a crate.
type lot[T any] struct{ *crate[T] }

// happening is another name of event.
type happening = event

// size is the length of an array.
const size = 4

// opener takes what its crates, its supply and its stream give.
type opener struct {
	crate  *crate[event]
	named  *crate[happening]
	bytes  *crate[[]byte]
	array  *crate[[size]byte]
	sum    *crate[[sha256.Size]byte]
	supply supply[event]
	stream *feed.Stream[event]
	// address holds a url.URL.
	address *crate[feed.Address]
	// boxed is a crate held by value.
	boxed crate[event]
	got   int
}

func freshOpener() *opener {
	return &opener{
		crate:   &crate[event]{held: event{n: 1}, opened: make(chan struct{})},
		named:   &crate[happening]{held: event{n: 1}},
		bytes:   &crate[[]byte]{held: []byte("1")},
		array:   &crate[[size]byte]{},
		sum:     &crate[[sha256.Size]byte]{},
		address: &crate[feed.Address]{},
	}
}

// Each of these calls a method of an instance.
func (o *opener) open()      { o.got = o.crate.get().n }
func (o *opener) openNamed() { o.got = o.named.get().n }
func (o *opener) openBytes() { o.got = len(o.bytes.get()) }
func (o *opener) openArray() { held := o.array.get(); o.got = int(held[0]) }
func (o *opener) openSum()   { held := o.sum.get(); o.got = int(held[0]) }

// Each of these calls one in generic code, which names the type by a type
// parameter.
func (o *opener) inFunction()   { o.got = taken(o.crate).n }
func (o *opener) inNested()     { o.got = passed(o.crate).n }
func (o *opener) inMethod()     { o.got = o.crate.again().n }
func (o *opener) inDefer()      { deferred(o.crate); o.got = o.crate.held.n }
func (o *opener) inExpression() { o.got = expressed(o.crate).n }
func (o *opener) inValue()      { o.got = valued(o.crate).n }
func (o *opener) inEmbedding()  { o.got = unpacked(lot[event]{o.crate}).n }
func (o *opener) inInterface()  { o.got = nexted(o.supply).n }
func (o *opener) inStream()     { o.got = received(o.stream).n }

// inBoxed calls a method that calls another on a crate held by value.
func (o *opener) inBoxed() { o.got = o.boxed.again().n }

// written and counted are what a stub reads and writes. Only an init
// function changes them, the second by the stub it calls.
var written, counted = map[string]int{"n": 1}, map[string]int{"n": 1}

func init() {
	written["n"] = 7
	taken(&crate[event]{})
}

// count reads what the init function's call left.
func (o *opener) count() { o.got = counted["n"] }

// inGoroutines starts one go statement with two types, and waits for what
// the second starts.
func (o *opener) inGoroutines() {
	started(o.bytes)
	started(o.crate)
	<-o.crate.opened
	o.got = o.crate.held.n
}

// inBoth calls one generic function with two types.
func (o *opener) inBoth() {
	if len(taken(o.bytes)) == 7 {
		o.got = taken(o.crate).n
	}
}

// inAddress names a type of a package this one does not import.
func (o *opener) inAddress() {
	if a := taken(o.address); a.Host == "seven" {
		o.got = 7
	}
}

// inFunctions calls a method of two instances whose type arguments print
// alike.
func (o *opener) inFunctions() {
	type item struct{ n int }
	o.got = taken(&crate[item]{held: item{n: 3}}).n
	o.inAnother()
}

func (o *opener) inAnother() {
	type item struct{ n int }
	o.got += taken(&crate[item]{held: item{n: 4}}).n
}

// numbers is a supply of the package.
type numbers struct{ n int }

func (s *numbers) next() int {
	supplied = s.n
	return s.n
}

// supplied is what an init function's call of next left.
var supplied int

func init() { nexted[int](&numbers{n: 7}) }

// tallied is what an init function's call of next leaves where it is on the
// interface itself.
var tallied int

type tally struct{}

func (tally) next() int {
	tallied = 7
	return 0
}

func init() {
	var s supply[int] = tally{}
	s.next()
}

// consumed is what the stub of the init function's call leaves.
var consumed = map[string]int{"n": 1}

func consume[T any](s *feed.Stream[T]) { s.Recv() }

func init() { consume(feed.NewStream(7)) }

func (o *opener) inConsumed() { o.got = consumed["n"] }

// vault is a generic sink.
type vault[T any] struct{}

func (vault[T]) put(n *int, _ T) { vaulted = 7 }

// vaulted is what an init function's call of a generic type's put leaves.
var vaulted int

func init() {
	var s sink[string] = vault[string]{}
	s.put(new(int), "")
}

// well and tap each give a value. Their methods have names of their own,
// since a call counts as one of every method like it.
type well[T any] interface{ draw() T }

type tap[T any] interface{ pour() T }

// covered and closed add a method that shaft and barrel do not have.
type covered[T any] interface {
	draw() T
	cover()
}

type closed interface {
	pour() int
	shut()
}

// lid and cork have the first method by embedding an interface.
type lid[T any] struct{ well[T] }

func (lid[T]) cover() {}

type cork struct{ tap[int] }

func (cork) shut() {}

type shaft struct{}

func (shaft) draw() int {
	drawn = 7
	return 0
}

type barrel struct{}

func (barrel) pour() int {
	poured = 7
	return 0
}

// drawn and poured are what the init functions' calls leave.
var drawn, poured int

func drew[E any](w covered[E]) { w.draw() }

func init() { drew[int](lid[int]{shaft{}}) }

func init() {
	var c closed = cork{barrel{}}
	c.pour()
}

func (o *opener) inDrawn()  { o.got = drawn }
func (o *opener) inPoured() { o.got = poured }

// motor is what engine implements and gear, which has no halt, does not.
type motor interface {
	crank()
	halt()
}

// An engine's crank starts a goroutine, which no check runs before Setup.
type engine struct{}

func (engine) crank() { go func() {}() }
func (engine) halt()  {}

type gear struct{}

func (gear) crank() { cranked = 7 }

// cog has both names, but its halt takes a number.
type cog struct{}

func (cog) crank()   { cranked = 7 }
func (cog) halt(int) {}

// keg has a pour that gives another type than the one behind a cork.
type keg struct{}

func (keg) pour() string {
	spilled = 7
	return ""
}

var spilled int

func (o *opener) inSpilled() { o.got = spilled }

// pump is what bilge implements.
type pump interface {
	prime()
	drain()
}

type bilge struct{}

func (bilge) prime() { primed = 7 }
func (bilge) drain() {}

// inlet has no Close. A value of io.NopCloser has one, and holds an inlet.
type inlet struct{}

func (inlet) Read([]byte) (int, error) {
	filled = 7
	return 0, io.EOF
}

var cranked, primed, filled int

func init() {
	var m motor = engine{}
	m.crank()
}

func init() {
	var p pump = bilge{}
	p.prime()
}

func init() {
	r := io.NopCloser(inlet{})
	r.Read(nil)
}

func (o *opener) inCranked() { o.got = cranked }
func (o *opener) inPrimed()  { o.got = primed }
func (o *opener) inFilled()  { o.got = filled }

// signpost has a method that takes a list of texts.
type signpost interface{ mark([]string) }

type tag struct{}

func (tag) mark([]string) { go func() {}() }

// marker has a method of the same name that takes a number.
type marker[T any] struct{ _ T }

func (marker[T]) mark(int) { posted = 7 }

// scribe has one that takes any number of texts.
type scribe struct{}

func (scribe) mark(...string) { posted = 7 }

var posted int

func init() {
	var l signpost = tag{}
	l.mark(nil)
}

func (o *opener) inPosted() { o.got = posted }

func (o *opener) inVault() { o.got = vaulted }

func (o *opener) inOwn()  { o.got = nexted[int](&numbers{n: 7}) }
func (o *opener) inInit() { o.got = supplied }

// sink says in n what it did with a value.
type sink[T any] interface{ put(n *int, v T) }

type sevens struct{}

func (sevens) put(n *int, _ string) { *n = 7 }

func (o *opener) inSink() { sunk[string](o, sevens{}, "") }

func sunk[E any](o *opener, s sink[E], v E) { s.put(&o.got, v) }

func (o *opener) inTally() { o.got = tallied }

func taken[E any](c *crate[E]) E          { return c.get() }
func passed[E any](c *crate[E]) E         { return taken(c) }
func deferred[E any](c *crate[E])         { defer c.get() }
func expressed[E any](c *crate[E]) E      { return (*crate[E]).get(c) }
func valued[E any](c *crate[E]) E         { get := c.get; return get() }
func unpacked[E any](l lot[E]) E          { return l.get() }
func nexted[E any](s supply[E]) E         { return s.next() }
func received[E any](s *feed.Stream[E]) E { e, _ := s.Recv(); return e }
func started[E any](c *crate[E])          { go c.get() }
