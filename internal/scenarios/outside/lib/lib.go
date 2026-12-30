// Package lib is another package the outside fixtures call.
package lib

import (
	"context"
	"io"
	"maps"
	"sort"
	"time"

	"go.kenn.io/go2tla/internal/scenarios/outside/libname"
)

// Info is a struct with exported fields.
type Info struct {
	Name string
	N    int
}

// Find gives the info of a name, or nil where there is none.
func Find(name string) *Info {
	if name == "" {
		return nil
	}
	return &Info{Name: name, N: 1}
}

// Pair gives two infos.
func Pair() (*Info, *Info) { return &Info{}, &Info{} }

// When gives a time, or nil.
func When() *time.Time { return nil }

// Record has a slice, which the check cannot make up, beside a name.
type Record struct {
	Name    string
	Tags    []string
	Owners  map[string]bool
	Version *string
	Parent  *Info
}

// Load gives a record.
func Load() Record { return Record{Name: "a", Tags: []string{"x"}} }

// Error is an error of another package, with a slice the check cannot make
// up beside its code.
type Error struct {
	Code string
	Path []string
}

func (e *Error) Error() string { return e.Code }

// Fail gives an *Error.
func Fail() error { return &Error{Code: "x"} }

// Problems is an error that is a slice, which the check cannot make up.
type Problems []string

func (p Problems) Error() string { return "problems" }

// Message reads the error's code.
func (e *Error) Message() string { return "code " + e.Code }

// Touch writes the error's code.
func (e *Error) Touch() { e.Code = "touched" }

// Count reads a slice.
func Count(xs []string) int { return len(xs) }

// Fill writes into a slice's first element.
func Fill(xs []string) { xs[0] = "x" }

// Add appends to a slice, which writes into its array where it has room.
func Add(xs []string) []string { return append(xs, "y") }

// SortAll sorts a slice in place.
func SortAll(xs []string) { sort.Strings(xs) }

// Clear empties a record.
func (r *Record) Clear() { r.Name = "" }

// Reset clears a record through a method with a pointer receiver.
func Reset(r *Record) { r.Clear() }

// Source fills what it is given.
type Source struct{ n int }

func (s *Source) Read(p []byte) (int, error) {
	p[0] = byte(s.n)
	return 1, nil
}

// ClearAll empties a map.
func ClearAll(m map[string]bool) { clear(m) }

// Alias writes through a second name for the slice.
func Alias(xs []string) {
	ys := xs
	ys[0] = "x"
}

// SortTail sorts a part of the slice.
func SortTail(xs []string) { sort.Strings(xs[1:]) }

// ReadInto reads into the bytes it is given.
func ReadInto(r io.Reader, p []byte) { _, _ = r.Read(p) }

// Holder holds a record.
type Holder struct{ Rec *Record }

// ClearHeld clears the record a holder holds.
func ClearHeld(h *Holder) { h.Rec.Clear() }

// Wrap passes the slice on to Fill.
func Wrap(xs []string) { Fill(xs) }

// Drain receives from a channel.
func Drain(ch chan int) { <-ch }

// Run runs what it is given.
func Run(f func()) { f() }

var kept func()

// Keep keeps f, to run later.
func Keep(f func()) { kept = f }

// CopyFrom copies a map into one of its own, and reads the source only.
func CopyFrom(src map[string]bool) int {
	local := map[string]bool{}
	maps.Copy(local, src)
	return len(local)
}

// Describe passes a record it holds by value on to Describe2: a copy.
func Describe(r Record) string { return describe2(r) }

func describe2(r Record) string { return r.Name }

// Peek reads what a pointer points to.
func Peek(n *int) int { return *n }

// ForwardRenamed passes the slice on to a package of the module whose
// name is not the end of its path.
func ForwardRenamed(xs []string) { renamed.Fill(xs) }

// LookupStore writes through a record it found with a comma-ok lookup.
func LookupStore(m map[string]*Record) {
	r, ok := m["x"]
	if ok {
		r.Name = "y"
	}
}

// FillPrivately passes the slice on to a function the package keeps to
// itself, which writes it. Neither is inlined, as a larger function would
// not be, so the type checker's view of the package has no fillFirst.
//
//go:noinline
func FillPrivately(xs []string) { fillFirst(xs) }

//go:noinline
func fillFirst(xs []string) { xs[0] = "x" }

// CountPrivately passes only the length on.
func CountPrivately(xs []string) int { return double(len(xs)) }

func double(n int) int { return n * 2 }

// Acquire takes something and gives back its release.
func Acquire() (func(), error) { return func() {}, nil }

// AcquireWith gives back a release that takes what to release.
func AcquireWith() (func([]string), error) { return func([]string) {}, nil }

// Failure is an error declared by its method.
type Failure interface{ Error() string }

// Fail2 gives a Failure.
func Fail2() Failure { return &Error{Code: "f"} }

// Sources gives readers.
func Sources() []*Source { return []*Source{{}} }

// Thing returns a value in an interface that is not an error.
func Thing() any { return &Info{Name: "t"} }

// Hook is a variable that holds a function, as a seam tests replace.
var Hook = func(n int) (func(), bool) { return func() {}, n > 0 }

// Lookup gives the info of a name and whether there is one, as a lookup
// does: nil with false, and an info with true.
func Lookup(name string) (*Info, bool) {
	if name == "" {
		return nil, false
	}
	return &Info{Name: name, N: 1}, true
}

// AsFailure gives the Failure an error is, and whether it is one.
func AsFailure(err error) (Failure, bool) {
	f, ok := err.(Failure)
	return f, ok && f != nil
}

// ContextOf gives the context saved under a name, and whether there is one.
func ContextOf(name string) (context.Context, bool) {
	return nil, false
}

// NameOf gives the name saved under a key, and whether there is one; a
// saved name may be empty.
func NameOf(key string) (string, bool) {
	return "", key != ""
}

// ReadOne reads one byte from the reader it is given.
func ReadOne(r io.Reader) {
	buf := make([]byte, 1)
	_, _ = io.ReadFull(r, buf)
}

// Stream is a generic stream whose fields no other package can name.
type Stream[T any] struct {
	next T
	err  error
}

// Subscribe opens a stream.
func Subscribe[T any]() (*Stream[T], error) { return &Stream[T]{}, nil }

// Recv gives the next value.
func (s *Stream[T]) Recv() (T, error) { return s.next, s.err }

// Close closes the stream.
func (s *Stream[T]) Close() error { return nil }

// Pool is an object whose fields no other package can name, as a
// *pgxpool.Pool is.
type Pool struct{ name string }

// NewPool makes a new pool on each call.
func NewPool(name string) (*Pool, error) { return &Pool{name: name}, nil }

// Default gives the one pool the package keeps.
func Default() *Pool { return defaultPool }

var defaultPool = &Pool{name: "default"}

// Self gives back the pool it is called on, as a getter may.
func (p *Pool) Self() *Pool { return p }

// Current gives the pool the package keeps, as a cached getter does.
func Current() *Pool { return defaultPool }

// Settings is a struct another package's code may read through Configured.
type Settings struct{ Enabled bool }

// Configured is declared as &Settings{}, but the package sets a field of it
// while it initializes, so it does not hold the zero value.
var Configured = &Settings{}

func init() { Configured.Enabled = true }
