// Package interfaces holds the fixtures for interface values, function
// values and nil in a scenario check. Each function stores 42 when Go runs
// it, and its control stores another number.
package interfaces

import (
	"runtime"
	"strconv"
)

type fault struct{ code int }

func (f *fault) Error() string { return "fault" }

type pair struct {
	n int
	v any
}

type box struct {
	out    int
	err    error
	kept   any
	hook   func()
	all    []any
	byID   map[string]any
	counts map[string]int
}

func (b *box) none() error { return nil }

func (b *box) failed() error { return &fault{code: 1} }

// An error result that is nil is equal to nil.
func (b *box) nilError() {
	if b.none() == nil {
		b.out = 42
	}
}

func (b *box) nilErrorControl() {
	if b.failed() == nil {
		b.out = 42
	}
}

// One pointer held by two interfaces is equal to itself. Another pointer
// is not.
func (b *box) samePointer() {
	f := &fault{code: 7}
	var e error = f
	b.err = f
	if e == b.err {
		b.out = 42
	}
}

func (b *box) samePointerControl() {
	f := &fault{code: 7}
	var e error = f
	b.err = &fault{code: 7}
	if e == b.err {
		b.out = 42
	}
}

// Two interfaces that hold values of different types are not equal, even
// where the values are the same number.
func (b *box) differentTypes() {
	var x any = 1
	var y any = int64(1)
	b.out = 1
	if x != y {
		b.out = 42
	}
}

func (b *box) differentTypesControl() {
	var x any = 1
	var y any = 1
	b.out = 1
	if x != y {
		b.out = 42
	}
}

// A nil pointer in an interface is not a nil interface.
func (b *box) nilPointerInside() {
	var p *fault
	var e error = p
	if e != nil {
		b.out = 42
	}
}

func (b *box) nilPointerInsideControl() {
	var e error
	if e != nil {
		b.out = 42
	}
}

func helper() {}

// A function field is nil until a function is stored in it.
func (b *box) functions() {
	if b.hook == nil {
		b.out = 40
	}
	b.hook = helper
	if b.hook != nil {
		b.out += 1
	}
	b.hook = func() {}
	if b.hook != nil {
		b.out += 1
	}
}

func (b *box) functionsControl() {
	b.hook = func() {}
	if b.hook == nil {
		b.out = 40
	}
	b.hook = nil
	if b.hook != nil {
		b.out += 1
	}
}

func keep(v any) any { return v }

// A value is put in an interface where it is passed, returned, kept in a
// struct, a slice or a map, and converted by name.
func (b *box) everywhere() {
	b.kept = keep(5)
	b.all = append(b.all, "a", nil)
	b.byID = map[string]any{"x": 5}
	p := pair{n: 1, v: 5}
	if b.kept == any(5) && b.all[0] == "a" && b.all[1] == nil && b.byID["x"] == p.v && b.byID["y"] == nil {
		b.out = 42
	}
}

func (b *box) everywhereControl() {
	b.kept = keep(5)
	b.all = append(b.all, "a", nil)
	b.byID = map[string]any{"x": 6}
	p := pair{n: 1, v: 5}
	if b.kept == any(5) && b.all[0] == "a" && b.all[1] == nil && b.byID["x"] == p.v && b.byID["y"] == nil {
		b.out = 42
	}
}

// Two interfaces that hold slices stop the program when compared.
func (b *box) slicesCompared() {
	var x, y any = []int{1}, []int{1}
	if x == y {
		b.out = 1
	}
}

// Two structs that hold an interface are refused when compared, and so is
// such a struct put in an interface. Its fields compared one by one are
// read.
func (b *box) structsCompared() {
	x, y := pair{n: 1, v: 1}, pair{n: 1, v: 1}
	if x == y {
		b.out = 42
	}
}

func (b *box) boxedStructsCompared() {
	var x, y any = pair{n: 1, v: 1}, pair{n: 1, v: 1}
	if x == y {
		b.out = 42
	}
}

// boxedSlicesCompared compares two structs in interfaces whose interface
// fields hold slices, which Go cannot compare.
func (b *box) boxedSlicesCompared() {
	var x, y any = pair{n: 1, v: []int{1}}, pair{n: 1, v: []int{1}}
	if x == y {
		b.out = 42
	}
}

// boxedFirstDiffers compares two such structs whose first fields differ:
// Go stops there, before it compares the slices.
func (b *box) boxedFirstDiffers() {
	var x, y any = pair{n: 1, v: []int{1}}, pair{n: 2, v: []int{1}}
	b.out = 7
	if x != y {
		b.out = 42
	}
}

// failure holds an error beside a count.
type failure struct {
	n   int
	err error
}

// boxedErrorsCompared compares two structs in interfaces whose error
// fields hold errors another package returned.
func (b *box) boxedErrorsCompared() {
	_, first := strconv.Atoi("x")
	_, second := strconv.Atoi("y")
	var x, y any = failure{n: 1, err: first}, failure{n: 1, err: second}
	if x == y {
		b.out = 42
	}
}

// boxedErrorsDiffer compares two such structs whose counts differ: Go
// stops at the counts, before it compares the errors.
func (b *box) boxedErrorsDiffer() {
	_, first := strconv.Atoi("x")
	_, second := strconv.Atoi("y")
	var x, y any = failure{n: 1, err: first}, failure{n: 2, err: second}
	if x != y {
		b.out = 42
	}
}

func (b *box) fieldsCompared() {
	x, y := pair{n: 1, v: 1}, pair{n: 1, v: 1}
	if x.n == y.n && x.v == y.v {
		b.out = 42
	}
}

type withSlice struct{ s []int }

// A struct with a slice in it is a type Go cannot compare.
func (b *box) uncomparableStruct() {
	var x, y any = withSlice{}, withSlice{}
	if x == y {
		b.out = 1
	}
}

type num = int

type ints = []int

// An alias is the type it names, so an interface that holds a num holds
// an int.
func (b *box) alias() {
	var x any = num(5)
	var y any = 5
	if x == y {
		b.out = 42
	}
}

func (b *box) aliasControl() {
	var x any = num(5)
	var y any = int64(5)
	if x == y {
		b.out = 42
	}
}

// So two slices, one through an alias, are of one type Go cannot compare.
func (b *box) aliasedSlicesCompared() {
	var x, y any = ints{1}, []int{1}
	if x == y {
		b.out = 1
	}
}

// A function value put in an interface is refused.
func (b *box) functionsCompared() {
	var x, y any = func(n int) {}, func(m int) {}
	if x == y {
		b.out = 1
	}
}

func (b *box) pair() (int, *fault) { return 1, &fault{} }

// Each result of a call, and each value of a map read, is put in the
// interface it is assigned to.
func (b *box) severalIntoInterfaces() {
	var x, y any
	x, y = b.pair()
	b.counts = map[string]int{"a": 0}
	var v, ok any
	v, ok = b.counts["a"]
	var w, found any
	w, found = b.counts["b"]
	if x == any(1) && y != nil && v == 0 && ok == true && w == 0 && found == false {
		b.out = 42
	}
}

func (b *box) severalIntoInterfacesControl() {
	var x, y any
	x, y = b.pair()
	b.counts = map[string]int{"a": 0}
	var v, ok any
	v, ok = b.counts["b"]
	var w, found any
	w, found = b.counts["b"]
	if x == any(1) && y != nil && v == 0 && ok == true && w == 0 && found == false {
		b.out = 42
	}
}

// A function of another package is kept as a value, and is not nil.
func (b *box) otherPackage() {
	b.hook = runtime.Gosched
	if b.hook != nil {
		b.out = 42
	}
}

func (b *box) otherPackageControl() {
	b.hook = runtime.Gosched
	b.hook = nil
	if b.hook != nil {
		b.out = 42
	}
}

// A switch on a number matches a case that is an interface holding it.
func (b *box) switchOnANumber() {
	switch 5 {
	case any(5):
		b.out = 42
	}
}

func (b *box) switchOnANumberControl() {
	switch 5 {
	case any(int64(5)):
		b.out = 42
	}
}

// Values whose types Go writes in more ways than a name.
func (b *box) keepMap()  { b.kept = map[string][]int{} }
func (b *box) keepByte() { b.kept = byte(1) }

// An array put in an interface is refused.
func (b *box) keepFields() { b.kept = [2]int{1, 2} }

// refusal is a second error type of the package.
type refusal struct{ code int }

func (r *refusal) Error() string { return "refusal" }

// asserted finds the *fault an error holds.
func (b *box) asserted() {
	var err error = &fault{code: 42}
	if f, ok := err.(*fault); ok {
		b.out = f.code
	}
}

// assertedControl asks an error that holds another type.
func (b *box) assertedControl() {
	b.out = 7
	var err error = &refusal{code: 42}
	if f, ok := err.(*fault); ok {
		b.out = f.code
	}
}

// assertedNil asks a nil error, which holds no type.
func (b *box) assertedNil() {
	var err error
	if _, ok := err.(*fault); !ok {
		b.out = 42
	}
}

// assertedNilControl asks an error that holds the type.
func (b *box) assertedNilControl() {
	var err error = &fault{code: 1}
	if _, ok := err.(*fault); !ok {
		b.out = 42
	} else {
		b.out = 3
	}
}

// assertedZero asks an error that holds another type, and gets the zero
// value of the type it asked for.
func (b *box) assertedZero() {
	var err error = &refusal{code: 42}
	f, ok := err.(*fault)
	if !ok && f == nil {
		b.out = 42
	}
}

// assertedZeroControl asks an error that holds the type, so the value is
// not the zero value.
func (b *box) assertedZeroControl() {
	var err error = &fault{code: 42}
	f, ok := err.(*fault)
	if !ok && f == nil {
		b.out = 42
	}
}

// assertedAlone asserts with one result, which panics in Go where the type
// is wrong.
func (b *box) assertedAlone() {
	var err error = &fault{code: 42}
	b.out = err.(*fault).code
}

// assertedInterface asserts an interface type.
func (b *box) assertedInterface() {
	var v any = &fault{}
	if _, ok := v.(error); ok {
		b.out = 42
	}
}

// keepAnyMap keeps a map of any, as JSON is built, which Go names
// map[string]interface {}.
func (b *box) keepAnyMap() { b.kept = map[string]any{"a": 1} }

// keepMapPointer keeps a pointer to a map of any, as a decoder is given.
func (b *box) keepMapPointer() {
	m := map[uint64]any{}
	b.kept = &m
}

// issued builds a JSON object as a map of any.
func issued(n int) map[string]any {
	out := map[string]any{"issued": true}
	if n > 1 {
		out["count"] = n
	}
	return out
}

// assertedAnyMap puts a map of any in an interface and asserts it back.
func (b *box) assertedAnyMap() {
	b.kept = issued(2)
	if m, ok := b.kept.(map[string]any); ok {
		b.out = len(m) + 40
	}
}

// assertedAnyMapControl builds one with a single entry.
func (b *box) assertedAnyMapControl() {
	b.kept = issued(1)
	if m, ok := b.kept.(map[string]any); ok {
		b.out = len(m) + 40
	}
}
