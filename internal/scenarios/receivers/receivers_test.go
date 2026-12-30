package receivers

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func twoHeld(b *box) bool  { return !modelcheck.Done("a") || b.n == 2 }
func second(b *box) bool   { return !modelcheck.Done("a") || b.n == 1 }
func bumped(b *box) bool   { return !modelcheck.Done("a") || b.n == 11 }
func anything(b *box) bool { return true }

// A method with a pointer receiver called on a field, an element or a
// local changes that place, as in Go. Each rule holds where Go ends as the
// fixture says, and fails on a control that Go ends otherwise.
func TestAPointerMethodOnAnAddressableValueReadsAsGo(t *testing.T) {
	scenariotest.RulesAsGo(t, fresh, "Gives", map[string]scenariotest.RuleCase[*box]{
		"a field, under its own lock":    {(*box).field, (*box).fieldControl, twoHeld, func(b *box) bool { return b.n == 2 }},
		"an element of a slice":          {(*box).element, (*box).elementControl, second, func(b *box) bool { return b.n == 1 }},
		"a local, through two calls":     {(*box).local, (*box).localControl, twoHeld, func(b *box) bool { return b.n == 2 }},
		"a local whose address is taken": {(*box).escaped, (*box).escapedControl, bumped, func(b *box) bool { return b.n == 11 }},
	})
}

// Two callers that take a field's lock through its method exclude each
// other: the lock is the field's own, not a copy.
func TestTwoCallersShareTheFieldTheyCallOn(t *testing.T) {
	both := modelcheck.Scenario[*box]{
		Setup:  fresh,
		Actors: map[string]func(*box){"a": (*box).fieldControl, "b": (*box).fieldControl},
		Rules:  map[string]func(*box) bool{"Two": func(b *box) bool { return !modelcheck.Done("a") || !modelcheck.Done("b") || b.gate.held == 2 }},
	}
	both.Verify(t, "")
	two := both.Rules
	both.Rules = map[string]func(*box) bool{"One": func(b *box) bool { return !modelcheck.Done("a") || !modelcheck.Done("b") || b.gate.held == 1 }}
	both.ExpectViolation(t, "", "One")

	// Control: without the lock, the two callers can both read 0 across
	// acquire's synchronization point, and one update is lost.
	modelcheck.Scenario[*box]{
		Setup:  fresh,
		Actors: map[string]func(*box){"a": (*box).fieldUnlocked, "b": (*box).fieldUnlocked},
		Rules:  two,
	}.ExpectViolation(t, "", "Two")
}

// A method that keeps its receiver needs a pointer the check does not
// make, a deferred call is read only as receive reads it, and a lock in an
// element is refused as any sync operation on one is. Each names the call.
func TestWhatPointerMethodsOnValuesRefuse(t *testing.T) {
	scenariotest.Refusals(t, fresh, "Any", anything, []scenariotest.Refusal[*box]{
		{(*box).stored, "c.keep calls a method with a pointer receiver on a value"},
		{(*box).deferred, "c.bump calls a method with a pointer receiver on a value"},
		{(*box).elementLock, "is on a value in an element of a slice"},
	})
}
