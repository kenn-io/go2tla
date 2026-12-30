package atomicvalues

import (
	"fmt"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func two(a, b func(*box), name string, rule func(*box) bool) modelcheck.Scenario[*box] {
	return modelcheck.Scenario[*box]{Setup: fresh, Actors: map[string]func(*box){"a": a, "b": b}, Rules: map[string]func(*box) bool{name: rule}}
}

// An atomic's Store passed as a func sets the atomic where the func is
// called.
func TestAnAtomicsMethodPassedAsAFuncRuns(t *testing.T) {
	scenariotest.Verify(t, fresh, (*box).report, "Seen", func(b *box) bool { return !modelcheck.Done("a") || b.seen })
	scenariotest.Breaks(t, fresh, (*box).report, "NotSeen", func(b *box) bool { return !modelcheck.Done("a") || !b.seen })
}

// A Load and a Store through funcs are two steps: two callers that each
// load and store one more lose an update, unless a lock holds both.
func TestALoadAndAStoreThroughFuncsAreTwoSteps(t *testing.T) {
	both := func(b *box) bool {
		return !modelcheck.Done("a") || !modelcheck.Done("b") || b.a == 2 || b.b == 2
	}
	two((*box).bumpA, (*box).bumpB, "Both", both).ExpectViolation(t, "", "Both")
	two((*box).bumpLockedA, (*box).bumpLockedB, "Both", both).Verify(t, "")
}

// The model holds what Go holds after a Store and a Load through funcs.
func TestAtomicFuncsAgreeWithGo(t *testing.T) {
	scenariotest.AsGo(t, fresh, map[string]func(*box){
		"Store then Load through funcs": func(b *box) {
			set := b.reporting.Store
			get := b.reporting.Load
			set(true)
			b.seen = get()
		},
		"Add, Swap and CompareAndSwap through funcs": func(b *box) {
			add := b.count.Add
			swap := b.count.Swap
			cas := b.count.CompareAndSwap
			b.a = add(3)
			b.b = swap(7)
			b.swapped = cas(5, 1) || !cas(7, 9)
			b.got = b.count.Load()
		},
		"Store and Load of an atomic.Pointer through funcs": (*box).publish,
	}, func(b *box) string {
		return fmt.Sprintf(`Box["seen"] = %s /\ Box["a"] = %d /\ Box["b"] = %d /\ Box["swapped"] = %s /\ Box["got"] = %d`,
			scenariotest.Bool(b.seen), b.a, b.b, scenariotest.Bool(b.swapped), b.got)
	})
}

// An atomic.Pointer's Store and Load through funcs keep what was stored.
func TestAnAtomicPointersMethodsPassedAsFuncsRun(t *testing.T) {
	scenariotest.Verify(t, fresh, (*box).publish, "Seen", func(b *box) bool { return !modelcheck.Done("a") || b.seen })
	scenariotest.Breaks(t, fresh, (*box).publish, "NotSeen", func(b *box) bool { return !modelcheck.Done("a") || !b.seen })
}

// A method value on a nil pointer to an atomic stops the program where it
// is called, and one on a pointer that is set runs.
func TestAnAtomicsMethodValueOnANilPointerStopsTheProgram(t *testing.T) {
	scenariotest.PanicContaining(t, scenariotest.One(fresh, (*box).storeNil, "Any", func(b *box) bool { return true }), "",
		"panic: runtime error: invalid memory address or nil pointer dereference")
	scenariotest.Verify(t, fresh, (*box).storeThrough, "Seen", func(b *box) bool { return !modelcheck.Done("a") || b.seen })
}

// A direct call inside parentheses keeps no method value, so the atomic
// stays in its object's record, where a contract reads it.
func TestAParenthesizedDirectCallKeepsTheFieldInItsRecord(t *testing.T) {
	check := modelcheck.Scenario[*box]{Setup: fresh, Actors: map[string]func(*box){"a": (*box).bumpDirect}}
	contract := scenariotest.Contract(t, "Direct", "EXTENDS GoData, Integers\nBumped == GoDone(\"a\") => goHeap[goRoot][\"direct\"] = 1\n", "INVARIANT Bumped")
	check.Verify(t, contract)
}

// A method value of a mutex, one of an atomic an embedded field promotes,
// and one of a local atomic, are refused.
func TestOtherMethodValuesAreRefused(t *testing.T) {
	scenariotest.Refusals(t, fresh, "Any", func(*box) bool { return true }, []scenariotest.Refusal[*box]{
		{(*box).keepUnlock, "b.mu.Unlock is a method value that takes the address of what it is made on"},
		{(*box).storeEmbedded, "b.wrapped.Store is a method value reached through an embedded field"},
		{(*box).storeLocal, "local.Store is a method value that takes the address of what it is made on"},
	})
}
