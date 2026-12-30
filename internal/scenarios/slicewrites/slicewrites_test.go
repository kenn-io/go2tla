package slicewrites

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func marked(b *box) bool  { return !modelcheck.Done("a") || b.first == "done" && b.second == "done" }
func half(b *box) bool    { return !modelcheck.Done("a") || b.second == "" }
func bumped(b *box) bool  { return !modelcheck.Done("a") || b.a == 2 && b.b == 5 }
func same(b *box) bool    { return !modelcheck.Done("a") || b.a == 1 }
func aliased(b *box) bool { return !modelcheck.Done("a") || b.a == 9 }

// A store into an element changes the array the slice shares, as in Go.
func TestAStoreIntoAnElementReadsAsGo(t *testing.T) {
	b := fresh()
	b.mark()
	b.bump()
	if b.rows[1].state != "done" || b.list[0] != 2 {
		t.Fatal("Go gives other values than the fixture is written for")
	}
	scenariotest.Verify(t, fresh, (*box).mark, "Marked", marked)
	scenariotest.Breaks(t, fresh, (*box).mark, "Half", half)
	scenariotest.Verify(t, fresh, (*box).bump, "Bumped", bumped)
	scenariotest.Breaks(t, fresh, (*box).bump, "Same", same)
	scenariotest.Verify(t, fresh, (*box).alias, "Aliased", aliased)
	scenariotest.Breaks(t, fresh, (*box).alias, "Same", same)
}

// A store past the end stops the program, as in Go.
func TestAStorePastTheEndStops(t *testing.T) {
	scenariotest.Panic(t, scenariotest.One(fresh, (*box).outOfRange, "Any", func(b *box) bool { return true }), "",
		"index out of range [5] with length 2")
}

// A store into an element beside another store, and a sync operation on
// a value in an element, are refused, naming them.
func TestWhatSliceStoresRefuse(t *testing.T) {
	scenariotest.Refusals(t, fresh, "Any", func(b *box) bool { return true }, []scenariotest.Refusal[*box]{
		{(*box).pair, "b.list[i] stores into an element of a slice that i, another store of the statement, helps find"},
		{(*box).lockElement, "b.locks[0].mu.Lock is on a value in an element of a slice"},
		{(*box).addElement, "atomic.AddInt64 is on a value in an element of a slice"},
	})
}

func swapped(b *box) bool { return b.first != "x" || (b.a == 2 && b.b == 1) }

// Several stores in one statement, into elements whose index no other
// store of it changes, read as Go runs them: every value first, then the
// stores left to right. A swap swaps, and two fields of one element both
// change.
func TestSeveralStoresIntoElements(t *testing.T) {
	b := fresh()
	b.swap()
	if b.a != 2 || b.b != 1 {
		t.Fatalf("Go gives %d, %d", b.a, b.b)
	}
	scenariotest.Verify(t, fresh, (*box).swap, "Swapped", swapped)
	scenariotest.Breaks(t, fresh, (*box).swap, "Kept", func(b *box) bool { return b.first != "x" || b.a == 1 })
	b = fresh()
	b.fields()
	if b.first != "x" || b.a != 3 {
		t.Fatalf("Go gives %q, %d", b.first, b.a)
	}
	both := func(b *box) bool { return b.second != "y" || (b.first == "x" && b.a == 3) }
	scenariotest.Verify(t, fresh, (*box).fields, "Both", both)
	scenariotest.Breaks(t, fresh, (*box).fields, "None", func(b *box) bool { return b.second != "y" || b.a == 0 })
}

// A local named as a field is not that field.
func TestSeveralStoresFindTheirElementsFirst(t *testing.T) {
	b := fresh()
	b.sameName()
	if b.a != 9 || b.b != 1 {
		t.Fatalf("Go gives %d, %d", b.a, b.b)
	}
	both := func(b *box) bool { return b.first != "x" || (b.a == 9 && b.b == 1) }
	scenariotest.Verify(t, fresh, (*box).sameName, "Both", both)
	scenariotest.Breaks(t, fresh, (*box).sameName, "Kept", func(b *box) bool { return b.first != "x" || b.a == 1 })
}

// Several stores through a pointer to an element, which is another name
// for it, read too.
func TestSeveralStoresThroughAnElementPointer(t *testing.T) {
	b := fresh()
	b.throughPointer()
	if b.second != "y" || b.b != 4 {
		t.Fatalf("Go gives %q, %d", b.second, b.b)
	}
	both := func(b *box) bool { return b.first != "x" || (b.second == "y" && b.b == 4) }
	scenariotest.Verify(t, fresh, (*box).throughPointer, "Both", both)
	scenariotest.Breaks(t, fresh, (*box).throughPointer, "None", func(b *box) bool { return b.first != "x" || b.b == 0 })
}
