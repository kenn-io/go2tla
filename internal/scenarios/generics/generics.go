// Package generics holds the fixtures for generic functions of the package
// in a scenario check.
package generics

type result struct{ code int }

type other struct{ ok bool }

type service struct {
	replies chan result
	others  chan other
	got     int
	missed  bool
	done    bool
}

// ready has a reply of each type waiting.
func ready() *service {
	s := &service{replies: make(chan result, 1), others: make(chan other, 1)}
	s.replies <- result{code: 7}
	s.others <- other{ok: true}
	return s
}

// empty has no reply waiting.
func empty() *service {
	return &service{replies: make(chan result, 1), others: make(chan other, 1)}
}

// await takes a reply that is waiting, or gives the zero value where none
// is.
func await[T any](reply <-chan T) (T, bool) {
	var none T
	select {
	case r := <-reply:
		return r, true
	default:
		return none, false
	}
}

// relay passes the call on to await with its own type parameter.
func relay[T any](reply <-chan T) (T, bool) { return await(reply) }

// receive reads a result and an other through the generic functions.
func (s *service) receive() {
	r, ok := await(s.replies)
	o, _ := relay(s.others)
	if ok {
		s.got = r.code
	}
	s.missed = !o.ok
	s.done = true
}

// literal holds a function literal in a generic function.
func literal[T any](v T) T {
	f := func() T { return v }
	return f()
}

func (s *service) callsLiteral() { s.got = literal(7) }

type named struct{ n int }

func (v named) count() int { return v.n }

// counted calls a method through its type parameter.
func counted[T interface{ count() int }](v T) int { return v.count() }

func (s *service) callsMethod() { s.got = counted(named{n: 7}) }

// boxed compares through a struct type that names the type parameter.
func boxed[T comparable](v T) bool { return struct{ v T }{v}.v == v }

func (s *service) callsBoxed() { s.missed = boxed(true) }

// getter reads through an interface type that names the type parameter.
func getter[T any](g interface{ value() T }) T { return g.value() }

type seven struct{}

func (seven) value() int { return 7 }

func (s *service) callsGetter() { s.got = getter[int](seven{}) }

// desk is another name for service.
type desk = service

// enabled is a package variable read inside a generic function.
var enabled = true

// mark sets a field through the alias and reads a package variable, in a
// generic function: neither names the type parameter.
func mark[T any](d *desk, v T) {
	d.done = enabled
}

func (s *service) callsMark() { mark(s, 1) }
