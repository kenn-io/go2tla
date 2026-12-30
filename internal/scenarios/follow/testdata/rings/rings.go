// Package rings holds the scenario functions of the opening tests, which
// live in a package of the module and not in the external test package.
package rings

import (
	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenarios/follow/testdata/ring"
)

type Box struct {
	OK, Other bool
	N         int
	Ring      *ring.Ring[int, string]
}

func Fresh() *Box          { return &Box{} }
func Shared() *Box         { return &Box{Ring: ring.New[int, string](1)} }
func Observed(b *Box) bool { return !modelcheck.Done("a") || b.OK }
func Opposite(b *Box) bool { return !modelcheck.Done("a") || !b.OK }
func Both(b *Box) bool {
	return (!modelcheck.Done("a") || b.OK) && (!modelcheck.Done("b") || b.Other)
}
func Neither(b *Box) bool { return !modelcheck.Done("a") || !modelcheck.Done("b") || !b.OK || !b.Other }
func Kept(b *Box) bool    { return b.Ring != nil }
func Lost(b *Box) bool    { return b.Ring == nil }

// Evicts records every call's results and later lookups, not just the end.
func Evicts(b *Box) { b.OK = evicts(1) }

// Wide keeps both keys, so the first is still there.
func Wide(b *Box) { b.OK = evicts(2) }

func evicts(size int) bool {
	r := ring.New[int, string](size)
	first, second := r.Put(1, "one"), r.Put(2, "two")
	_, old := r.Get(1)
	again := r.Put(2, "second")
	value, ok := r.Get(2)
	return !first && second && !old && !again && ok && value == "second"
}

// Forth and Back make rings of two instances in both orders.
func Forth(b *Box) {
	x, y := ring.New[int, string](1), ring.New[string, int](1)
	b.OK = apart(x, y)
}

func Back(b *Box) {
	y, x := ring.New[string, int](1), ring.New[int, string](1)
	b.Other = apart(x, y)
}

func apart(x *ring.Ring[int, string], y *ring.Ring[string, int]) bool {
	x.Put(1, "one")
	y.Put("one", 1)
	x.Put(2, "two")
	_, gone := x.Get(1)
	n, ok := y.Get("one")
	return !gone && ok && n == 1
}

// Many makes ten rings of each instance, more than one place holds of one.
func Many(b *Box) {
	for i := range 10 {
		x, y := ring.New[int, string](1), ring.New[string, int](1)
		x.Put(i, "one")
		y.Put("one", i)
		if v, ok := y.Get("one"); ok && v == i {
			b.N++
		}
	}
	b.OK = b.N == 10
}

func Alias(b *Box) {
	b.Ring = ring.New[int, string](1)
	other := b.Ring
	other.Put(1, "one")
	v, ok := b.Ring.Get(1)
	b.OK = ok && v == "one"
}

func Spare(b *Box) {
	v, looped := ring.New[int, string](1).Spare("kept")
	b.OK = looped && v == "kept"
}

// Held calls a method on a ring in a variable, which takes its address.
func Held(b *Box) {
	var r ring.Ring[int, string]
	_, ok := r.Get(1)
	b.OK = !ok
}

func Counted(b *Box)                          { b.OK = ring.New[int, string](1).Count() == 0 }
func NoneCounted(*ring.Ring[int, string]) int { return 0 }

// Floats has a value the opening does not hold, so its ring stays a
// library value the check cannot look into.
func Floats(b *Box) { b.OK = ring.New[int, float64](1).Put(1, 1.5) }

func Global(b *Box)  { b.OK = ring.Global(b.Ring) == 1 }
func Closure(b *Box) { b.OK = ring.Closure(b.Ring) == 1 }
func Local(b *Box)   { b.OK = ring.Local(b.Ring) == 1 }
func Dynamic(b *Box) { b.OK = ring.Dynamic(b.Ring) == 0 }
func Slices(b *Box)  { b.OK = ring.Slices(b.Ring) == 1 }
func Seconds(b *Box) { b.OK = ring.Seconds(b.Ring) == 0 }
func Later(b *Box)   { b.OK = ring.Later(b.Ring) == 1 }
func Launch(b *Box)  { b.OK = ring.Launch(b.Ring) == 1 }

// Listed finds the ring among the objects of its type.
func Listed(b *Box) bool {
	for _, r := range modelcheck.All[*ring.Ring[int, string]]() {
		if r == b.Ring {
			return true
		}
	}
	return false
}
func Unlisted(b *Box) bool {
	for _, r := range modelcheck.All[*ring.Ring[int, string]]() {
		if r == b.Ring {
			return false
		}
	}
	return true
}

// Errors tells two errors of one text apart, and one from itself.
func Errors(b *Box) {
	r := ring.New[int, string](1)
	none := r.Full()
	r.Put(1, "one")
	first, second := r.Full(), r.Full()
	same := first
	b.OK = none == nil && first != nil && first != second && same == first
}

// Hookless leaves the hook nil, and the branch that needs one out.
func Hookless(b *Box) { b.OK = ring.Sets(ring.New[int, string](1), nil) == 1 }

func Guarded(b *Box) { b.OK = ring.Guarded(b.Ring) }
func Vague(b *Box)   { b.OK = ring.Vague(b.Ring, "text") != nil }
func Reads(b *Box)   { b.OK = ring.Reads(b.Ring) == 1 }
func Tries(b *Box)   { b.OK = ring.Tries(b.Ring) }
func Sets(b *Box)    { b.OK = ring.Sets(b.Ring, hook) == 1 }
func Hooks(b *Box)   { b.OK = ring.Hooks(&ring.Hooked{}) == 0 }
func hook(int)       {}

func Constant(b *Box) { b.OK = ring.Sized(1) == 2 && ring.Sized(3) == 6 }
func Width(b *Box)    { b.OK = ring.Width(1) == 8 }
func Variable(b *Box) { b.OK = ring.Sized(b.N+1) == 2 }
func Negative(b *Box) { b.OK = ring.Sized(1)+ring.Sized(-1) == 2 }
func Flipped(b *Box)  { b.OK = ring.Flipped(1) == -1 }
func Promotes(b *Box) { b.OK = ring.Promotes(&ring.Promoted{}) == 0 }
