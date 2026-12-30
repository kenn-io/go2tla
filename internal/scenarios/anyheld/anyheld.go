// Package anyheld holds the fixtures for a value a library is given in an
// interface, in each form a call can be written with. What the value is, a
// type of this package, a type of another package of the module, or one
// whose methods only read, is the scenario's Setup to say.
package anyheld

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"time"

	"go.kenn.io/go2tla/internal/scenarios/anyheld/far"
)

// tally counts, in the int it points at, each time a library prints it.
type tally struct{ at *int }

func (t tally) String() string {
	*t.at++
	return "tally"
}

type state struct {
	// n counts the times a library ran a method that writes.
	n      int
	v      any
	values []any
	done   bool
	turned bool
}

func near() *state {
	s := &state{}
	s.v = tally{at: &s.n}
	s.values = []any{"key", s.v}
	return s
}

func another() *state {
	s := &state{}
	s.v = far.Counting{At: &s.n}
	s.values = []any{"key", s.v}
	return s
}

func reading() *state {
	s := &state{v: far.Label{Name: "label"}}
	s.values = []any{"key", s.v}
	return s
}

func (s *state) held() any  { return s.v }
func (s *state) all() []any { return s.values }

func (s *state) printVariable() {
	v := s.v
	_ = fmt.Sprint(v)
	s.done = true
}

func (s *state) printResult() {
	_ = fmt.Sprint(s.held())
	s.done = true
}

func (s *state) printIndex() {
	_ = fmt.Sprint(s.values[1])
	s.done = true
}

func (s *state) printConversion() {
	_ = fmt.Sprint(any(s.v))
	s.done = true
}

func (s *state) printSpread() {
	args := s.values
	_ = fmt.Sprint(args...)
	s.done = true
}

func (s *state) printSpreadResult() {
	_ = fmt.Sprint(s.all()...)
	s.done = true
}

func (s *state) printSpreadLiteral() {
	_ = fmt.Sprint([]any{"key", s.v}...)
	s.done = true
}

func (s *state) printSpreadAppend() {
	_ = fmt.Sprint(append([]any{"key"}, s.v)...)
	s.done = true
}

func (s *state) printSpreadSlicing() {
	_ = fmt.Sprint(s.values[1:]...)
	s.done = true
}

// printLocal prints a value of a type the function declares, which gets
// its String from the type of the other package it embeds.
func (s *state) printLocal() {
	type here struct{ far.Counting }
	var v any = here{far.Counting{At: &s.n}}
	_ = fmt.Sprint(v)
	s.done = true
}

// printNested prints a slice, whose elements fmt prints in turn.
func (s *state) printNested() {
	var v any = []far.Counting{{At: &s.n}}
	_ = fmt.Sprint(v)
	s.done = true
}

// deferThenClear gives a deferred call the value held at the defer
// statement, and then holds another.
func (s *state) deferThenClear() {
	defer fmt.Sprint(s.held())
	s.v = 7
	s.done = true
}

// deferThenHold gives a deferred call a number, and then holds the value
// that writes.
func (s *state) deferThenHold() {
	v := s.v
	s.v = 7
	defer fmt.Sprint(s.held())
	s.v = v
	s.done = true
}

func (s *state) deferSpreadResult() {
	defer fmt.Sprint(s.all()...)
	s.done = true
}

func (s *state) deferSpreadLiteral() {
	defer fmt.Sprint([]any{"key", s.v}...)
	s.done = true
}

// wrapping passes each request on to the handler it holds.
type wrapping struct{ inner http.Handler }

func (w wrapping) ServeHTTP(rw http.ResponseWriter, r *http.Request) { w.inner.ServeHTTP(rw, r) }

// serveKept gives http.TimeoutHandler a handler that passes the call on to
// one of another package of the module.
func (s *state) serveKept() {
	h := http.TimeoutHandler(wrapping{inner: far.Serving{At: &s.n}}, time.Minute, "")
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	s.done = true
}
