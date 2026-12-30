// Package stores gives each operation a distinct interface. The model
// must find exactly the implementation whose callback the test exercises.
package stores

import (
	"reflect"
	"sync/atomic"
)

type Counter struct{ N int }

type Tally interface{ SaveTally(ref string) error }

func SaveTally(st Tally) error { return st.SaveTally("1") }

type tally struct {
	c    *Counter
	bump func()
}

func NewTally() Tally {
	c := &Counter{}
	return &tally{c: c, bump: func() { c.N++ }}
}

func TallyCount(st Tally) int { return st.(*tally).c.N }

func (s *tally) SaveTally(string) error { s.bump(); return nil }

type Captured interface{ SaveCaptured(ref string) error }

func SaveCaptured(st Captured) error { return st.SaveCaptured("1") }

type captured struct {
	n    *int
	bump func()
}

func NewCaptured() Captured {
	n := 0
	return &captured{n: &n, bump: func() { n++ }}
}

func CapturedCount(st Captured) int { return *st.(*captured).n }

func (s *captured) SaveCaptured(string) error { s.bump(); return nil }

type CapturedValue interface{ SaveCapturedValue(ref string) error }

func SaveCapturedValue(st CapturedValue) error { return st.SaveCapturedValue("1") }

type capturedValue struct {
	c    *Counter
	bump func()
}

func NewCapturedValue() CapturedValue {
	var c Counter
	return &capturedValue{c: &c, bump: func() { c.N++ }}
}

func CapturedValueCount(st CapturedValue) int { return st.(*capturedValue).c.N }

func (s *capturedValue) SaveCapturedValue(string) error { s.bump(); return nil }

type Atomics interface{ SaveAtomics(ref string) error }

func SaveAtomics(st Atomics) error { return st.SaveAtomics("1") }

type AtomicCounter struct{ N atomic.Int64 }

type atomics struct {
	c    *AtomicCounter
	bump func()
}

func NewAtomics() Atomics {
	c := &AtomicCounter{}
	return &atomics{c: c, bump: func() { c.N.Add(1) }}
}

func AtomicsCount(st Atomics) int64 { return st.(*atomics).c.N.Load() }

func (s *atomics) SaveAtomics(string) error { s.bump(); return nil }

type Reflected interface{ SaveReflected(ref string) error }

func SaveReflected(st Reflected) error { return st.SaveReflected("1") }

type reflected struct {
	n    *int64
	bump func()
}

func NewReflected() Reflected {
	var n int64
	v := reflect.ValueOf(&n).Elem()
	return &reflected{n: &n, bump: func() { v.SetInt(v.Int() + 1) }}
}

func ReflectedCount(st Reflected) int64 { return *st.(*reflected).n }

func (s *reflected) SaveReflected(string) error { s.bump(); return nil }
