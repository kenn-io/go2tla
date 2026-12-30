// Package ifaceasserts holds the fixtures for a type assertion to an
// interface type, v, ok := x.(I), and a type switch case of one.
package ifaceasserts

import (
	"context"
	"errors"
	"fmt"
	"strconv"
)

type closer interface{ close() }

// shutter implements closer through its pointer.
type shutter struct{ n int }

func (s *shutter) close() { s.n++ }

// plain implements nothing.
type plain struct{ n int }

// fault is an error of the package.
type fault struct{ code int }

func (f *fault) Error() string { return "fault " + strconv.Itoa(f.code) }

type box struct {
	v   any
	err error
	// What the rules read.
	out int
}

func fresh() *box { return &box{} }

// closes closes what the box holds where it is a closer.
func (b *box) closes(v any) {
	if c, ok := v.(closer); ok {
		c.close()
		b.out = 1
		return
	}
	b.out = 2
}

func (b *box) pointer()        { b.closes(&shutter{}) }
func (b *box) pointerControl() { b.closes(&plain{}) }

// byValue holds a shutter by value, whose method set has no close.
func (b *box) byValue()        { b.closes(shutter{}) }
func (b *box) byValueControl() { b.closes(&shutter{}) }

// none asserts on a nil interface.
func (b *box) none()        { b.closes(nil) }
func (b *box) noneControl() { b.closes(&shutter{}) }

// closed reads the closer the assertion gives: it is the same pointer.
func (b *box) closed() {
	s := &shutter{}
	var v any = s
	c, ok := v.(closer)
	if ok {
		c.close()
		c.close()
	}
	b.out = s.n
}

// closedOnce closes once.
func (b *box) closedOnce() {
	s := &shutter{}
	var v any = s
	if c, ok := v.(closer); ok {
		c.close()
	}
	b.out = s.n
}

// joined tells errors.Join's error from a wrapped one by the Unwrap
// method each has.
func (b *box) joined(err error) {
	if _, ok := err.(interface{ Unwrap() []error }); ok {
		b.out = 3
		return
	}
	if _, ok := err.(interface{ Unwrap() error }); ok {
		b.out = 4
		return
	}
	b.out = 5
}

func (b *box) join() { b.joined(errors.Join(errors.New("a"), errors.New("b"))) }
func (b *box) wrap() { b.joined(fmt.Errorf("x: %w", errors.New("a"))) }
func (b *box) bare() { b.joined(errors.New("a")) }
func (b *box) own()  { b.joined(&fault{1}) }

// switched takes the first case whose type v holds, an interface type or
// another.
func (b *box) switched(v any) {
	switch x := v.(type) {
	case nil:
		b.out = 6
	case error:
		b.out = 7
		b.err = x
	case closer:
		x.close()
		b.out = 8
	case fmt.Stringer, *plain:
		b.out = 9
	default:
		b.out = 10
	}
}

func (b *box) switchError()   { b.switched(&fault{2}) }
func (b *box) switchCloser()  { b.switched(&shutter{}) }
func (b *box) switchPlain()   { b.switched(&plain{}) }
func (b *box) switchNil()     { b.switched(nil) }
func (b *box) switchDefault() { b.switched(3) }

// switchKeeps keeps the value the error case gives, and compares it with
// the error it came from.
func (b *box) switchKeeps() {
	f := &fault{4}
	b.switched(f)
	if b.err == error(f) {
		b.out = 11
	}
}

// outside asks what a call outside the package returned.
func (b *box) outside() {
	_, err := strconv.Atoi("x")
	if _, ok := err.(interface{ Unwrap() error }); ok {
		b.out = 12
	}
}

// outsideError asks whether it is an error and an any, which every error
// is.
func (b *box) outsideError() {
	_, err := strconv.Atoi("x")
	_, isError := err.(error)
	_, isAny := err.(any)
	if isError && isAny || err == nil {
		b.out = 13
	}
}

// printed asks for Unwrap on fmt.Errorf's error with an error printed and
// none wrapped, which Go makes with no Unwrap method.
func (b *box) printed() { b.joined(fmt.Errorf("x: %v", errors.New("a"))) }

// unwrapJoined counts what errors.Join's error gives back.
func (b *box) unwrapJoined() {
	var err error = errors.Join(errors.New("a"), errors.New("b"))
	if j, ok := err.(interface{ Unwrap() []error }); ok {
		b.out = len(j.Unwrap())
	}
}

// unwrapWrapped finds the error a wrap holds through Unwrap.
func (b *box) unwrapWrapped() {
	inner := errors.New("a")
	var err error = fmt.Errorf("x: %w", inner)
	if u, ok := err.(interface{ Unwrap() error }); ok && u.Unwrap() == inner {
		b.out = 14
	}
}

// unwrapOther compares it with another error.
func (b *box) unwrapOther() {
	inner := errors.New("a")
	var err error = fmt.Errorf("x: %w", errors.New("a"))
	if u, ok := err.(interface{ Unwrap() error }); ok && u.Unwrap() == inner {
		b.out = 14
	}
}

// failed keeps what an assertion that fails gives: nil.
func (b *box) failed() { b.keepFailed(&plain{}) }

func (b *box) failedControl() { b.keepFailed(&shutter{}) }

func (b *box) keepFailed(v any) {
	c, ok := v.(closer)
	if c == nil && !ok {
		b.out = 15
	}
}

// anyContext asks whether a context the library made is an any.
func (b *box) anyContext() { b.isAny(context.Background()) }

func (b *box) anyNil() { b.isAny(nil) }

func (b *box) isAny(v any) {
	if _, ok := v.(any); ok {
		b.out = 16
	}
}

// wrapper is an error that says what it wraps.
type wrapper interface {
	Error() string
	Unwrap() error
}

// texted reads Error through an interface the package declares.
func (b *box) texted() { b.readText(fmt.Errorf("x: %w", errors.New("a"))) }

func (b *box) textedControl() { b.readText(fmt.Errorf("y: %w", errors.New("a"))) }

func (b *box) readText(err error) {
	if w, ok := err.(wrapper); ok && w.Error() == "x: a" {
		b.out = 17
	}
}

// causes is errors.Join's error as the package names it.
type causes interface{ Unwrap() []error }

// stubbedJoin counts what Unwrap gives, which a stub stands in for.
func (b *box) stubbedJoin() {
	var err error = errors.Join(errors.New("a"), errors.New("b"))
	if c, ok := err.(causes); ok {
		b.out = len(c.Unwrap())
	}
}
