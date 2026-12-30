package sharedvars

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func counted(b *box) bool { return !modelcheck.Done("a") || !modelcheck.Done("b") || b.n == 2 }

// A package variable the package assigns is one value every caller
// shares: two callers that count under a package-level lock both count,
// and two that read before they lock lose one. A map in a package-level
// struct with its lock is shared the same way.
func TestAPackageVariableIsShared(t *testing.T) {
	scenariotest.Pair(fresh, (*box).bump, "Counted", counted).Verify(t, "")
	scenariotest.Pair(fresh, (*box).bumpRacy, "Counted", counted).ExpectViolation(t, "", "Counted")
	scenariotest.Pair(fresh, (*box).admit, "Counted", counted).Verify(t, "")
	scenariotest.Pair(fresh, (*box).admitRacy, "Counted", counted).ExpectViolation(t, "", "Counted")
}

func firstSees(b *box) bool { return !b.seen }

// A package variable starts at the value it is declared with, so the
// second caller sees what the first set.
func TestItStartsAtItsDeclaredValue(t *testing.T) {
	one := scenariotest.One(fresh, (*box).start, "First", firstSees)
	one.Verify(t, "")
	scenariotest.Pair(fresh, (*box).start, "First", firstSees).ExpectViolation(t, "", "First")
}

// An assignment the scenario's own code makes, and what the package cannot
// keep in a table, are refused.
func TestWhatIsRefused(t *testing.T) {
	for _, test := range []scenariotest.Refusal[*box]{
		{(*box).readListed, "listed is a package variable whose first value"},
		{(*box).readLimitsByName, "limitsByName is a package variable whose value at sharedvars.go"},
		{(*box).readLimits, "limits is a package variable whose element at sharedvars.go"},
		{func(b *box) { count = 3 }, "count is a package variable, which a scenario check reads but does not assign"},
		{(*box).pointed, "&count takes the address of a variable or a field"},
	} {
		scenariotest.Refused(t, modelcheck.Scenario[*box]{Setup: fresh, Actors: map[string]func(*box){"a": test.Run}}, test.Want)
	}
}

// A contract reads a package variable from the object it lives in: two
// callers that each add one to an atomic leave two.
func TestAContractReadsIt(t *testing.T) {
	hit := func(n string) string {
		return scenariotest.Contract(t, "Hits", "EXTENDS GoData, Integers\nHits == GoDone(\"a\") /\\ GoDone(\"b\") => goHeap[\"var &hits\"][\"v\"] = "+n+"\n", "INVARIANT Hits")
	}
	check := modelcheck.Scenario[*box]{Setup: fresh, Actors: map[string]func(*box){"a": (*box).hit, "b": (*box).hit}}
	check.Verify(t, hit("2"))
	check.ExpectViolation(t, hit("1"), "Hits")
}

func noted(b *box) bool    { return !modelcheck.Done("a") || b.seen && b.n == 1 }
func notNoted(b *box) bool { return !modelcheck.Done("a") || !b.seen }

// A map declared with make starts empty, and a lock written as a literal
// is a lock.
func TestAMapOfItsOwnStartsEmpty(t *testing.T) {
	scenariotest.Verify(t, fresh, (*box).note, "Rule", noted)
	scenariotest.Breaks(t, fresh, (*box).note, "Rule", notNoted)
}

func measured(b *box) bool    { return !modelcheck.Done("a") || b.n == 4 }
func notMeasured(b *box) bool { return !modelcheck.Done("a") || b.n != 4 }

// A table that reads only a constant of a variable the package changes, as
// len of an array, is read.
func TestATableOfAConstant(t *testing.T) {
	scenariotest.Verify(t, fresh, (*box).readSizes, "Rule", measured)
	scenariotest.Breaks(t, fresh, (*box).readSizes, "Rule", notMeasured)
}

func waitedFor(b *box) bool    { return !modelcheck.Done("a") || b.n == 7 }
func notWaitedFor(b *box) bool { return !modelcheck.Done("a") || b.n != 7 }

// A WaitGroup in a package variable, written as a literal, waits.
func TestAWaitGroupLiteral(t *testing.T) {
	scenariotest.Verify(t, fresh, (*box).waited, "Rule", waitedFor)
	scenariotest.Breaks(t, fresh, (*box).waited, "Rule", notWaitedFor)
}

func three(b *box) bool    { return !modelcheck.Done("a") || b.n == 3 }
func notThree(b *box) bool { return !modelcheck.Done("a") || b.n != 3 }

// A struct of another package written as a literal reads as declared.
func TestAStructOfAnotherPackage(t *testing.T) {
	scenariotest.Verify(t, fresh, (*box).readOrigin, "Rule", three)
	scenariotest.Breaks(t, fresh, (*box).readOrigin, "Rule", notThree)
}

func stillZero(b *box) bool { return !modelcheck.Done("a") || b.seen }

// A time.Time declared zero, written as time.Time{}, or held in a struct
// literal as one, is the zero time, so IsZero holds before anything sets
// it, and may not after.
func TestAZeroTime(t *testing.T) {
	scenariotest.Verify(t, fresh, (*box).unseen, "Zero", stillZero)
	scenariotest.Breaks(t, fresh, (*box).seenAfterTouch, "Zero", stillZero)
}

// A zero time nothing assigns, written as time.Time{}, is the zero time.
func TestAZeroTimeNothingAssigns(t *testing.T) {
	scenariotest.Verify(t, fresh, (*box).readEpoch, "Zero", stillZero)
	scenariotest.Breaks(t, fresh, (*box).readEpochLater, "Zero", stillZero)
}

// A package variable whose initializer calls the package, as sized's
// make(map[string]int, size()), holds what it gave: an empty map.
func TestAVariableInitializedThroughACall(t *testing.T) {
	b := fresh()
	b.readSized()
	if b.n != 10 {
		t.Fatalf("Go gives %d", b.n)
	}
	// The map is made, so not nil, and holds nothing.
	scenariotest.Verify(t, fresh, (*box).readSized, "Sized", func(b *box) bool { return !modelcheck.Done("a") || b.n == 10 })
	scenariotest.Breaks(t, fresh, (*box).readSized, "Sized", func(b *box) bool { return !modelcheck.Done("a") || b.n == 0 })
}

// A variable init assigns, directly or through a function it calls, holds
// what init left: 2, not the 1 it is declared with.
func TestAVariableInitAssignsHoldsWhatInitLeft(t *testing.T) {
	for _, run := range []func(*box){(*box).readConfigured, (*box).readTuned} {
		b := fresh()
		run(b)
		if b.n != 2 {
			t.Fatalf("Go gives %d", b.n)
		}
		scenariotest.Verify(t, fresh, run, "Init", func(b *box) bool { return !modelcheck.Done("a") || b.n == 2 })
		scenariotest.Breaks(t, fresh, run, "Init", func(b *box) bool { return !modelcheck.Done("a") || b.n == 1 })
	}
}
