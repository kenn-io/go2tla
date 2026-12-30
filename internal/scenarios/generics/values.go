package generics

import (
	"cmp"
	"slices"
)

func plus[T ~int](x T) T                  { return x + 2 }
func plusInt(x int) int                   { return x + 2 }
func apply[T any](v T, f func(T) T) T     { return f(v) }
func applyInt(v int, f func(int) int) int { return f(v) }
func isSeven[T ~int](x T) bool            { return x == 7 }
func sevenInt(x int) bool                 { return x == 7 }

type item[T any] struct{ n T }

func (i item[T]) valueOf() T { return i.n }

type intItem struct{ n int }

func (i intItem) valueOf() int { return i.n }

func (s *service) values() {
	var f func(int) int = plus
	v := item[int]{f(1)}
	read := v.valueOf
	s.got = apply[int](read(), plus[int]) + slices.IndexFunc([]int{1, 2, 7}, isSeven[int])
}
func (s *service) concreteValues() {
	f := plusInt
	v := intItem{f(1)}
	read := v.valueOf
	s.got = applyInt(read(), plusInt) + slices.IndexFunc([]int{1, 2, 7}, sevenInt)
}
func (s *service) otherValues() { s.got = apply(4, plus[int]) }

var savedPlus = plus[int]

func makePlus[T ~int]() func(T) T { return plus[T] }

func readItem[T any](i item[T]) T {
	read := i.valueOf
	return read()
}

func (s *service) retainedValues() {
	f := makePlus[int]()
	s.got = readItem(item[int]{f(savedPlus(3))})
}

func (s *service) retainedControl() {
	f := makePlus[int]()
	s.got = readItem(item[int]{f(savedPlus(4))})
}

func keepValue[T any](f func(T) T) func(T) T { return f }
func forwardPlus[T ~int]() func(T) T         { return keepValue[T](plus[T]) }
func (s *service) forwarded() {
	f := forwardPlus[int]()
	s.got = f(5)
}
func (s *service) forwardedControl() {
	f := forwardPlus[int]()
	s.got = f(3)
}

func compareValue[T cmp.Ordered]() func(T, T) int { return cmp.Compare[T] }
func (s *service) comparison() {
	f := compareValue[int]()
	s.got = 6 + f(4, 3)
}
func (s *service) comparisonControl() {
	f := compareValue[int]()
	s.got = 6 + f(3, 4)
}

func invoke[T any](v T, callback func(T) T) T { return callback(v) }
func (s *service) storedHelper() {
	f := invoke[int]
	s.got = f(5, plus[int])
}
func (s *service) storedHelperControl() {
	f := invoke[int]
	s.got = f(6, plus[int])
}
