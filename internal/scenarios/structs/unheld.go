package structs

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync/atomic"
)

// trace holds a field the model does not hold, an array of uintptr, beside
// ones it does, as a record of where a connection was taken.
type trace struct {
	held   int
	caller [2]uintptr
	name   string
}

type tracer struct {
	last  trace
	count int
	ok    bool
	done  bool
}

func newTracer() *tracer { return &tracer{} }

func record(n int) trace { return trace{held: n, name: "pool"} }

// keep copies such a struct, by assignment and by a result, and reads its
// other fields.
func (t *tracer) keep() {
	t.last = record(3)
	copied := t.last
	copied.held++
	t.count = t.last.held*10 + copied.held
	t.ok = copied.name == "pool"
	t.done = true
}

// callers reads the field the model does not hold.
func (t *tracer) callers() {
	t.count = int(t.last.caller[0])
	t.done = true
}

// compared compares two such structs, which needs every field.
func (t *tracer) compared() {
	t.ok = record(1) == record(1)
	t.done = true
}

// traceBumped changes its copy of the trace and gives it back.
func traceBumped(c trace) trace {
	c.held += 2
	return c
}

// boxedCompared compares two such structs in interfaces, which needs the
// field the model does not hold.
func (t *tracer) boxedCompared() {
	var a, b any = record(1), record(1)
	t.ok = a == b
	t.done = true
}

// cached holds an atomic.Value, which the model does not hold, beside a
// count.
type cached struct {
	value atomic.Value
	n     int
}

// copiedAtomic copies a struct with an atomic.Value in it.
func (t *tracer) copiedAtomic() {
	var c cached
	d := c
	t.count = d.n
	t.done = true
}

// loose holds a field the model does not hold, an error, and a slice, so
// Go cannot compare it.
type loose struct {
	z   complex128
	err error
	xs  []int
}

// boxedUncomparable compares two of it in interfaces, which stops the
// program at the type.
func (t *tracer) boxedUncomparable() {
	var a, b any = loose{}, loose{}
	t.ok = a == b
	t.done = true
}

// stackErr is an error held by value with a field the model does not hold,
// as an error that records where it was made.
type stackErr struct {
	code int
	pcs  [2]uintptr
}

func (e stackErr) Error() string { return "stack" }

// codeErr is the same error with every field held.
type codeErr struct{ code int }

func (e codeErr) Error() string { return "code" }

// isStack matches such an error with errors.Is, which compares it with ==.
func (t *tracer) isStack() {
	var err error = stackErr{code: 1}
	t.ok = errors.Is(err, stackErr{code: 1})
	t.done = true
}

// isCode matches the error whose fields are all held.
func (t *tracer) isCode() {
	var err error = fmt.Errorf("wrapped: %w", codeErr{code: 1})
	t.ok = errors.Is(err, codeErr{code: 1}) && !errors.Is(err, codeErr{code: 2})
	t.count = 34
	t.done = true
}

// stackKey keys a context with a field the model does not hold.
type stackKey struct {
	name string
	pcs  [2]uintptr
}

// heldKey is the same key with every field held.
type heldKey struct{ name string }

// keyedStack puts a value in a context under such a key.
func (t *tracer) keyedStack() {
	ctx := context.WithValue(context.Background(), stackKey{name: "a"}, 1)
	t.ok = ctx.Value(stackKey{name: "a"}) != nil
	t.done = true
}

// keyedHeld puts a value in a context under the key whose fields are held.
func (t *tracer) keyedHeld() {
	ctx := context.WithValue(context.Background(), heldKey{name: "a"}, 1)
	t.ok = ctx.Value(heldKey{name: "a"}) != nil && ctx.Value(heldKey{name: "b"}) == nil
	t.count = 34
	t.done = true
}

// bag holds an error and a slice: the model holds both, and Go cannot
// compare it.
type bag struct {
	err error
	xs  []int
}

// boxedBags compares two of it in interfaces, with an error a call outside
// the package gave, which stops the program at the type, as in Go.
func (t *tracer) boxedBags() {
	_, err := strconv.Atoi("x")
	var a, b any = bag{err: err}, bag{err: err}
	t.ok = a == b
	t.done = true
}

// listErr is an error held by value that Go cannot compare.
type listErr struct {
	msg string
	xs  []int
}

func (e listErr) Error() string { return e.msg }

// isList matches such an error with errors.Is, which skips == for a
// target Go cannot compare, so it does not match.
func (t *tracer) isList() {
	err := fmt.Errorf("wrapped: %w", listErr{msg: "a"})
	t.ok = !errors.Is(err, listErr{msg: "a"})
	t.count = 34
	t.done = true
}

// listKey keys a context with a type Go cannot compare.
type listKey struct{ xs []int }

// keyedList puts a value in a context under such a key, which Go refuses.
func (t *tracer) keyedList() {
	ctx := context.WithValue(context.Background(), listKey{}, 1)
	t.ok = ctx.Value(heldKey{name: "a"}) == nil
	t.done = true
}

// keyedListRecovered recovers from that panic and goes on.
func (t *tracer) keyedListRecovered() {
	defer func() {
		if recover() != nil {
			t.ok = true
			t.count = 34
			t.done = true
		}
	}()
	t.keyedList()
}
