// Package inits holds the fixtures for package variables whose
// initializers call the package, which Go runs before any code.
package inits

import (
	"net/http"
	"os"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"go.kenn.io/go2tla/internal/scenarios/inits/hooklib"
)

// counter is what a sink keeps, under a lock.
type counter struct {
	mu sync.Mutex
	n  int
}

func newCounter(n int) *counter { return &counter{n: n} }

// add counts more under the lock.
func (c *counter) add(n int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.n += n
}

// derived reads base, which Go initializes first though it is declared
// after.
var derived = plusTwo(base)

var base = newCounter(40)

func plusTwo(c *counter) int { return c.n + 2 }

// sink is what Default gives, as diagnostics keeps its default sink.
var sink = newCounter(40)

// Default gives the sink the package made when it started.
func Default() *counter { return sink }

// host is what the computer says its name is.
var host = hostName()

func hostName() string {
	name, err := os.Hostname()
	if err != nil {
		return ""
	}
	return name
}

// weird is a variable whose initializer the check cannot read.
var weird = unreadable()

func unreadable() int {
	c := complex(2, 1)
	return int(real(c))
}

type box struct{ out int }

func fresh() *box { return &box{} }

// readDerived stores what derived holds: 42.
func (b *box) readDerived() { b.out = derived }

// readDerivedControl stores what base holds: 40.
func (b *box) readDerivedControl() { b.out = base.n }

// addToDefault adds to the default sink twice.
func (b *box) addToDefault() {
	Default().add(1)
	Default().add(1)
	b.out = Default().n
}

// addToDefaultControl adds once.
func (b *box) addToDefaultControl() {
	Default().add(1)
	b.out = Default().n
}

// readHost stores 1 where the name is empty and 2 where it is not.
func (b *box) readHost() {
	if host == "" {
		b.out = 1
		return
	}
	b.out = 2
}

// readWeird reads the variable whose initializer the check cannot read.
func (b *box) readWeird() { b.out = weird }

// viaStub calls a function a stub stands in for.
func (b *box) viaStub() { b.out = count() }

func count() int { return 0 }

// mode is what init sets, through a function of the package.
var mode = "off"

// retries is set by init alone.
var retries int

func init() {
	mode = pickMode()
	retries = 3
}

func pickMode() string { return "on" }

// readMode stores 42 where init set the mode and the retries.
func (b *box) readMode() {
	if mode == "on" {
		b.out = 39 + retries
	}
}

// readModeControl stores 42 where the mode is what it was declared with.
func (b *box) readModeControl() {
	if mode == "off" {
		b.out = 39 + retries
	}
}

// greeting is read, not changed, by an init function whose code the check
// cannot read.
var greeting = "hi"

func init() {
	if greeting[:1] == "" {
		unreadableInit()
	}
}

func unreadableInit() {
	c := complex(1, 1)
	_ = real(c)
}

// readGreeting stores 42 where greeting is what it is declared with.
func (b *box) readGreeting() {
	if greeting == "hi" {
		b.out = 42
	}
}

// readGreetingControl stores 42 where it is not.
func (b *box) readGreetingControl() {
	if greeting != "hi" {
		b.out = 42
	}
}

// hits is changed by an initializer whose result nothing reads.
var hits = newCounter(0)

var _ = bumpHits()

func bumpHits() int {
	hits.add(42)
	return 0
}

// first and second come from one call; the scenario reads first alone.
var first, second = pair()

func pair() (int, int) { return 40, 2 }

// defaultBox is made by the function Setup is too.
var defaultBox = fresh()

// worker starts a goroutine while the package initializes.
var worker = startWorker()

func startWorker() *counter {
	c := newCounter(0)
	go func() { c.add(1) }()
	return c
}

// order is changed by an init function of each of two files, in the
// order of their names: 1 then 2.
var order int

func (b *box) readHits() { b.out = hits.n }

func (b *box) readHitsControl() { b.out = hits.n + 1 }

func (b *box) readFirst() { b.out = first + 2 }

func (b *box) readFirstControl() { b.out = first }

func (b *box) readDefaultBox() { b.out = defaultBox.out + 42 }

func (b *box) readDefaultBoxControl() { b.out = defaultBox.out + 41 }

func (b *box) readWorker() { b.out = worker.n }

func (b *box) readOrder() { b.out = order + 30 }

func (b *box) readOrderControl() { b.out = order }

// aliased is changed by an init function through a copy of the pointer.
var aliased = newCounter(1)

func init() {
	c := aliased
	c.add(41)
}

// limits is a struct of values an init function only reads.
var limits = struct{ n int }{n: 42}

func init() {
	if limits.n < 0 {
		unreadableInit()
	}
}

func (b *box) readAliased() { b.out = aliased.n }

func (b *box) readAliasedControl() { b.out = aliased.n + 1 }

func (b *box) readLimits() { b.out = limits.n }

func (b *box) readLimitsControl() { b.out = limits.n - 1 }

// plain is declared with a constant and changed by an initializer whose
// result nothing reads.
var plain = 1

var _ = setPlain()

func setPlain() int {
	plain = 42
	return 0
}

func (b *box) readPlain() { b.out = plain }

func (b *box) readPlainControl() { b.out = plain + 41 }

// owned and shared are one counter; an init function changes it through
// shared, and the scenario reads owned.
var owned, shared = twin()

func twin() (*counter, *counter) {
	c := newCounter(40)
	return c, c
}

func init() { shared.add(2) }

func (b *box) readOwned() { b.out = owned.n }

func (b *box) readOwnedControl() { b.out = owned.n + 2 }

// tally is changed by a function an initializer of _ hands to a call.
var tally = newCounter(0)

var _ = apply(bumpTally)

func apply(f func()) int {
	f()
	return 0
}

func bumpTally() { tally.add(42) }

func (b *box) readTally() { b.out = tally.n }

func (b *box) readTallyControl() { b.out = tally.n + 1 }

// digits is changed by an init function through a slice of it.
var digits = [2]int{40, 0}

func init() { fill(digits[:]) }

func fill(s []int) { s[1] = 2 }

func (b *box) readDigits() { b.out = digits[0] + digits[1] }

// spare is an array an init function only reads.
var spare = [2]int{40, 2}

func init() {
	if spare[0] < 0 {
		unreadableInit()
	}
}

func (b *box) readSpare() { b.out = spare[0] + spare[1] }

// meter is raised by an init function through a method with a pointer
// receiver.
type gauge struct{ n int }

func (g *gauge) raise() { g.n += 2 }

var meter = gauge{n: 40}

func init() { meter.raise() }

func (b *box) readMeter() { b.out = meter.n }

// left and right are one counter; an initializer of _ changes it through
// right, and the scenario reads left.
var left, right = twin()

var _ = bumpRight()

func bumpRight() int {
	right.add(2)
	return 0
}

func (b *box) readLeft() { b.out = left.n }

func (b *box) readLeftControl() { b.out = left.n + 2 }

// started is an atomic an init function sets.
var started atomic.Int64

func init() { started.Store(42) }

func (b *box) readStarted() { b.out = int(started.Load()) }

func (b *box) readStartedControl() { b.out = int(started.Load()) + 1 }

// origin and copied are one counter, the second declared as the first; an
// init function changes it through copied, and the scenario reads origin.
var origin = newCounter(40)

var copied = origin

func init() { copied.add(2) }

func (b *box) readOrigin() { b.out = origin.n }

func (b *box) readOriginControl() { b.out = origin.n - 2 }

// state comes with a function the scenario never reads.
var state, cleanup = makeState()

func makeState() (*counter, func()) {
	c := newCounter(42)
	return c, func() { c.add(-42) }
}

func (b *box) readState() { b.out = state.n }

func (b *box) readStateControl() { b.out = state.n + 1 }

// gaugeRef names *gauge, so lift has a pointer receiver.
type gaugeRef = *gauge

func (g gaugeRef) lift() { g.n += 2 }

// dial is raised by an init function through lift.
var dial = gauge{n: 40}

func init() { dial.lift() }

func (b *box) readDial() { b.out = dial.n }

// wait is a time.Duration an init function sets.
var wait = time.Second

func init() { wait = 42 * time.Second }

func (b *box) readWait() { b.out = int(wait / time.Second) }

func (b *box) readWaitControl() { b.out = int(wait/time.Second) + 1 }

// held comes with a closure over it that an init function calls.
var held, drop = makeState()

func init() { drop() }

func (b *box) readHeld() { b.out = held.n }

// headers is a map of another package's type that an init function fills
// through defaults, which is declared as headers.
var headers = http.Header{}

var defaults = headers

func init() { defaults["X"] = []string{"42"} }

func (b *box) readHeaders() { b.out = 41 + len(headers) }

// identity gives what it is given.
func identity[T any](v T) T { return v }

// generic is made by an explicit instance of a generic function of the
// package.
var generic = identity[int](42)

func (b *box) readGeneric() { b.out = generic }

func (b *box) readGenericControl() { b.out = generic + 1 }

// speaker is implemented by loud alone. quiet has a method of the same name
// with another signature, which reads weird, whose initializer the check
// cannot read.
type speaker interface{ speak() int }

type loud struct{}

func (loud) speak() int { return 42 }

type quiet struct{}

func (quiet) speak(n int) int { return weird + n }

func (b *box) readSpeaker() {
	var s speaker = loud{}
	b.out = s.speak()
}

func (b *box) readSpeakerControl() {
	var s speaker = loud{}
	b.out = s.speak() + 1
}

// bag holds a slice that view, of another package's type, shares, and an
// init function writes through view.
type bag struct{ items []int }

var stock = &bag{items: []int{1}}

var view sort.IntSlice = stock.items

func init() { view[0] = 42 }

func (b *box) readStock() { b.out = stock.items[0] }

// testLevel is set by an initializer of a test file, which the check does
// not read: the scenario reads the package's code.
var testLevel = 42

func (b *box) readTestLevel() { b.out = testLevel }

// orderRead and orderReadControl read order, which init functions of two
// files set, from a scenario named by the later file.
func orderRead(b *box) { b.out = order + 30 }

func orderReadControl(b *box) { b.out = order }

// waiter is implemented by clockWait, which reads wait. A stub for
// clockWait.seconds does not run on a call through the interface, which
// runs the method itself.
type waiter interface{ seconds() int }

type clockWait struct{}

func (clockWait) seconds() int { return int(wait / time.Second) }

func (b *box) readWaiter() {
	var w waiter = clockWait{}
	b.out = w.seconds()
}

func (b *box) readWaiterControl() {
	var w waiter = clockWait{}
	b.out = w.seconds() + 1
}

// waitSeconds is a package variable that holds a function, which reads
// wait.
var waitSeconds = secondsOfWait

func secondsOfWait() int { return int(wait / time.Second) }

func (b *box) readWaitSeconds() { b.out = waitSeconds() }

func (b *box) readWaitSecondsControl() { b.out = waitSeconds() - 1 }

// knobbed is set by an init function through a call on an interface.
var knobbed = 1

type bumper interface{ bump() }

type knob struct{}

func (knob) bump() { knobbed = 42 }

func init() {
	var k bumper = knob{}
	k.bump()
}

func (b *box) readKnobbed() { b.out = knobbed }

func (b *box) readKnobbedControl() { b.out = knobbed + 1 }

// viaHook calls a function variable of another package, which a scenario
// stubs.
func (b *box) viaHook() { b.out = hooklib.Hook() }

// Both init and the caller advance the same counter through a function
// variable. The caller reaches advance before it reads sequence.
var sequence = newCounter(38)

var advance = func() { sequence.add(2) }

func init() { advance() }

func (b *box) advanceAgain() {
	advance()
	b.out = sequence.n
}

// A package error can hold a pointer that init changes in place.
type problem struct{ code int }

func (*problem) Error() string { return "problem" }

func newProblem() error { return &problem{code: 40} }

var saved = newProblem()

func init() {
	if p, ok := saved.(*problem); ok {
		p.code += 2
	}
}

func (b *box) readProblem() {
	if p, ok := saved.(*problem); ok {
		b.out = p.code
	}
}
