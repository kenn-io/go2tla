package stubs

import (
	"cmp"
	"slices"

	"go.kenn.io/go2tla/internal/scenarios/stubs/feed"
)

func sendMax[T ~uint8 | ~uint16](c chan int)  { c <- int(^T(0)) }
func startMax[T ~uint8 | ~uint16](c chan int) { go sendMax[T](c) }

func (r *reader) maxima() {
	c := make(chan int, 2)
	startMax[uint8](c)
	startMax[uint16](c)
	a := <-c
	b := <-c
	r.got = a + b
}

func (r *reader) ordered() {
	v := []int{3, 7}
	slices.SortFunc(v, cmp.Compare)
	r.got = v[0]
}

func makeSeed() int { return 7 }

var seed = makeSeed()

func withSeed[T any](v T) T { return feed.Identity(v) }
func (r *reader) seeded()   { r.got = withSeed(7) }

type seedSource[T any] struct{ value T }

func (*seedSource[T]) read(v T) T { return feed.Identity(v) }

func (r *reader) methodSeed() {
	s := &seedSource[int]{}
	r.got = s.read(7)
}

// The parameters change places between the two types, so each step must
// carry its own receiver's arguments.
type seedPair[A, B any] struct{ value A }
type seedSwap[A, B any] struct{ value B }

func (*seedPair[A, B]) first(v A) A {
	s := &seedSwap[B, A]{}
	return s.second(v)
}

func (*seedSwap[A, B]) second(v B) B {
	s := &seedSource[B]{}
	return s.read(v)
}

func (r *reader) nestedMethodSeed() {
	p := &seedPair[int, string]{}
	r.got = p.first(7)
}

func (*seedPair[A, B]) stored(v A) A {
	s := &seedSource[A]{}
	read := s.read
	return read(v)
}

func (r *reader) storedMethodSeed() {
	p := &seedPair[int, string]{}
	r.got = p.stored(7)
}

func countdown(n int) int {
	if n == 0 {
		return 7
	}
	return countdown(n - 1)
}

// A check cannot read this initializer, since countdown calls itself.
var recursiveSeed = countdown(1)

var fromVariable, fromInit int

func setupVariable[T any]() int {
	fromVariable = 7
	return 0
}

func setupInit[T any]() int {
	fromInit = 7
	return 0
}

var _ = setupVariable[int]()

func init() {
	setupInit[string]()
	setupInit[int]()
}

func setVariable() int   { fromVariable = 7; return 0 }
func breakVariable() int { fromVariable = 8; return 0 }
func setInit() int       { fromInit = 7; return 0 }
func breakInit() int     { fromInit = 8; return 0 }

func (r *reader) readVariable() { r.got = fromVariable }
func (r *reader) readInit()     { r.got = fromInit }
