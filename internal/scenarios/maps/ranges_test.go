package maps

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func twoKeys() *roster { return &roster{byKey: map[string]int{"a": 3, "b": 4}} }

func ranging(run func(*roster)) go2tla.Scenario[*roster] {
	return scenariotest.Actor(twoKeys, run)
}

// ended writes a contract with one rule that holds once the caller A has
// returned.
func ended(t *testing.T, name, rule string) string {
	t.Helper()
	return scenariotest.Contract(t, name, "EXTENDS GoData, Integers\nRoster == goHeap[goRoot]\n"+name+" == GoDone(\"A\") => "+rule+"\n", "INVARIANT "+name)
}

// Go does not say in which order a loop over a map produces the keys. The
// search takes every order: a rule that names one key as always first
// fails, for each of the two keys, and the rule that allows both passes.
func TestRangeOverAMapTakesEveryOrder(t *testing.T) {
	r := twoKeys()
	r.firstKey()
	if r.first != "a" && r.first != "b" {
		t.Fatalf("Go produced %q first, and the fixture has the keys a and b", r.first)
	}
	check := ranging((*roster).firstKey)
	scenariotest.WithContract(check, ended(t, "AFirst", `Roster["first"] = "a"`)).ExpectViolation(t, "AFirst")
	scenariotest.WithContract(check, ended(t, "BFirst", `Roster["first"] = "b"`)).ExpectViolation(t, "BFirst")
	scenariotest.WithContract(check, ended(t, "Either", `Roster["first"] \in {"a", "b"}`)).Verify(t)
	// Each key is produced once, with its value, in every order.
	scenariotest.WithContract(ranging((*roster).sumValues), ended(t, "Sum", `Roster["n"] = 7`)).Verify(t)
	scenariotest.WithContract(ranging((*roster).sumValues), ended(t, "Less", `Roster["n"] = 3`)).ExpectViolation(t, "Less")
}

// A key deleted before the loop reaches it is not produced, as the Go
// specification says. The body deletes the other key, so the loop has one
// turn in every order.
func TestAKeyDeletedBeforeItIsReachedIsNotProduced(t *testing.T) {
	r, c := twoKeys(), twoKeys()
	r.dropOther()
	c.countKeys()
	if r.n != 1 || c.n != 2 {
		t.Fatalf("Go counts %d and %d turns, and the fixture is written for 1 and 2", r.n, c.n)
	}
	one := ended(t, "One", `Roster["n"] = 1`)
	scenariotest.WithContract(ranging((*roster).dropOther), one).Verify(t)
	// Control: without the delete the loop has two turns.
	scenariotest.WithContract(ranging((*roster).countKeys), one).ExpectViolation(t, "One")
	scenariotest.WithContract(ranging((*roster).countKeys), ended(t, "Two", `Roster["n"] = 2`)).Verify(t)
}

// Go may produce an entry created during the loop or skip it. The model
// does not guess: the check ends without a verdict and names the loop.
func TestAnEntryCreatedDuringARangeEndsTheCheckUnfinished(t *testing.T) {
	anything := ended(t, "Holds", "TRUE")
	scenariotest.UnfinishedBecause(t, scenariotest.WithContract(ranging((*roster).addWhileRanging), anything),
		"an entry was created in the map while the loop ranged over it", "ranges.go:52:2")
	// Control: a store under a key the map holds creates nothing, and an
	// entry created before the loop starts is one of its keys.
	scenariotest.WithContract(ranging((*roster).changeWhileRanging), ended(t, "Two", `Roster["n"] = 2`)).Verify(t)
	scenariotest.WithContract(ranging((*roster).addThenRange), ended(t, "Three", `Roster["n"] = 3`)).Verify(t)
	// A loop left by break has had one turn, and does not watch the map
	// any more: one turn, and three in the loop after the new entry.
	four := ended(t, "Four", `Roster["n"] = 4`)
	scenariotest.WithContract(ranging((*roster).breakOut), four).Verify(t)
	// Control: without the break the first loop has both its turns.
	scenariotest.WithContract(ranging((*roster).stayIn), four).ExpectViolation(t, "Four")
}

// The orders of a loop meet again where the body does the same for every
// key: after any five of ten keys the count is five. So a loop over ten
// keys under one hold of the lock is checked, where its 3,628,800 orders
// one by one would not end.
func TestOrdersThatMeetAreOneState(t *testing.T) {
	ten := func() *roster {
		return &roster{byKey: map[string]int{"a": 1, "b": 1, "c": 1, "d": 1, "e": 1, "f": 1, "g": 1, "h": 1, "i": 1, "j": 1}}
	}
	check := go2tla.Scenario[*roster]{Setup: ten, Actors: map[string]func(*roster){"A": (*roster).countLocked, "B": (*roster).countLocked}}
	counted := func(n string) string {
		return scenariotest.Contract(t, "Counted", "EXTENDS GoData, Integers\nCounted == GoDone(\"A\") /\\ GoDone(\"B\") => goHeap[goRoot][\"n\"] = "+n+"\n", "INVARIANT Counted")
	}
	scenariotest.WithContract(check, counted("20")).Verify(t)
	// Control: the count is read.
	scenariotest.WithContract(check, counted("19")).ExpectViolation(t, "Counted")
}

func TestTheModelOfARangeStoresWhatGoStores(t *testing.T) {
	scenariotest.Stores42(t, fresh, func(b *box) int { return b.out }, []scenariotest.StoreCase[*box]{
		{"a loop over a number", (*box).overANumber, (*box).overANumberControl},
		{"a number read once", (*box).numberReadOnce, (*box).numberReadOnceControl},
		{"a loop variable of the turn's own", (*box).variableOfItsOwn, (*box).variableOfItsOwnControl},
		{"a nil map and a number below 1", (*box).noTurns, (*box).noTurnsControl},
	})
}
