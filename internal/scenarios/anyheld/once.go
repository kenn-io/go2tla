package anyheld

import (
	"fmt"

	"go.kenn.io/go2tla/internal/scenarios/anyheld/far"
)

// The check holds at most 16 objects one caller makes at one place. Each
// loop below makes nine at one place.

func (s *state) loopLiteral() {
	for range 9 {
		_ = fmt.Sprint([]any{1}...)
	}
	s.done = true
}

func (s *state) loopConversion() {
	for range 9 {
		_ = fmt.Sprint(any([]int{1}))
	}
	s.done = true
}

// loopTooOften makes one more object than a caller may make at one place.
func (s *state) loopTooOften() {
	for range 17 {
		_ = fmt.Sprint([]any{1}...)
	}
	s.done = true
}

// take gives the value the state holds, and leaves a number in its place: a
// second call gives the number.
func (s *state) take() any {
	v := s.v
	s.v = 7
	return v
}

func (s *state) takeAll() []any {
	values := s.values
	s.values = []any{7}
	return values
}

// turn gives 1 the first time, and 0 after.
func (s *state) turn() int {
	if s.turned {
		return 0
	}
	s.turned = true
	return 1
}

func (s *state) onceResult() {
	_ = fmt.Sprint(s.take())
	s.done = true
}

func (s *state) onceConversion() {
	_ = fmt.Sprint(any(s.take()))
	s.done = true
}

func (s *state) onceIndex() {
	_ = fmt.Sprint(s.values[s.turn()])
	s.done = true
}

func (s *state) onceLiteral() {
	_ = fmt.Sprint([]any{"key", s.take()}...)
	s.done = true
}

func (s *state) onceSpread() {
	_ = fmt.Sprint(s.takeAll()...)
	s.done = true
}

func (s *state) onceSlicing() {
	_ = fmt.Sprint(s.values[s.turn():]...)
	s.done = true
}

func (s *state) onceDeferred() {
	defer fmt.Sprint(s.take())
	s.done = true
}

func (s *state) onceDeferredLiteral() {
	defer fmt.Sprint([]any{"key", s.take()}...)
	s.done = true
}

// clear takes the values away, after Go read an operand before it or not.
func (s *state) clear() string {
	s.v = 7
	s.values[1] = 7
	return "cleared"
}

// put puts the value that writes where a number was.
func (s *state) put() string {
	s.v = far.Counting{At: &s.n}
	s.values[1] = s.v
	return "put"
}

func (s *state) besideField() {
	_ = fmt.Sprint(s.v, s.clear())
	s.done = true
}

func (s *state) besideIndex() {
	_ = fmt.Sprint(s.values[1], s.clear())
	s.done = true
}

func (s *state) besideConversion() {
	_ = fmt.Sprint(any(s.v), s.clear())
	s.done = true
}

func (s *state) besideLiteral() {
	_ = fmt.Sprint([]any{s.v, s.clear()}...)
	s.done = true
}

func (s *state) besideFieldPut() {
	_ = fmt.Sprint(s.v, s.put())
	s.done = true
}

func (s *state) besideDeferred() {
	defer fmt.Sprint(s.v, s.clear())
	s.done = true
}
