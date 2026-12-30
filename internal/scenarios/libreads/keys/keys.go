// Package keys is a package of the module that the libreads fixtures call.
// The check reads its functions for a write through what they are given,
// following a value into the functions of the module it is passed on to.
package keys

import "crypto/ecdsa"

// Valid reads the key through a method of crypto/ecdsa with a pointer
// receiver, which the check takes to read.
func Valid(key *ecdsa.PublicKey) bool {
	if key == nil {
		return false
	}
	_, err := key.Bytes()
	return err == nil
}

// Fingerprint passes the key on to Valid, which only reads it.
func Fingerprint(key *ecdsa.PublicKey) string {
	if !Valid(key) {
		return ""
	}
	return "sha256"
}

// Counter is a value of the module that Reset writes into.
type Counter struct{ N int }

// Reset passes the counter on to zero, which writes into it.
func Reset(c *Counter) { zero(c) }

func zero(c *Counter) { c.N = 0 }

// Stamp is a struct of the module that holds a pointer.
type Stamp struct {
	N  int
	At *int
}

// Clean changes its own copy of the stamp it is given by value.
func Clean(s Stamp) Stamp {
	s.N = 0
	s.At = nil
	return s
}

// Mark writes through the pointer the stamp holds, which the caller shares.
func Mark(s Stamp) { *s.At = 1 }

// Touch changes its own copy of the stamp, then passes it on to Mark.
func Touch(s Stamp) {
	s.N = 0
	Mark(s)
}

// Embedded embeds a pointer to a counter.
type Embedded struct{ *Counter }

// Promote writes the counter's field through the embedded pointer.
func Promote(e Embedded) { e.N = 1 }

// Ref holds a pointer to a counter.
type Ref struct{ C *Counter }

// Shadow names the counter as its parameter, and writes through it.
func Shadow(s Ref) {
	if s := s.C; s != nil {
		s.N = 1
	}
}

// ShadowForward names the counter as its parameter, and passes it on to
// zero, which writes into it.
func ShadowForward(s Ref) {
	if s := s.C; s != nil {
		zero(s)
	}
}

// Clear zeroes the counter.
func (c *Counter) Clear() { c.N = 0 }

// Clean2 holds a value whose Clear changes nothing, beside a counter.
type Clean2 struct {
	Safe    Safe
	Counter *Counter
}

// Safe has a Clear with a value receiver.
type Safe struct{}

// Clear changes nothing.
func (Safe) Clear() {}

// clearer is what Dispatch calls Clear on.
type clearer interface{ Clear() }

// Dispatch calls Clear on what it is given.
func Dispatch(c clearer) { c.Clear() }

// Both passes a value whose Clear changes nothing, then the counter, to
// Dispatch.
func Both(h Clean2) {
	Dispatch(h.Safe)
	Dispatch(h.Counter)
}

// Checked changes its own copy of the stamp, and passes on only an int
// read from it.
func Checked(s Stamp) Stamp {
	s.N = clamp(s.N)
	return s
}

func clamp(n int) int { return max(n, 0) }

// Generic passes the counter on to a generic function of the module,
// named with its type argument.
func Generic(c *Counter) { setTo[int](c, 0) }

func setTo[T any](c *Counter, _ T) { c.N = 0 }

// Bag holds counters by pointer beside a count of its own.
type Bag struct {
	N     int
	Items []*Counter
}

// RangeBump changes its own copy of the bag, then writes through each
// counter it holds, bound by a range.
func RangeBump(b Bag) {
	b.N = 0
	for _, p := range b.Items {
		p.N++
	}
}

// VarBump changes its own copy of the bag, then writes through a counter
// bound by var.
func VarBump(b Bag) {
	b.N = 0
	var p = b.Items[0]
	p.N = 1
}

type zeroer struct{}

// Apply zeroes the counter it is given.
func (zeroer) Apply(c *Counter) { c.N = 0 }

// Delegate passes a counter the bag holds to a method of the module on
// another value.
func Delegate(b Bag) {
	var z zeroer
	z.Apply(b.Items[0])
}

// Crew holds a zeroer beside the counters, and options of its own.
type Crew struct {
	Worker  zeroer
	Items   []*Counter
	Options Options
}

// Options holds only values.
type Options struct{ Limit int }

// Validate reads the options it is given.
func (zeroer) Validate(o Options) bool { return o.Limit > 0 }

// Check passes a copy of the crew's options to a method of the module.
func Check(c Crew) bool { return c.Worker.Validate(c.Options) }

// Work passes a counter the crew holds to a method of the module on a
// field of the crew, with a value receiver.
func Work(c Crew) { c.Worker.Apply(c.Items[0]) }

// Lookup reads whether a map holds a key with var, and passes on only the
// answer.
func Lookup(m map[string]*Counter) bool {
	var _, ok = m["a"]
	return valid(ok)
}

func valid(ok bool) bool { return ok }

// Sum passes the numbers on to a function the package keeps to itself,
// which ranges over them.
func Sum(xs []int) int { return total(xs) }

// Head passes a part of the numbers on to the same function.
func Head(xs []int) int { return total(xs[:1]) }

func total(xs []int) int {
	n := 0
	for _, x := range xs {
		n += x
	}
	return n
}

// Value reads the counter through a pointer receiver.
func (c *Counter) Value() int { return c.N }

// Peek calls a method of the module with a pointer receiver that reads.
func Peek(c *Counter) int { return c.Value() }

// Count reads each counter through a method the package keeps to itself,
// called on a variable of a range.
func Count(cs []*Counter) int { return count(cs) }

func count(cs []*Counter) int {
	n := 0
	for _, c := range cs {
		n += c.value()
	}
	return n
}

func (c *Counter) value() int { return c.N }

// Same gives back the counter it is given.
func Same(c *Counter) *Counter { return c }

// ZeroSame writes the counter through what Same gives back.
func ZeroSame(c *Counter) { Same(c).N = 0 }

// MarkEach passes each stamp, a copy that holds a pointer, on to Mark,
// which writes through it.
func MarkEach(ss []Stamp) { markAll(ss) }

func markAll(ss []Stamp) {
	for _, st := range ss {
		Mark(st)
	}
}

// Walk passes the counter on to itself, which the check does not follow.
func Walk(c *Counter, n int) int {
	if n == 0 {
		return c.N
	}
	return Walk(c, n-1)
}

// Deep passes the counter on through seven functions that only read it,
// past the depth the check follows.
func Deep(c *Counter) int  { return deep1(c) }
func deep1(c *Counter) int { return deep2(c) }
func deep2(c *Counter) int { return deep3(c) }
func deep3(c *Counter) int { return deep4(c) }
func deep4(c *Counter) int { return deep5(c) }
func deep5(c *Counter) int { return deep6(c) }
func deep6(c *Counter) int { return deep7(c) }
func deep7(c *Counter) int { return c.N }

// Kept keeps the counter in a variable of its own, which the check does
// not follow.
func Kept(c *Counter) int { return kept(c) }

func kept(c *Counter) int {
	d := c
	return d.N
}

// CheckedKey passes the key on to a function the package keeps to itself.
// Neither is inlined, as a larger function would not be, so the type
// checker's view of the package has no validKey, as for an es256 helper.
//
//go:noinline
func CheckedKey(key *ecdsa.PublicKey) bool { return validKey(key) }

//go:noinline
func validKey(key *ecdsa.PublicKey) bool {
	_, err := key.Bytes()
	return key != nil && err == nil
}

// Forward passes the embedded value on to Promote, which writes through
// the pointer it embeds.
func Forward(e Embedded) { Promote(e) }
