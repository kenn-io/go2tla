// Package bare gives a library a value in an interface, in a package that
// declares no type with a method that writes.
package bare

import (
	"fmt"

	"go.kenn.io/go2tla/internal/scenarios/anyheld/far"
)

type state struct {
	n int
	v any
}

func writing() *state {
	s := &state{}
	s.v = far.Counting{At: &s.n}
	return s
}

func reading() *state { return &state{v: far.Label{Name: "label"}} }

func (s *state) held() any  { return s.v }
func (s *state) all() []any { return []any{"key", s.v} }

func (s *state) printVariable() {
	v := s.v
	_ = fmt.Sprint(v)
}

func (s *state) printResult() { _ = fmt.Sprint(s.held()) }
func (s *state) printIndex()  { _ = fmt.Sprint(s.all()[1]) }

func (s *state) printSpread() {
	args := s.all()
	_ = fmt.Sprint(args...)
}

func (s *state) printSpreadResult()  { _ = fmt.Sprint(s.all()...) }
func (s *state) printSpreadLiteral() { _ = fmt.Sprint([]any{"key", s.v}...) }
