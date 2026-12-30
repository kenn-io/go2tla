package cells

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func isOK(b *box) bool   { return !modelcheck.Done("a") || b.ok }
func notOK(b *box) bool  { return !modelcheck.Done("a") || !b.ok }
func two(b *box) bool    { return !modelcheck.Done("a") || b.n == 2 }
func one1(b *box) bool   { return !modelcheck.Done("a") || b.n == 1 }
func three(b *box) bool  { return !modelcheck.Done("a") || b.n == 3 }
func zero(b *box) bool   { return !modelcheck.Done("a") || b.n == 0 }
func always(b *box) bool { return true }

// Each fixture gives in the model what it gives in Go.
func TestAPointerCellReadsAsGo(t *testing.T) {
	b := fresh()
	b.shared()
	if b.n != 2 {
		t.Fatalf("Go gives %d", b.n)
	}
	scenariotest.Verify(t, fresh, (*box).shared, "Two", two)
	scenariotest.Breaks(t, fresh, (*box).shared, "One", one1)
	for name, run := range map[string]func(*box){"flagged": (*box).flagged, "owned": (*box).owned, "literal": (*box).literal} {
		b := fresh()
		run(b)
		if !b.ok {
			t.Fatalf("%s: Go gives false", name)
		}
		scenariotest.Verify(t, fresh, run, "OK", isOK)
		scenariotest.Breaks(t, fresh, run, "NotOK", notOK)
	}
	scenariotest.Verify(t, fresh, (*box).zeroed, "Three", three)
	scenariotest.Breaks(t, fresh, (*box).zeroed, "Zero", zero)
}

// Reading through a nil pointer stops the program, as in Go.
func TestANilCellStops(t *testing.T) {
	scenariotest.PanicWithPrefix(t, scenariotest.One(fresh, (*box).nilRead, "Any", always), "",
		"panic: runtime error: invalid memory address or nil pointer dereference")
}

// A value method through a cell gets what it points to: of the package,
// read exactly, or of another package under the policy.
func TestAValueMethodThroughACell(t *testing.T) {
	six := func(b *box) bool { return !modelcheck.Done("a") || b.n == 6 && b.ok }
	scenariotest.Verify(t, fresh, (*box).methods, "Six", six)
	scenariotest.Breaks(t, fresh, (*box).methods, "Zero", zero)
	scenariotest.PanicWithPrefix(t, scenariotest.One(fresh, (*box).nilMethod, "Any", always), "",
		"panic: runtime error: invalid memory address or nil pointer dereference")
}

// A named result whose address is taken lives in a cell, as a local does: a
// return stores into it, the deferred calls read and set it there, also
// after a panic they stop, and the caller gets what it holds once they
// have run. Each call has a cell of its own.
func TestANamedResultInACell(t *testing.T) {
	scenariotest.Results(t, fresh, func(b *box) int { return b.n }, "AsGo", "Zero", []scenariotest.ResultCase[*box, int]{
		{"set through its address", (*box).callResultAddress, 1, one1, zero},
		{"set by a deferred call", (*box).callResultDeferred, 3, three, zero},
		{"returned bare", (*box).callResultBare, 2, two, zero},
		{"set after a panic", (*box).callResultRecovered, 2, two, zero},
		{"zero each time the call starts", (*box).callResultEach, 1, one1, zero},
	})
}

// Setup's named result lives in a cell too, and the callers get what it
// holds when Setup returns.
func TestSetupReturnsANamedResultInACell(t *testing.T) {
	if b := built(); b == nil || b.n != 1 {
		t.Fatalf("Go gives %+v", b)
	}
	scenariotest.Verify(t, built, (*box).counted, "Two", two)
	scenariotest.Breaks(t, built, (*box).counted, "One", one1)
}

// &x where the check gives x no object of its own is refused.
func TestWhatACellRefuses(t *testing.T) {
	scenariotest.Refusals(t, fresh, "Any", always, []scenariotest.Refusal[*box]{
		{(*box).loopAddress, "&i takes the address of i, a variable of a for loop with no post statement"},
		{(*box).addrAddress, "&a takes the address of a variable or a field"},
		{(*box).elided, "makes a pointer to a value that is no struct inside another literal"},
	})
}
