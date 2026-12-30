package library

import "context"

func Order(xs []int) { swap(xs) }
func swap(xs []int)  { xs[0], xs[1] = xs[1], xs[0] }

var Value int

func init()             { Value = 1 }
func Current() int      { return Value }
func Next() func() int  { n := 0; return func() int { n++; return n } }
func Interrupt(p []int) { p[0] = 1; panic("interrupted") }

func Two() int         { return 2 }
func Other() int       { n := 2; return n }
func Number() int      { return 6 }
func Large(n int) bool { return n > 5 }

type Reader interface{ Read() int }
type reader struct{}

func (reader) Read() int { return 1 }
func Open() Reader       { return reader{} }

func Expired() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 0)
	defer cancel()
	select {
	case <-ctx.Done():
		return true
	default:
		return false
	}
}

func Outer() int { return Two() }

func One() int                  { return 1 }
func Forward(expired bool) bool { return expired }

var StartupErr = initialError()

func initialError() error { return nil }

var StartupReader = initialReader()

func initialReader() Reader { return nil }

type Item struct{ n int }

// Each of these gives nil where the model holds a value that is not.
func NoReader() Reader { return nil }
func NoItem() *Item    { return nil }

var ClearedItem = &Item{}

func init() { ClearedItem = nil }

// Pick and Last are generic helpers for constructors of other packages.
func Pick[T any](yes, no T, first bool) T {
	if first {
		return yes
	}
	return no
}

// Relay reaches Pick with the type argument of its own caller.
func Relay[T any](v T) T { return Pick(v, v, true) }

func Last[T any](v T) T {
	all := []T{v}
	return all[0]
}

func Same[T comparable](a, b T) bool { return a == b }

type Slot[T any] struct{ value T }

func Hold[T any](v T) *Slot[T] { return &Slot[T]{v} }
func (s *Slot[T]) Get() T      { return s.value }

type Pair[K, V any] struct {
	key   K
	value V
}

func Join[K, V any](k K, v V) *Pair[K, V] { return &Pair[K, V]{k, v} }
func (p *Pair[K, V]) Key() K              { return p.key }

// Context gives a context of its own, which the model holds as an empty one.
func Context() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}

// Give gives back the context it is given.
func Give(ctx context.Context) context.Context { return ctx }
