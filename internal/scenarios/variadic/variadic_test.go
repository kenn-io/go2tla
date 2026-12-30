package variadic

import (
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func three(b *box) bool { return !b.done || b.n == 3 }
func once(b *box) bool  { return !b.done || b.n == 1 }
func two(b *box) bool   { return !b.done || b.n == 2 }
func isOK(b *box) bool  { return !b.done || b.ok }

// goGives runs a fixture in Go and requires the n and ok the model is held
// to.
func goGives(t *testing.T, run func(*box), n int, ok bool) {
	t.Helper()
	b := fresh()
	run(b)
	if b.n != n || b.ok != ok {
		t.Fatalf("Go gives n %d, ok %v", b.n, b.ok)
	}
}

// The arguments past the fixed ones are a new slice, nil where there are
// none, and a slice passed with ... is the caller's own.
func TestVariadicArguments(t *testing.T) {
	goGives(t, (*box).some, 3, false)
	goGives(t, (*box).none, 1, false)
	goGives(t, (*box).spread, 0, true)
	goGives(t, (*box).listed, 0, false)
	scenariotest.Verify(t, fresh, (*box).some, "Three", three)
	scenariotest.Breaks(t, fresh, (*box).none, "Three", three)
	scenariotest.Verify(t, fresh, (*box).none, "Once", once)
	scenariotest.Verify(t, fresh, (*box).spread, "OK", isOK)
	scenariotest.Breaks(t, fresh, (*box).listed, "OK", isOK)
}

func isXY(p *pairs) bool   { return !p.done || p.text == "xy" }
func isYX(p *pairs) bool   { return !p.done || p.text == "yx" }
func isAB(p *pairs) bool   { return !p.done || p.text == "ab" }
func wasNil(p *pairs) bool { return !p.done || p.ok }

// The packed arguments keep their values and order, no arguments are nil,
// and an empty slice passed with ... is not nil.
func TestPackedArgumentsKeepValueAndOrder(t *testing.T) {
	p := freshPairs()
	p.ordered()
	if p.text != "xy" {
		t.Fatalf("Go gives %q", p.text)
	}
	scenariotest.Verify(t, freshPairs, (*pairs).ordered, "XY", isXY)
	scenariotest.Breaks(t, freshPairs, (*pairs).ordered, "YX", isYX)
	p = freshPairs()
	p.empty()
	q := freshPairs()
	q.emptySpread()
	if !p.ok || q.ok {
		t.Fatalf("Go gives nil %v and %v", p.ok, q.ok)
	}
	scenariotest.Verify(t, freshPairs, (*pairs).empty, "Nil", wasNil)
	scenariotest.Breaks(t, freshPairs, (*pairs).emptySpread, "Nil", wasNil)
}

// The several results of another call are packed as that many arguments
// are: those past the fixed parameters go in the new slice, in order.
func TestAnotherCallsResultsArePacked(t *testing.T) {
	p := freshPairs()
	p.fromPair()
	if p.text != "ab" {
		t.Fatalf("Go gives %q", p.text)
	}
	goGives(t, (*box).pastFirst, 2, false)
	scenariotest.Verify(t, freshPairs, (*pairs).fromPair, "AB", isAB)
	scenariotest.Breaks(t, freshPairs, (*pairs).ordered, "AB", isAB)
	scenariotest.Verify(t, fresh, (*box).pastFirst, "Two", two)
	scenariotest.Breaks(t, fresh, (*box).none, "Two", two)
}
