package anyheld

import (
	"fmt"

	"go.kenn.io/go2tla/internal/scenarios/anyheld/far"
)

// The calls below print what a function of another package of the module
// gives back, which keeps a pointer to the state's count.

func (s *state) keepResult() {
	_ = fmt.Sprint(far.Wrap(&s.n))
	s.done = true
}

func (s *state) keepVariable() {
	v := far.Wrap(&s.n)
	_ = fmt.Sprint(v)
	s.done = true
}

func (s *state) keepLiteral() {
	_ = fmt.Sprint([]any{"key", far.Wrap(&s.n)}...)
	s.done = true
}

func (s *state) keepSpread() {
	_ = fmt.Sprint(far.WrapAll(&s.n)...)
	s.done = true
}

func (s *state) keepSpreadVariable() {
	values := far.WrapAll(&s.n)
	_ = fmt.Sprint(values...)
	s.done = true
}

func (s *state) keepDeferred() {
	defer fmt.Sprint(far.Wrap(&s.n))
	s.done = true
}

func (s *state) keepBuilt() {
	_ = fmt.Sprint(far.WrapBuilt(&s.n))
	s.done = true
}

func (s *state) keepNamed() {
	_ = fmt.Sprint(far.WrapNamed(&s.n))
	s.done = true
}

func (s *state) keepError() {
	_ = fmt.Sprint(far.Fail(&s.n))
	s.done = true
}

// keepPicked prints a value that went through a function of the other
// package.
func (s *state) keepPicked() {
	_ = fmt.Sprint(far.Pick(s.v, nil))
	s.done = true
}

// keepPickedTwice gives one function of the other package what another
// gave.
func (s *state) keepPickedTwice() {
	_ = fmt.Sprint(far.Pick(far.Wrap(&s.n), nil))
	s.done = true
}

// keepHeld prints what a method of the other package gives back, which
// keeps what its receiver does.
func (s *state) keepHeld() {
	h := far.Hold(&s.n)
	_ = fmt.Sprint(h.Held())
	s.done = true
}

type holder interface{ Held() any }

// keepHeldBehind calls the same method through an interface.
func (s *state) keepHeldBehind() {
	var h holder = far.Hold(&s.n)
	_ = fmt.Sprint(h.Held())
	s.done = true
}

func (s *state) keepField() {
	_ = fmt.Sprint(far.Box(&s.n).V)
	s.done = true
}

func (s *state) keepFuncValue() {
	wrap := far.Wrap
	_ = fmt.Sprint(wrap(&s.n))
	s.done = true
}

// keepSelf prints what a method gives back of what it is called on.
func (s *state) keepSelf() {
	c := &far.Cell{}
	_ = fmt.Sprint(c.Self())
	s.n = c.N
	s.done = true
}

// The calls below print a value the check does not make up: it is in an
// entry of a map, or behind an element or a field.

func (s *state) keepEntry() {
	_ = fmt.Sprint(far.Table(&s.n)["v"])
	s.done = true
}

func (s *state) keepEntryVariable() {
	table := far.Table(&s.n)
	if v, ok := table["v"]; ok {
		_ = fmt.Sprint(v)
	}
	s.done = true
}

func (s *state) keepRange() {
	for _, v := range far.Table(&s.n) {
		_ = fmt.Sprint(v)
	}
	s.done = true
}

func (s *state) keepLists() {
	_ = fmt.Sprint(far.Lists(&s.n)["v"]...)
	s.done = true
}

func (s *state) keepRows() {
	for _, row := range far.Rows(&s.n) {
		_ = fmt.Sprint(row...)
	}
	s.done = true
}

func (s *state) keepBoxes() {
	for _, box := range far.Boxes(&s.n) {
		_ = fmt.Sprint(box.V)
	}
	s.done = true
}

func (s *state) keepPage() {
	_ = fmt.Sprint(far.Fill(&s.n).Values...)
	s.done = true
}

// keepUngiven makes the map and gives a library nothing.
func (s *state) keepUngiven() {
	if far.Table(&s.n)["v"] == nil {
		return
	}
	s.done = true
}

// The calls below print what keeps nothing of what it was made from.

func (s *state) keepNothing() {
	_ = fmt.Sprint(far.Describe(&s.n), far.Check(&s.n), far.Pick(7, "other"))
	s.done = true
}

func (s *state) keepNothingPicked() {
	_ = fmt.Sprint(far.Pick(s.v, "other"))
	s.done = true
}

func (s *state) keepNothingHeld() {
	h := far.Hold(&s.n)
	_ = fmt.Sprint(h.Count())
	s.done = true
}

func (s *state) keepNothingEntry() {
	_ = fmt.Sprint(far.Facts(&s.n)["v"])
	s.done = true
}
