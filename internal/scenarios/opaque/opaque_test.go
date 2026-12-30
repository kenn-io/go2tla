package opaque

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

type actors = map[string]func(*registry)

func check(a actors, name string, rule func(*registry) bool) modelcheck.Scenario[*registry] {
	return modelcheck.Scenario[*registry]{Setup: fresh, Actors: a, Rules: map[string]func(*registry) bool{name: rule}}
}

func oneWins(r *registry) bool { return !modelcheck.Done("a") || !modelcheck.Done("b") || r.won == 1 }
func bothWin(r *registry) bool { return !modelcheck.Done("a") || !modelcheck.Done("b") || r.won == 2 }
func toldTaken(r *registry) bool {
	return !modelcheck.Done("a") || !modelcheck.Done("b") || r.text == "taken"
}

// A value held whole keys a map: two callers that claim one ID, written
// two ways, leave one winner, and the loser gets the package's sentinel
// error with its text. Two IDs both win.
func TestAnOpaqueValueKeysAMap(t *testing.T) {
	same := actors{"a": (*registry).claimOne, "b": (*registry).claimOneAgain}
	check(same, "OneWins", oneWins).Verify(t, "")
	check(same, "Told", toldTaken).Verify(t, "")
	check(same, "BothWin", bothWin).ExpectViolation(t, "", "BothWin")
	apart := actors{"a": (*registry).claimOne, "b": (*registry).claimTwo}
	check(apart, "BothWin", bothWin).Verify(t, "")
	check(apart, "OneWins", oneWins).ExpectViolation(t, "", "OneWins")
}

func compared(r *registry) bool { return !modelcheck.Done("a") || r.same && r.n == 417 }
func wrong(r *registry) bool    { return !modelcheck.Done("a") || r.n == 427 }

// Values held whole compare as Go compares them, package variables read as
// their first value, and len, min and max give Go's numbers.
func TestComparisonsAndBuiltins(t *testing.T) {
	r := fresh()
	r.compare()
	if !r.same || r.n != 417 {
		t.Fatalf("Go gives %v and %d, and the fixture is written for true and 417", r.same, r.n)
	}
	check(actors{"a": (*registry).compare}, "Compared", compared).Verify(t, "")
	check(actors{"a": (*registry).compare}, "Wrong", wrong).ExpectViolation(t, "", "Wrong")
}

// What is done inside a value held whole, and a package variable the
// package assigns, are refused.
func TestWhatIsRefused(t *testing.T) {
	for _, test := range []scenariotest.Refusal[*registry]{
		{(*registry).invalidBytes, `"\xff" holds bytes that are not UTF-8`},
		{(*registry).readCounted, "counted is a package variable of type count, which has a method that can change it in place"},
		{(*registry).readMixed, "reads an array only of booleans, integers or strings"},
	} {
		scenariotest.Refused(t, check(actors{"a": test.Run}, "Any", func(r *registry) bool { return true }), test.Want)
	}
}

func readA(r *registry) bool { return !modelcheck.Done("a") || r.text == "a" }
func readB(r *registry) bool { return !modelcheck.Done("a") || r.text == "b" }

// A struct of another package with a field the model reads is held field
// by field, and that field is read.
func TestAFieldOfAnotherPackagesStruct(t *testing.T) {
	check(actors{"a": (*registry).field}, "A", readA).Verify(t, "")
	check(actors{"a": (*registry).field}, "B", readB).ExpectViolation(t, "", "B")
}

func sawTwice(r *registry) bool { return !modelcheck.Done("a") || !modelcheck.Done("b") || r.won == 2 }

// A struct of values held keys a map: one pair written two ways is one key,
// and the second count sees the first. Two pairs are two keys.
func TestAStructKeysAMap(t *testing.T) {
	check(actors{"a": (*registry).countA, "b": (*registry).countAAgain}, "Twice", sawTwice).Verify(t, "")
	check(actors{"a": (*registry).countA, "b": (*registry).countB}, "Twice", sawTwice).ExpectViolation(t, "", "Twice")
}

func aliased(r *registry) bool    { return !modelcheck.Done("a") || r.same }
func notAliased(r *registry) bool { return !modelcheck.Done("a") || !r.same }

// A sentinel error of the standard library is itself, and its aliases are
// it: os.ErrNotExist is fs.ErrNotExist, and io.EOF is not
// io.ErrUnexpectedEOF.
func TestStandardSentinels(t *testing.T) {
	r := fresh()
	r.readEOF()
	if !r.same {
		t.Fatal("Go gives false, and the fixture is written for true")
	}
	check(actors{"a": (*registry).readEOF}, "Aliased", aliased).Verify(t, "")
	check(actors{"a": (*registry).readEOF}, "NotAliased", notAliased).ExpectViolation(t, "", "NotAliased")
}

// A pointer to a value of another package that the model does not look
// into is held as an identity: a nil one is nil.
func TestAPointerToAValueHeldWholeIsAnIdentity(t *testing.T) {
	check(actors{"a": (*registry).pointToAddr}, "Same", func(r *registry) bool { return !modelcheck.Done("a") || r.same }).Verify(t, "")
	check(actors{"a": (*registry).pointToAddr}, "Other", func(r *registry) bool { return !modelcheck.Done("a") || !r.same }).ExpectViolation(t, "", "Other")
}

// Text outside ASCII, as a message with an accent, is read.
func TestTextOutsideASCII(t *testing.T) {
	r := &registry{}
	r.accentedFormat()
	if r.text != "é 1" {
		t.Fatalf("Go gives %q", r.text)
	}
	check(actors{"a": (*registry).accentedFormat}, "Accented", func(r *registry) bool { return !modelcheck.Done("a") || r.text == "é 1" }).Verify(t, "")
	check(actors{"a": (*registry).accentedFormat}, "Plain", func(r *registry) bool { return !modelcheck.Done("a") || r.text == "e 1" }).ExpectViolation(t, "", "Plain")
}

// A package variable declared with one result of a call of the package,
// paired, _ = pair2(), holds what the call gave: Go initializes it before
// any code runs.
func TestAVariableDeclaredWithACallHoldsItsResult(t *testing.T) {
	r := fresh()
	r.readPaired()
	if r.n != 1 {
		t.Fatalf("Go gives %d", r.n)
	}
	scenariotest.Verify(t, fresh, (*registry).readPaired, "Paired", func(r *registry) bool { return !modelcheck.Done("a") || r.n == 1 })
	scenariotest.Breaks(t, fresh, (*registry).readPaired, "Paired", func(r *registry) bool { return !modelcheck.Done("a") || r.n == 2 })
}

// A package variable an init function sets holds what init left: config.n
// is 7 and chosen 4, not the 3 it is declared with.
func TestAVariableInitSetsHoldsWhatInitLeft(t *testing.T) {
	r, c := fresh(), fresh()
	r.readConfig()
	c.readChosen()
	if r.n != 7 || c.n != 4 {
		t.Fatalf("Go gives %d and %d", r.n, c.n)
	}
	scenariotest.Verify(t, fresh, (*registry).readConfig, "Seven", func(r *registry) bool { return !modelcheck.Done("a") || r.n == 7 })
	scenariotest.Verify(t, fresh, (*registry).readChosen, "Four", func(r *registry) bool { return !modelcheck.Done("a") || r.n == 4 })
	scenariotest.Breaks(t, fresh, (*registry).readChosen, "Declared", func(r *registry) bool { return !modelcheck.Done("a") || r.n == 3 })
}
