// Package typeswitches holds the fixtures for a type switch in a scenario
// check. Each function stores 42 when Go runs it, and its control stores
// another number.
package typeswitches

import (
	"errors"
	"strconv"
)

type fault struct{ code int }

func (f *fault) Error() string { return "fault" }

type refusal struct{ code int }

func (r *refusal) Error() string { return "refusal" }

type snapshot struct{ mark int }

type changes struct{ mark int }

type box struct {
	out  int
	page any
}

func fresh() *box { return &box{} }

// code reads the code of the error type it finds.
func code(err error) int {
	switch e := err.(type) {
	case *fault:
		return e.code
	case *refusal:
		return e.code + 1
	case nil:
		return -1
	default:
		return -2
	}
}

// pointer finds a *fault.
func (b *box) pointer() { b.out = code(&fault{code: 42}) }

// pointerControl finds a *refusal.
func (b *box) pointerControl() { b.out = code(&refusal{code: 42}) }

// none finds nil.
func (b *box) none() { b.out = code(nil) + 43 }

// noneControl finds an error of the package that no case names.
func (b *box) noneControl() { b.out = code(errors.New("x")) + 43 }

// byValue sets the mark of the struct the page holds, and puts it back, as
// a switch on a JSON page does.
func (b *box) byValue() {
	b.page = changes{mark: 1}
	switch typed := b.page.(type) {
	case snapshot:
		typed.mark = 40
		b.page = typed
	case changes:
		typed.mark += 41
		b.page = typed
	}
	if c, ok := b.page.(changes); ok {
		b.out = c.mark
	}
}

// byValueControl holds a snapshot.
func (b *box) byValueControl() {
	b.page = snapshot{mark: 1}
	switch typed := b.page.(type) {
	case snapshot:
		typed.mark = 40
		b.page = typed
	case changes:
		typed.mark += 41
		b.page = typed
	}
	if c, ok := b.page.(snapshot); ok {
		b.out = c.mark
	}
}

// basic tells an int from a string, and keeps the value of each.
func (b *box) basic(v any) {
	switch x := v.(type) {
	case int:
		b.out = x
	case string:
		b.out = len(x)
	}
}

// anInt holds an int.
func (b *box) anInt() { b.basic(42) }

// anIntControl holds a string of three bytes.
func (b *box) anIntControl() { b.basic("abc") }

// several has a case of two types, whose variable keeps the interface.
func (b *box) several(v any) {
	switch x := v.(type) {
	case int, string:
		if x == any(7) {
			b.out = 42
		}
	default:
		b.out = 1
	}
}

// severalMatch holds one of the two types.
func (b *box) severalMatch() { b.several(7) }

// severalControl holds a bool, which goes to the default.
func (b *box) severalControl() { b.several(true) }

// noVariable switches without a variable, with an init statement.
func (b *box) noVariable() {
	switch v := any([]byte("x")); v.(type) {
	case []byte:
		b.out = 42
	default:
		b.out = 3
	}
}

// noVariableControl holds a string.
func (b *box) noVariableControl() {
	switch v := any("x"); v.(type) {
	case []byte:
		b.out = 42
	default:
		b.out = 3
	}
}

// breaks leaves the switch early.
func (b *box) breaks() {
	var v any = 5
	switch v.(type) {
	case int:
		b.out = 42
		if b.out > 0 {
			break
		}
		b.out = 0
	}
}

// breaksControl does not take the case.
func (b *box) breaksControl() {
	var v any = "5"
	b.out = 9
	switch v.(type) {
	case int:
		b.out = 42
		if b.out > 0 {
			break
		}
		b.out = 0
	}
}

// anInterface has a case of an interface type.
func (b *box) anInterface() {
	var v any = &fault{}
	switch v.(type) {
	case error:
		b.out = 42
	}
}

// outside switches on an error a call outside the package returned, whose
// type the check does not know.
func (b *box) outside() {
	_, err := strconv.Atoi(" 1")
	b.out = code(err)
}

// held is what a Setup switches on first.
func held() any { return 42 }

// switchedSetup starts with a type switch on a call.
func switchedSetup() *box {
	switch v := held().(type) {
	case int:
		return &box{out: v}
	}
	return &box{}
}

// generic reads the value through a generic helper.
func (b *box) generic() { b.out = payloadInt(42) }

// genericControl holds another number.
func (b *box) genericControl() { b.out = payloadInt(41) }

// payloadInt switches on an int in a generic function.
func payloadInt(n int) int {
	switch x := any(n).(type) {
	case int:
		return pass[int](x)
	}
	return 0
}

// pass returns its value, through a type switch of a generic function.
func pass[T any](v T) T {
	switch x := any(v).(type) {
	case T:
		return x
	}
	var zero T
	return zero
}
