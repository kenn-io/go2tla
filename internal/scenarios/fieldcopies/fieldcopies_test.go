package fieldcopies

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

// The address of a field of a local struct of another package, keeps the
// value of the field even after the last direct read of the struct.
func TestKeptFieldAddress(t *testing.T) {
	b := fresh()
	b.keep()
	if b.n != 7 {
		t.Fatalf("Go reads %d", b.n)
	}
	scenariotest.Verify(t, fresh, (*box).keep, "Seven", func(b *box) bool { return !modelcheck.Done("a") || b.n == 7 })
	scenariotest.Breaks(t, fresh, (*box).keep, "NotSeven", func(b *box) bool { return !modelcheck.Done("a") || b.n != 7 })
}

// The struct may be read before the &, in an earlier statement and in the
// condition of the if whose branch holds it.
func TestFieldReadBeforeTakingAddress(t *testing.T) {
	b := fresh()
	b.readFirst()
	if b.n != 7 || b.m != 9 {
		t.Fatalf("Go reads %d and %d", b.n, b.m)
	}
	scenariotest.Verify(t, fresh, (*box).readFirst, "Both", func(b *box) bool { return !modelcheck.Done("a") || b.n == 7 && b.m == 9 })
	scenariotest.Breaks(t, fresh, (*box).readFirst, "NotBoth", func(b *box) bool { return !modelcheck.Done("a") || b.n != 7 || b.m != 9 })
}

// Go reads an operand after a call to its right in one statement, a
// deferred call runs at return, and a goto runs a read again: each sees
// the write through the pointer.
func TestGoReadsTheFieldAfterTheWrite(t *testing.T) {
	for _, test := range []struct {
		run  func(*box)
		want int
	}{{(*box).sameExpression, 18}, {(*box).switchCase, 9}, {(*box).deferred, 9}, {(*box).jumped, 9}} {
		b := fresh()
		test.run(b)
		if b.n != test.want {
			t.Errorf("Go gives %d, and the fixture is written for %d", b.n, test.want)
		}
	}
}

// A local struct of an imported type now shares its field with the
// pointer, including when a closure or deferred call reads it later, and
// where it is a named result a bare return reads.
func TestAFieldReadAgainSharesStorage(t *testing.T) {
	for _, run := range []func(*box){(*box).readBack, (*box).captured, (*box).looped, (*box).aliased, (*box).namedRun, (*box).header, (*box).sameStore, (*box).aliasReceiver, (*box).sameExpression, (*box).switchCase, (*box).deferred, (*box).switched} {
		b := fresh()
		run(b)
		if b.n == 7 {
			t.Fatal("Go does not change the field")
		}
	}
	for _, run := range []func(*box){(*box).readBack, (*box).captured, (*box).aliased, (*box).namedRun, (*box).sameStore, (*box).switchCase, (*box).deferred, (*box).switched} {
		scenariotest.Verify(t, fresh, run, "Nine", func(b *box) bool { return !modelcheck.Done("a") || b.n == 9 })
		scenariotest.Breaks(t, fresh, run, "Old", func(b *box) bool { return !modelcheck.Done("a") || b.n == 7 })
	}
	scenariotest.Verify(t, fresh, (*box).looped, "One", func(b *box) bool { return !modelcheck.Done("a") || b.n == 1 })
	scenariotest.Breaks(t, fresh, (*box).looped, "Zero", func(b *box) bool { return !modelcheck.Done("a") || b.n == 0 })
	scenariotest.Verify(t, fresh, (*box).sameExpression, "Sum", func(b *box) bool { return !modelcheck.Done("a") || b.n == 18 })
	scenariotest.Breaks(t, fresh, (*box).sameExpression, "Old", func(b *box) bool { return !modelcheck.Done("a") || b.n == 16 })
}

// A variable declared in a loop header still has no object.
func TestAFieldWithoutStorageIsRefused(t *testing.T) {
	// The field promoted from an embedded imported struct still has no cell.
	scenariotest.Refused(t, scenariotest.One(fresh, (*box).aliasReceiver, "Any", func(*box) bool { return true }),
		"takes the address of a variable or a field")
	const want = "a scenario check gives a field a cell of its own only in an object"
	scenariotest.Refused(t, scenariotest.One(fresh, (*box).header, "Any", func(*box) bool { return true }), want)
}

// A goto could run a read before the & again, and a scenario check reads no
// goto.
func TestAGotoBackToAReadIsRefused(t *testing.T) {
	const want = "a scenario check does not read goto"
	scenariotest.Refused(t, scenariotest.One(fresh, (*box).jumped, "Any", func(*box) bool { return true }), want)
}
