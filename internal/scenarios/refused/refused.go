// Package refused is a fixture for scenario checks: code a check cannot
// read. A check must refuse such code, because a model that left it out
// could pass where the program fails.
//
// A comment `// want "text"` marks each line that must be refused, with a
// part of the message. The test runs each function below as a scenario's one
// caller and compares what is refused with these comments, line by line.
package refused

import (
	"sync"
	"sync/atomic"
	"time"
)

type thing struct {
	mu     sync.Mutex
	rw     sync.RWMutex
	wg     sync.WaitGroup
	flag   atomic.Bool
	value  atomic.Value
	pm     *sync.Mutex
	pwg    *sync.WaitGroup
	pbox   *boxOf[int]
	n      int
	ratio  complex128
	byName map[string]int
	list   []int
	parts  []part
	ch     chan int
	hook   func()
	format func(int, bool) string
	clock  clock
	inner  part
	wrap   *wrapper
	next   *thing
}

type part struct{ n int }

type wrapper struct{ part }

type odd struct {
	n     int
	ratio complex128
}

type clock interface{ Now(*thing) time.Time }

type empty struct{}

type boxOf[T any] struct{ v T }

var shared int

func fresh() *thing { return &thing{} }

func double(n int) int { return n * 2 }

func pair() (int, int) { return 1, 2 }

func add(a, b int) int { return a + b }

func same[T any](v T) T {
	f := func() T { return v }
	return f()
}

func (p part) get() int { return p.n }

func (p *part) bump() { p.n++ }

func (p *part) self() *part { return p }

func outsideCall(t *thing) {
	env := time.After(0) // want "time.After is outside the package the check reads, and returns a <-chan time.Time, which the check cannot make up"
	_ = env
}

// The call is refused though no run of the scenario reaches it.
func outsideCallNeverReached(t *thing) {
	if t.n < 0 {
		env := time.After(0) // want "time.After is outside the package the check reads, and returns a <-chan time.Time, which the check cannot make up"
		_ = env
	}
}

func interfaceMethod(t *thing) {
	t.clock.Now(t) // want "t.clock.Now \(clock.Now\) is a method of an interface, and no type of the package implements it: it is given t, a \*thing, which reaches values the scenario shares"
}

// No code of the package sets format, so it is nil and the call stops the
// program, as in Go.
func fieldCall(t *thing) {
	_ = t.format(1, true)
}

func literalCalledInPlace(t *thing) {
	func() { t.n = 1 }() // want "does not read a function literal called in place yet"
}

func sliceParts(t *thing) {
	t.list = t.list[1:2:3] // want "does not read a slice with a capacity, as t.list\[1:2:3\], yet"
}

func builtins(t *thing) {
	t.n = cap(t.list) // want "does not read the built-in cap of a \\[\\]int yet"
	copy(t.list, t.list)
	type local struct{ n int }
	_ = new(local) // want "does not read the built-in new yet"
}

func channels(t *thing) {
	t.n = 1 + <-t.ch // want "reads a receive only as a statement of its own"
}

func selects(t *thing) {
	select {} // want "does not read select {}"
}

func goStatement(t *thing) {
	go t.hook() // want "starts a goroutine through a value that holds a function"
}

func deferred(t *thing) {
	for range 2 {
		defer t.mu.Unlock() // want "does not read defer inside a loop"
	}
}

func ranged(t *thing) {
	for range [2]int{} { // want "does not read a range over a \\[2\\]int yet"
		t.n++
	}
}

func jumps(t *thing) {
again:
	t.n++
	if t.n < 3 {
		goto again // want "does not read goto"
	}
}

func floatOperations(t *thing) {
	f := 1.5
	f = f * 2  // want "does arithmetic on integers only, and this is a float64"
	if f < 2 { // want "orders integers, strings and durations only, and f is a float64: the model holds a float only to tell it equal to another or not"
		t.n = int(f) // want "does not read the conversion int\\(f\\)"
	}
}

func floats(t *thing) {
	t.ratio = 1.5 // want "field ratio: a scenario check does not read values of type complex128"
}

// cellRow is a struct whose field's address is kept, in an element of a
// slice, which has no object to name the field's cell after.
type cellRow struct{ n int }

func addressOfAnElementsField(t *thing) {
	rows := []cellRow{{}}
	p := &rows[0].n // want "&rows.0..n takes the address of a field of an element of a slice"
	if p != nil {
		t.n = 1
	}
}

func addressOfAStruct(t *thing) {
	t.next = &*t // want "takes the address of a variable or a field"
}

func throughAStar(t *thing) {
	*t.next = thing{} // want "\*t.next copies a struct the check cannot copy as a whole"
	w := *t.wrap
	t.n = w.n
}

// A struct with a field the check does not hold is read field by field,
// and copied without that field. It is not compared as a whole.
func aStructItHoldsInPart(t *thing) {
	var a, b odd
	a.n = 1
	c := a
	if a == b { // want "this comparison is of a struct the check cannot compare as a whole: its field ratio"
		t.n = a.n + c.n
	}
}

// A method with a pointer receiver that an embedded struct brings along is
// called on the address of that struct.
func promotedPointerReceiver(t *thing) {
	var w wrapper
	w.bump() // want "w.bump calls a method with a pointer receiver that is promoted through a struct embedded by value"
	t.n = w.n
}

func packageVariable(t *thing) {
	shared = 1
	t.n = shared
}

func init() { shared = 2 }

func noSize(t *thing) {
	e := &empty{} // want "makes a value with no size, and Go does not say whether two pointers to such values are equal"
	if e != nil {
		t.n = 1
	}
}

func itself(t *thing) {
	if t.n < 3 {
		t.n++
		itself(t) // want "itself is already running"
	}
}

func generic(t *thing) {
	t.n = same(1)
}

// The several results of another call are read where a function of the
// package takes them, and refused where a func value or a goroutine does.
func severalResultsToAValue(t *thing) {
	f := add
	t.n = f(pair()) // want "does not read this call's arguments yet: it passes a variable number of them, or the results of another call"
}

func severalResultsToAGoroutine(t *thing) {
	go add(pair()) // want "does not read this go statement's arguments yet: it passes a variable number of them, or the results of another call"
}

// An interface is held, and what it holds is not read out of it yet.
func interfaces(t *thing) {
	var v any = t.n
	t.n = v.(int) // want "does not read v.\(int\) yet"
}

func stringOperations(t *thing) {
	s := "a"
	s = s + "b"
	if s < "b" {
		t.n = 1
	}
	r := 65
	s = string(rune(r))
	t.n = int(s[0])
}

func bits(t *thing) {
	var u uint64
	t.n = int(^u) // want "\^u is above 9223372036854775807, the largest integer the checker holds, for every uint64 the model holds"
}

func fractionalSeconds(t *thing) {
	d := 1500 * time.Millisecond
	if d.Seconds() > 1 { // want "orders integers, strings and durations only, and d.Seconds\(\) is a float64"
		t.n = 1
	}
}

func tooLarge(t *thing) {
	var u uint64 = 1 << 63 // want "is above the largest integer the checker holds"
	if u > 0 {
		t.n = 1
	}
}

func otherSyncTypes(t *thing) {
	_ = t.rw.RLocker()                 // want "does not read sync.RWMutex.RLocker: lock with Lock or RLock"
	waits := make(chan sync.WaitGroup) // want "does not read a channel of sync.WaitGroup"
	_ = waits
	t.value.Store(1) // want "t.value.Store \(atomic.Value.Store\) is a call a scenario check does not give a meaning yet"
	t.pm.Lock()      // want "field pm: a scenario check does not read a pointer to a sync.Mutex yet"
}

// Two functions can each declare a type of one name, and an object is
// named by its type.
func typeOfTheFunction(t *thing) {
	type local struct{ n int }
	p := &local{n: 1} // want "makes a value of a type declared inside a function"
	t.n = p.n
}

func controlCharacter(t *thing) {
	s := "a\uE000b" // want "holds U\+E000, which the model uses for NUL"
	if s != "" {
		t.n = 1
	}
}

// genericCaller has the form of a caller, and type parameters.
func genericCaller[T any](t *thing) { t.n = 1 }

// A method with a pointer receiver, called on a struct held by value, is
// called on the address of a field. One that returns that address needs a
// pointer to the field, which the check does not make.
func pointerMethodOnAValue(t *thing) {
	_ = t.inner.self() // want "t.inner.self calls a method with a pointer receiver on a value"
}

// A built-in the check does not read is refused by its name, once, and the
// call beside it is not refused for it.
func builtinBesideACall(t *thing) {
	t.n = cap(t.list) + double(1) // want "does not read the built-in cap of a \[\]int yet"
}

// An object made on the right of && is made only when the left side is
// true, which the check does not read yet.
func madePastAShortCircuit(t *thing) {
	ok := t.n > 0 && (&part{}).n == 0 // want "makes an object on the right of && or \\|\\|, which a scenario check does not read yet. This is a limit of the tool"
	if ok {
		t.n = 1
	}
}

// The same with a call in the statement, on the right of the && and before
// it: the refusal is one, however the statement is read.
func madePastAShortCircuitBesideACall(t *thing) {
	ok := t.n > 0 && (&part{}).n == double(0)         // want "&part{} makes an object on the right of && or \\|\\|, which a scenario check does not read yet"
	n, also := double(1), t.n > 0 && (&part{}).n == 0 // want "&part{} makes an object on the right of && or \\|\\|, which a scenario check does not read yet"
	if ok && also {
		t.n = n
	}
}

// A loop that gives its values to variables declared before it.
func rangeAssigns(t *thing) {
	var k string
	for k = range t.byName { // want "does not read a range that assigns to a variable declared before the loop yet. This is a limit of the tool, not something to change in the code"
		t.n++
	}
	if k == "" {
		t.n++
	}
}

type lookup struct{ by any }

// A map is read when its keys are values the checker can compare, and its
// values are values the check holds.
func mapsNotRead(t *thing) {
	byAny := map[any]int{} // want "reads a map whose keys are booleans, integers, strings, pointers, channels, values it holds whole"
	if byAny == nil {      // want "this comparison"
		t.n++
	}
	byStruct := map[lookup]int{} // want "reads a map whose keys are booleans, integers, strings, pointers, channels, values it holds whole"
	if byStruct == nil {         // want "this comparison"
		t.n++
	}
	ofLocks := map[string]chan sync.Mutex{} // want "does not read a channel of sync.Mutex"
	if ofLocks == nil {                     // want "this comparison"
		t.n++
	}
}

func nothing(t *thing) {}

func total(ns ...int) int { return len(ns) }

// A goroutine and a func value that pass a variable number of arguments
// are refused.
func variadicGo(t *thing) {
	go total(1, 2) // want "does not read this go statement's arguments yet: it passes a variable number of them"
}

func variadicValue(t *thing) {
	f := total
	t.n = f(1, 2) // want "does not read this call's arguments yet: it passes a variable number of them"
}
