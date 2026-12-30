package dispatch

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func sawOne(c *counter) bool { return !modelcheck.Done("a") || c.seen == 1 }
func sawTwo(c *counter) bool { return !modelcheck.Done("a") || c.seen == 2 }

func one(setup func() *counter, name string, rule func(*counter) bool) modelcheck.Scenario[*counter] {
	return scenariotest.One(setup, (*counter).add, name, rule)
}

// A method called on an interface runs the method of the type it holds,
// whichever of the package's types that is, by value or by pointer.
func TestAnInterfaceCallRunsTheMethodOfTheTypeItHolds(t *testing.T) {
	for name, setup := range map[string]func() *counter{"a pointer receiver": withMem, "a value receiver through a pointer": withDoubled} {
		t.Run(name, func(t *testing.T) {
			c := setup()
			c.add()
			if c.seen != 1 {
				t.Fatalf("Go sees %d, and the fixture is written for 1", c.seen)
			}
			one(setup, "SawOne", sawOne).Verify(t, "")
			one(setup, "SawTwo", sawTwo).ExpectViolation(t, "", "SawTwo")
		})
	}
}

// Two callers through an interface lose an update the methods' locks do
// not cover, as Go does: each lock covers one method.
func TestTwoCallersThroughAnInterfaceCanLoseAnUpdate(t *testing.T) {
	both := scenariotest.Pair(withMem, (*counter).add, "BothAdded", bothAdded)
	both.ExpectViolation(t, "", "BothAdded")
}

func bothAdded(c *counter) bool {
	if !modelcheck.Done("a") || !modelcheck.Done("b") {
		return true
	}
	for _, m := range modelcheck.All[*memStore]() {
		if m.n != 2 {
			return false
		}
	}
	return true
}

// A call on a nil interface stops the program, as in Go.
func TestACallOnANilInterfaceStops(t *testing.T) {
	scenariotest.PanicWithPrefix(t, one(withNothing, "SawOne", sawOne), "",
		"panic: runtime error: invalid memory address or nil pointer dereference")
}

// A method of an interface no type of the package implements, given the
// scenario's own value, is refused, and the message says what to do.
func TestAnInterfaceNoTypeImplementsIsRefused(t *testing.T) {
	scenariotest.Refused(t, scenariotest.One(freshOutside, (*outside).read, "Any", func(o *outside) bool { return true }),
		"o.r.Read (Reader.Read) is a method of an interface, and no type of the package implements it: it is given o, a *outside, which reaches values the scenario shares, so the check cannot know what the call changes: add a stub for it, \"Reader.Read\"")
}

// Each type's own method runs: one add leaves 1 in a memStore and 2 in a
// doubled, which keeps twice what it is given.
func TestTheHeldTypesOwnMethodRuns(t *testing.T) {
	one(withMem, "MemOne", memOne).Verify(t, "")
	one(withDoubled, "DoubledTwo", doubledTwo).Verify(t, "")
	one(withDoubled, "MemOne", memOne).ExpectViolation(t, "", "MemOne")
}

func memOne(c *counter) bool {
	if !modelcheck.Done("a") {
		return true
	}
	for _, m := range modelcheck.All[*memStore]() {
		if m.n == 1 {
			return true
		}
	}
	return false
}

func doubledTwo(c *counter) bool {
	if !modelcheck.Done("a") {
		return true
	}
	for _, d := range modelcheck.All[*doubled]() {
		if d.n == 2 {
			return true
		}
	}
	return false
}

// A deferred call on an interface runs on the interface its defer kept.
func TestADeferredInterfaceCallUsesTheInterfaceOfItsDefer(t *testing.T) {
	scenariotest.Verify(t, withMem, (*counter).deferSet, "MemFive", memFive)
}

func memFive(c *counter) bool {
	if !modelcheck.Done("a") {
		return true
	}
	for _, m := range modelcheck.All[*memStore]() {
		if m.n == 5 {
			return true
		}
	}
	return false
}

// A wrapper that forwards to the store it wraps runs, and its own method
// would reach itself only if it wrapped itself.
func TestAWrapperForwardsToTheStoreItWraps(t *testing.T) {
	one(withWrapper, "MemOne", memOne).Verify(t, "")
}

// A method an embedded field brings, and a type of another package, end
// the check: the model does not follow them through an interface.
func TestAMethodTheCheckDoesNotFollowEndsIt(t *testing.T) {
	scenariotest.UnfinishedBecause(t, one(withOuter, "SawOne", sawOne), "", "comes from an embedded field")
}

// An interface held by value, a nil pointer with a value receiver, and a
// nil pointer whose method allows it.
func TestAnInterfaceHoldsAValueOrANilPointer(t *testing.T) {
	get := func(setup func() *holder, name string, rule func(*holder) bool) modelcheck.Scenario[*holder] {
		return scenariotest.One(setup, (*holder).get, name, rule)
	}
	get(heldValue, "Three", gotThree).Verify(t, "")
	get(heldValue, "Seven", gotSeven).ExpectViolation(t, "", "Seven")
	get(nilSafe, "Seven", gotSeven).Verify(t, "")
	scenariotest.PanicWithPrefix(t, get(nilFixed, "Three", gotThree), "",
		"panic: runtime error: invalid memory address or nil pointer dereference")
}

func gotThree(h *holder) bool { return !modelcheck.Done("a") || h.got == 3 }
func gotSeven(h *holder) bool { return !modelcheck.Done("a") || h.got == 7 }

// An interface that holds a type of another package runs no code of it:
// the outside call policy gives any text, so a rule on the text can fail
// either way. One that holds the package's own type runs its method.
func TestAnInterfaceHoldingATypeOfAnotherPackageGivesAnyValue(t *testing.T) {
	scenariotest.Verify(t, heldLocal, (*named).name, "Local", isLocal)
	scenariotest.Breaks(t, heldKind, (*named).name, "Local", isLocal)
	scenariotest.Breaks(t, heldKind, (*named).name, "Empty", isEmpty)
	scenariotest.Breaks(t, heldKind, (*named).name, "Text", hasText)
}

// The text of a month is always the one Go gives, which no sample stands for.
func TestAnInterfaceHoldingAMonthGivesATextTheCheckDoesNotKnow(t *testing.T) {
	for name, rule := range map[string]func(*named) bool{"Empty": isEmpty, "Text": hasText} {
		scenariotest.UnfinishedBecause(t, scenariotest.One(heldMonth, (*named).name, name, rule), "", "reads Namer.String at dispatch.go")
	}
}

func isLocal(n *named) bool { return !modelcheck.Done("a") || n.got == "local" }
func isEmpty(n *named) bool { return !modelcheck.Done("a") || n.got == "" }
func hasText(n *named) bool { return !modelcheck.Done("a") || n.got != "" }

// A method the check cannot read, such as clockStore's Set, which calls
// time.After, does not keep the fakes beside it from running. Where the
// interface holds a clockStore, the check ends there and names the call.
func TestAMethodTheCheckCannotReadEndsTheCheckWhereItRuns(t *testing.T) {
	one(withMem, "SawOne", sawOne).Verify(t, "")
	scenariotest.UnfinishedBecause(t, one(withClock, "SawOne", sawOne), "",
		"the interface holds a *dispatch.clockStore, whose Set the check cannot read", "time.After is outside the package the check reads")
}

// What the check does not read in the call itself, such as an argument,
// is refused, though each method of the interface would end the check
// instead.
func TestAnArgumentTheCheckCannotReadIsRefused(t *testing.T) {
	check := scenariotest.One(withCapped, (*capped).set, "Any", func(c *capped) bool { return true })
	scenariotest.Refused(t, check,
		"does not read the built-in cap of a []int yet")
}

func gotZero(s *sized) bool { return !modelcheck.Done("a") || s.got == 0 }
func gotNine(s *sized) bool { return !modelcheck.Done("a") || s.got == 9 }

// A method taken back leaves nothing behind: the fake's result is its own
// zero, though the production method read first had a text of that name.
func TestAMethodTakenBackLeavesNoSlots(t *testing.T) {
	s := withFake()
	s.size()
	if s.got != 0 {
		t.Fatalf("Go gives %d, and the fixture is written for 0", s.got)
	}
	scenariotest.Verify(t, withFake, (*sized).size, "Zero", gotZero)
	scenariotest.Breaks(t, withFake, (*sized).size, "Nine", gotNine)
}
