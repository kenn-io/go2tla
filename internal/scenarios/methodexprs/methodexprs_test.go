package methodexprs

import (
	"net/netip"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func both(setup func() *box, run func(*box)) modelcheck.Scenario[*box] {
	return modelcheck.Scenario[*box]{
		Setup:  setup,
		Actors: map[string]func(*box){"a": run, "b": run},
		Rules: map[string]func(*box) bool{"Two": func(b *box) bool {
			return !modelcheck.Done("a") || !modelcheck.Done("b") || b.n == 2
		}},
	}
}

// The rules read only their parameter and constants, so each value has its
// own: a rule that the method's result gives, and one off by one.
func is23(b *box) bool { return !modelcheck.Done("a") || b.n == 23 }
func is22(b *box) bool { return !modelcheck.Done("a") || b.n == 22 }
func is11(b *box) bool { return !modelcheck.Done("a") || b.n == 11 }
func is10(b *box) bool { return !modelcheck.Done("a") || b.n == 10 }
func is7(b *box) bool  { return !modelcheck.Done("a") || b.n == 7 }
func is6(b *box) bool  { return !modelcheck.Done("a") || b.n == 6 }
func is5(b *box) bool  { return !modelcheck.Done("a") || b.n == 5 }
func is4(b *box) bool  { return !modelcheck.Done("a") || b.n == 4 && b.ok }
func is3(b *box) bool  { return !modelcheck.Done("a") || b.n == 3 }

// A method expression called directly or through a value runs the method
// on its first argument: two callers that take the lock in it count two,
// and the same calls of a method without the lock lose an update.
func TestAMethodExpressionRunsTheMethod(t *testing.T) {
	for name, test := range map[string]struct {
		setup, control func() *box
		run, racy      func(*box)
	}{
		"called directly": {fresh, fresh, (*box).direct, (*box).directRacy},
		"kept in a field": {withApply, withRacy, (*box).throughField, (*box).throughField},
		"kept in a local": {fresh, fresh, (*box).throughLocal, (*box).throughLocalRacy},
	} {
		t.Run(name, func(t *testing.T) {
			both(test.setup, test.run).Verify(t, "")
			both(test.control, test.racy).ExpectViolation(t, "", "Two")
		})
	}
}

// A value receiver gets a copy, through the value or the pointer type; a
// pointer receiver changes what its pointer points to; the arguments after
// the receiver and the results are the method's; a method an embedded
// field brings along runs on that field; and a deferred call runs at
// return.
func TestAMethodExpressionPassesItsReceiverFirst(t *testing.T) {
	for name, test := range map[string]struct {
		run        func(*box)
		gives, off func(*box) bool
	}{
		"value and pointer types": {(*box).sums, is23, is22},
		"a pointer receiver":      {(*box).grows, is6, is5},
		"two results":             {(*box).pair, is4, is3},
		"promoted, called":        {(*box).promotedCall, is7, is6},
		"deferred":                {(*box).deferred, is11, is10},
	} {
		t.Run(name, func(t *testing.T) {
			scenariotest.Verify(t, fresh, test.run, "Gives", test.gives)
			scenariotest.Breaks(t, fresh, test.run, "Off", test.off)
		})
	}
}

// A method expression of the package given to slices.SortFunc is the
// comparison the sort runs.
func TestAMethodExpressionSorts(t *testing.T) {
	sorted := func(b *box) bool { return !b.done || b.ok }
	scenariotest.Verify(t, withApply, (*box).sorted, "Sorted", sorted)
	scenariotest.Breaks(t, withApply, (*box).reversed, "Sorted", sorted)
}

// A method of another package through its type follows the outside call
// policy, as a call on a value does, and a stub stands in for it, held in
// a value or called directly.
func TestAnOutsideMethodExpressionFollowsThePolicy(t *testing.T) {
	never := func(b *box) bool { return !b.done || !b.ok }
	scenariotest.Breaks(t, withApply, (*box).valid, "Never", never)
	stubbed := scenariotest.One(withApply, (*box).valid, "Never", never)
	stubbed.Stubs = map[string]any{"netip.Addr.IsValid": func(netip.Addr) bool { return false }}
	stubbed.Verify(t, "")
}

// A method expression kept as a value is refused, naming it, where the
// method does not take its first argument as it is: one an embedded field
// brings along, a value method through the pointer type, and one of a
// generic type.
func TestWhatAMethodExpressionValueRefuses(t *testing.T) {
	scenariotest.Refusals(t, fresh, "Any", func(*box) bool { return true }, []scenariotest.Refusal[*box]{
		{(*box).promoted, "outer.get is a method expression of a method an embedded field brings along"},
		{(*box).throughPointer, "(*tally).sum is a method expression through a pointer of a method with a value receiver"},
		{(*box).generic, "list[int].size is a method expression of a generic type"},
		{(*box).interfaceValue, "shower.show is a method expression of a method of an interface"},
		{(*box).throughInterface, "shower.show calls a method of an interface through its type"},
	})
}

// A method of another package given to a sort runs as a direct call of it
// does, through the outside call policy: the policy answers each
// comparison either way, so the sort takes every order, and the zero
// address does not always stay second, as it does not in Go.
func TestAnOutsideComparatorTakesEveryOrder(t *testing.T) {
	b := withAddrs()
	b.sortedOutside()
	if b.ok {
		t.Fatal("Go leaves the zero address second")
	}
	staysSecond := func(b *box) bool { return !b.done || b.ok }
	scenariotest.Breaks(t, withAddrs, (*box).sortedOutside, "Stays", staysSecond)
}
