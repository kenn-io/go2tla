package arrays

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func stored(b *box) bool  { return !modelcheck.Done("a") || b.n == 177 }
func shared(b *box) bool  { return !modelcheck.Done("a") || b.n == 95 && b.m == 23 }
func same(b *box) bool    { return !modelcheck.Done("a") || b.same }
func pointed(b *box) bool { return !modelcheck.Done("a") || b.n == 4 }

// Each rule holds where Go ends as the fixture says, and fails on a control
// that Go ends otherwise.
func TestAnArrayReadsAsGo(t *testing.T) {
	scenariotest.RulesAsGo(t, fresh, "AsGo", map[string]scenariotest.RuleCase[*box]{
		"an element read and stored":       {(*box).elements, (*box).elementsControl, stored, func(b *box) bool { return b.n == 177 }},
		"a slice that shares its array":    {(*box).sliceShares, (*box).sliceCopies, shared, func(b *box) bool { return b.n == 95 && b.m == 23 }},
		"a slice of a field's array, read": {(*box).compared, (*box).comparedControl, same, func(b *box) bool { return b.same }},
		"an array through a pointer":       {(*box).pointed, (*box).elementsControl, pointed, func(b *box) bool { return b.n == 4 }},
		"a search that writes the array":   {(*box).searched, (*box).searchedCopy, same, func(b *box) bool { return b.same }},
		"a slice of a named result":        {(*box).callNamed, (*box).elementsControl, pointed, func(b *box) bool { return b.n == 4 }},
	})
}

func sampled(b *box) bool { return !modelcheck.Done("a") || b.n == 0 || b.n == 1 }
func stayed(b *box) bool  { return !modelcheck.Done("a") || b.n == 0 }
func both(b *box) bool    { return !modelcheck.Done("a") || !modelcheck.Done("b") || b.n == 2 }

// A call that fills a slice of a local array writes into the array, as
// io.ReadFull and binary.BigEndian.PutUint32 do: the byte read is one the
// policy makes up, so it is not always the zero the array started with.
func TestAFillThroughASliceReachesTheArray(t *testing.T) {
	scenariotest.Verify(t, fresh, (*box).filled, "Sampled", sampled)
	scenariotest.Breaks(t, fresh, (*box).filled, "Stayed", stayed)
	scenariotest.Verify(t, fresh, (*box).encoded, "Sampled", sampled)
	scenariotest.Breaks(t, fresh, (*box).encoded, "Stayed", stayed)
}

func zeroed(b *box) bool     { return !modelcheck.Done("a") || b.same == (b.n == 0) }
func alwaysZero(b *box) bool { return !modelcheck.Done("a") || b.same }
func neverZero(b *box) bool  { return !modelcheck.Done("a") || !b.same }

// An array a call of another package gives is its zero value, or one whose
// first element is another, and == tells them apart.
func TestAMadeUpArray(t *testing.T) {
	scenariotest.Verify(t, fresh, (*box).hashed, "Zeroed", zeroed)
	scenariotest.Breaks(t, fresh, (*box).hashed, "AlwaysZero", alwaysZero)
	scenariotest.Breaks(t, fresh, (*box).hashed, "NeverZero", neverZero)
}

func copied(b *box) bool { return !modelcheck.Done("a") || b.n == 6 }

// Calls of another package that read a slice of a field's array take a
// copy of it, and their results are made up: bytes.Compare may give any
// answer. append and a conversion copy its elements.
func TestACopyGivenToACallThatReads(t *testing.T) {
	b := fresh()
	b.ordered()
	if b.n != 6 {
		t.Fatalf("Go gives %d", b.n)
	}
	scenariotest.Verify(t, fresh, (*box).ordered, "Copied", copied)
	scenariotest.Breaks(t, fresh, (*box).compared, "Copied", copied)
	scenariotest.Breaks(t, fresh, (*box).ordered, "Same", same)
	scenariotest.Breaks(t, fresh, (*box).ordered, "NotSame", func(b *box) bool { return !modelcheck.Done("a") || !b.same })
}

// An element of an array in a field is one place the lock guards: two
// callers that count under it both count, and two that read before they
// lock lose one.
func TestAnElementUnderALock(t *testing.T) {
	scenariotest.Pair(fresh, (*box).bump, "Both", both).Verify(t, "")
	scenariotest.Pair(fresh, (*box).bumpRacy, "Both", both).ExpectViolation(t, "", "Both")
}

// An index or a slice past the end stops the program with Go's message.
func TestPastTheEndStops(t *testing.T) {
	for _, test := range []struct {
		run  func(*box)
		want string
	}{
		{(*box).outOfRange, "index out of range [5] with length 4"},
		{(*box).sliceOutOfRange, "slice bounds out of range [:5] with length 4"},
	} {
		scenariotest.Panic(t, scenariotest.One(fresh, test.run, "Any", func(b *box) bool { return true }), "", test.want)
	}
}

// A slice of a field's array that is kept, in a variable or by a
// conversion, is refused.
func TestWhatIsRefused(t *testing.T) {
	scenariotest.Refusals(t, fresh, "Any", func(b *box) bool { return true }, []scenariotest.Refusal[*box]{
		{(*box).keptSlice, "a slice of an array in a field or an element, only where it is given to a call, and this one is kept"},
		{(*box).ranged, "does not read a range over"},
		{(*box).converted, "a slice of an array in a field or an element, only where it is given to a call, and this one is kept"},
		{(*box).swapped, "a[i] stores into an element of an array that i, another store of the statement, helps find"},
		{(*box).helped, "which enc.Put writes into"},
		{(*box).linked, "reads a pointer only when it points to a struct, and this is a *links"},
		{(*box).pointers, "reads an array only of booleans, integers or strings, or of structs whose fields are those, and this is a [1]uintptr"},
	})
}

// An array of an instance of a generic integer type of the package is an
// array of integers.
func TestAnArrayOfAGenericInstance(t *testing.T) {
	b, c := &box{}, &box{}
	b.leveled()
	c.leveledControl()
	if !b.same || c.same {
		t.Fatal("Go does not find the arrays equal and the others not")
	}
	scenariotest.Verify(t, newSameBox, (*box).leveled, "Same", sameBox)
	scenariotest.Breaks(t, newSameBox, (*box).leveledControl, "Same", sameBox)
}

func newSameBox() *box { return &box{} }

func sameBox(b *box) bool { return !modelcheck.Done("a") || b.same }
