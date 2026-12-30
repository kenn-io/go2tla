// Package receiverorder holds the fixtures for a method call with a call
// among its arguments that replaces what the method is called on, as
// s.ptr.m(pair(s)). gc reads s.ptr after pair runs.
package receiverorder

// before marks the object a field holds when the statement begins, and
// after the one the call among the arguments puts there.
const (
	before = 1
	after  = 2
)

// target is what the methods are called on.
type target struct{ id int }

func (t target) byValue1(int) int         { return t.id }
func (t target) byValue2(int, int) int    { return t.id }
func (t *target) byPointer1(int) int      { return t.id }
func (t *target) byPointer2(int, int) int { return t.id }
func (t *target) apply1(int) int          { return t.id }
func (t *target) apply2(int, int) int     { return t.id }

// applier is the interface a field holds.
type applier interface {
	apply1(int) int
	apply2(int, int) int
}

// former and latter are two types an applier holds, one before the call
// and the other after it.
type former struct{}

func (former) apply1(int) int      { return before }
func (former) apply2(int, int) int { return before }

type latter struct{}

func (latter) apply1(int) int      { return after }
func (latter) apply2(int, int) int { return after }

type state struct {
	val  target
	ptr  *target
	held applier
	kind applier
	// got is which object the method ran on.
	got int
}

func fresh() *state {
	return &state{val: target{id: before}, ptr: &target{id: before}, held: &target{id: before}, kind: former{}}
}

// replace puts another object in every field a method is called on.
func replace(s *state) {
	s.val = target{id: after}
	s.ptr = &target{id: after}
	s.held = &target{id: after}
	s.kind = latter{}
}

func one(s *state) int {
	replace(s)
	return 0
}

func pair(s *state) (int, int) {
	replace(s)
	return 0, 0
}

// A method with a value receiver, called on a field that holds the value.
func (s *state) valueOne()  { s.got = s.val.byValue1(one(s)) }
func (s *state) valuePair() { s.got = s.val.byValue2(pair(s)) }

// A method with a value receiver, called through a pointer a field holds.
func (s *state) derefOne()  { s.got = s.ptr.byValue1(one(s)) }
func (s *state) derefPair() { s.got = s.ptr.byValue2(pair(s)) }

// A method with a pointer receiver, called on a pointer a field holds.
func (s *state) pointerOne()  { s.got = s.ptr.byPointer1(one(s)) }
func (s *state) pointerPair() { s.got = s.ptr.byPointer2(pair(s)) }

// A method of an interface a field holds: the call puts another object of
// the same type there.
func (s *state) heldOne()  { s.got = s.held.apply1(one(s)) }
func (s *state) heldPair() { s.got = s.held.apply2(pair(s)) }

// A method of an interface a field holds: the call puts a value of another
// type there.
func (s *state) kindOne()  { s.got = s.kind.apply1(one(s)) }
func (s *state) kindPair() { s.got = s.kind.apply2(pair(s)) }

// The controls: each keeps what the field holds in a variable before the
// statement, so the method runs on the object the call replaced.
func (s *state) keptValue() {
	v := s.val
	s.got = v.byValue2(pair(s))
}

func (s *state) keptPointer() {
	p := s.ptr
	s.got = p.byPointer2(pair(s))
}

func (s *state) keptHeld() {
	h := s.held
	s.got = h.apply2(pair(s))
}

func (s *state) keptKind() {
	k := s.kind
	s.got = k.apply2(pair(s))
}
