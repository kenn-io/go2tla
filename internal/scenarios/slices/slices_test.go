package slices

import (
	"strconv"
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func fresh() *box { return &box{} }

func TestTheModelOfASliceStoresWhatGoStores(t *testing.T) {
	scenariotest.Stores42(t, fresh, func(b *box) int { return b.out }, []scenariotest.StoreCase[*box]{
		{"append to a nil slice", (*box).appendToNil, (*box).appendToNilControl},
		{"a slice as it is written", (*box).literal, (*box).literalControl},
		{"a slice from make", (*box).made, (*box).madeControl},
		{"a loop over a slice", (*box).ranged, (*box).rangedControl},
		{"two slices of one array", (*box).sharedArray, (*box).sharedArrayControl},
		{"a loop that reads its slice once", (*box).rangeReadsOnce, (*box).rangeReadsOnceControl},
		{"append with nothing to add", (*box).appendNothing, (*box).appendNothingControl},
		{"append of another slice's elements", (*box).appendAll, (*box).appendAllControl},
		{"slices in a field, of structs and in a map", (*box).kept, (*box).keptControl},
		{"nil, empty, and pointers kept in a slice", (*box).compared, (*box).comparedControl},
	})
}

// What stops a Go program on a slice stops the model, with Go's message,
// which has the index and the length in it.
func TestWhatStopsAGoProgramOnASliceStopsTheModel(t *testing.T) {
	for name, run := range map[string]func(*box){
		"an index past the end":                 (*box).pastTheEnd,
		"an index below zero":                   (*box).belowZero,
		"an index into a nil slice":             (*box).intoNil,
		"make with a length below zero":         (*box).makeBelowZero,
		"make with a length above its capacity": (*box).makeAboveCapacity,
	} {
		t.Run(name, func(t *testing.T) {
			want := scenariotest.GoPanic(t, fresh(), run) + " at slices.go:"
			scenariotest.PanicWithPrefix(t, scenariotest.WithContract(scenariotest.Actor(fresh, run), scenariotest.Stored(t, 42)), want)
		})
	}
}

// each requires a statement to have every one of the results, and no other:
// a rule that excludes any one of them fails, and the rule that allows them
// all passes. Go's own result is one of them.
func each(t *testing.T, run func(*box), results ...int) {
	t.Helper()
	own := scenariotest.Run(t, fresh, run).out
	rule := func(name, body string) string {
		return scenariotest.Contract(t, name, "EXTENDS GoData, Integers\nOut == goHeap[goRoot][\"out\"]\n"+name+" == GoDone(\"A\") => "+body+"\n", "INVARIANT "+name)
	}
	var all []string
	gos := false
	for _, result := range results {
		gos = gos || own == result
		all = append(all, strconv.Itoa(result))
		scenariotest.WithContract(scenariotest.Actor(fresh, run), rule("Never", "Out # "+strconv.Itoa(result))).ExpectViolation(t, "Never")
	}
	if !gos {
		t.Fatalf("Go stores %d, and the fixture is written for one of %v", own, results)
	}
	scenariotest.WithContract(scenariotest.Actor(fresh, run), rule("Among", "Out \\in {"+strings.Join(all, ", ")+"}")).Verify(t)
}

// Go does not say how much room append leaves when it moves a slice to a
// new array, so a later append may write into that array or move again. The
// model takes both: the element is the 2 of the first append or the 3 of
// the second.
func TestAppendWithACapacityGoLeavesOpenTakesBoth(t *testing.T) {
	each(t, (*box).openCapacity, 2, 3)
}

// An element read beside an append that writes it is read after the
// append, as gc reads it.
func TestAReadBesideAnAppendIsReadAfterIt(t *testing.T) {
	each(t, (*box).readBesideAnAppend, 4)
}

// A loop over a map takes every order, and an append in it keeps the order:
// each order is a state of its own. Three keys are six orders. Seven are
// 5,040, more than one step may be in, and the check ends without a verdict.
func TestAStepWithTooManyOutcomesEndsTheCheckUnfinished(t *testing.T) {
	keyed := func(n int, run ...func(*box)) go2tla.Scenario[*box] {
		setups := map[int]func() *box{
			3: func() *box { return &box{byKey: map[string]int{"a": 1, "b": 2, "c": 3}} },
			7: func() *box {
				return &box{byKey: map[string]int{"a": 1, "b": 2, "c": 3, "d": 4, "e": 5, "f": 6, "g": 7}}
			},
		}
		actor := (*box).collect
		if len(run) > 0 {
			actor = run[0]
		}
		return scenariotest.Actor(setups[n], actor)
	}
	first := func(name, body string) string {
		return scenariotest.Contract(t, name, "EXTENDS GoData, Integers\nList == goHeap[goHeap[goRoot][\"list\"].a].range\n"+name+" == GoDone(\"A\") => "+body+"\n", "INVARIANT "+name)
	}
	scenariotest.WithContract(keyed(3), first("OneOfThem", `List[1] \in {1, 2, 3}`)).Verify(t)
	for _, value := range []string{"1", "2", "3"} {
		scenariotest.WithContract(keyed(3), first("Never", "List[1] # "+value)).ExpectViolation(t, "Never")
	}
	// The second loop ends at the key 7, on any turn, so its orders end at
	// different depths: 1,957 lists, each ending in 7. No more than 720 are
	// still running at any turn, so the ended ones count too.
	for name, run := range map[string]func(*box){"every key": (*box).collect, "until the key 7": (*box).collectUntil} {
		t.Run(name, func(t *testing.T) {
			scenariotest.UnfinishedBecause(t, scenariotest.WithContract(keyed(7, run), first("OneOfThem", "TRUE")),
				"one step of caller A can be in more than 1,000 different states", "inside the loop at slices.go:")
		})
	}
}

// An element that holds a sync.Mutex is a lock where it is. A copy of it is
// another lock, so a copy out of the slice is refused.
func TestACopyOfAnElementWithAMutexIsRefused(t *testing.T) {
	const file = "testdata/locks/locks.go"
	for name, actor := range map[string]string{"assigned": "element", "a range value": "ranged", "appended from another slice": "spread"} {
		t.Run(name, func(t *testing.T) {
			check := go2tla.SourceScenario{File: file, Setup: "fresh", Actors: map[string]string{"A": actor}}
			scenariotest.Refused(t, check, "copies a struct the check cannot copy as a whole: its field mu is a sync.Mutex")
		})
	}
	// Control: a field read where the element is, the slice is read. The
	// rule that the caller stored 8 holds, and one that says 7 fails.
	rule := func(n string) string {
		return scenariotest.Contract(t, "One", "EXTENDS GoData\nOne == GoDone(\"A\") => goHeap[goRoot][\"n\"] = "+n+"\n", "INVARIANT One")
	}
	inPlace := go2tla.SourceScenario{File: file, Setup: "fresh", Actors: map[string]string{"A": "inPlace"}, Contract: rule("8")}
	inPlace.Verify(t)
	inPlace.Contract = rule("7")
	inPlace.ExpectViolation(t, "One")
}

// GoObjects lists the objects of a struct type, and an array of a slice is
// none, also where the struct type is named array.
func TestGoObjectsListsNoArrays(t *testing.T) {
	rule := scenariotest.Contract(t, "OneArray", "EXTENDS GoData, FiniteSets\nOneArray == GoDone(\"A\") => Cardinality(GoObjects(\"array\")) = 1\n", "INVARIANT OneArray")
	scenariotest.WithContract(scenariotest.Actor(fresh, (*box).arrays), rule).Verify(t)
	scenariotest.WithContract(scenariotest.Actor(fresh, (*box).arraysControl), rule).ExpectViolation(t, "OneArray")
}

// The pool of a place runs out only for an append that would make an
// array. One that makes nothing goes on after the sixteenth.
func TestAnAppendThatMakesNothingTakesNothingFromThePool(t *testing.T) {
	if got := scenariotest.Run(t, fresh, (*box).sixteenMoves).out; got != 16 {
		t.Fatalf("Go stores %d, and the fixture is written to store 16", got)
	}
	scenariotest.WithContract(scenariotest.Actor(fresh, (*box).sixteenMoves), scenariotest.Stored(t, 16)).Verify(t)
	scenariotest.UnfinishedBecause(t, scenariotest.WithContract(scenariotest.Actor(fresh, (*box).seventeenMoves), scenariotest.Stored(t, 17)),
		"this place made 16 objects")
}

// Where an append moves a slice whose capacity Go leaves open, the old
// array had no room for one more, and a later append to it agrees: it moves
// too. The results are 234 and 444, and never one that mixes the two.
func TestAnAppendHoldsTheCapacityAnEarlierOneFound(t *testing.T) {
	each(t, (*box).aliases, 234, 444)
}

// copy and clear write into the array a slice shares, and append to
// []T(nil) makes a clone, as in Go.
func TestCopyAndClearStoreWhatGoStores(t *testing.T) {
	scenariotest.Stores42(t, fresh, func(b *box) int { return b.out }, []scenariotest.StoreCase[*box]{
		{"copy into a shorter buffer gives what it copied", (*box).copyShort, (*box).copyShortControl},
		{"copy within one array reads before it writes", (*box).copyOverlap, (*box).copyOverlapControl},
		{"copy of a string's bytes, seen through another slice", (*box).copyText, (*box).copyTextControl},
		{"copy into a nil slice", (*box).copyNil, (*box).copyNilControl},
		{"clear of part of a slice", (*box).clearPart, (*box).clearPartControl},
		{"clear of a slice of slices, and of nil", (*box).clearChunks, (*box).clearChunksControl},
		{"append([]T(nil), s...) clones", (*box).clonedNil, (*box).clonedNilControl},
		{"append([]T(nil), s...) of an empty slice is nil", (*box).emptyClone, (*box).emptyCloneControl},
	})
}

// A range over slices.Backward(s) produces the elements of s from the
// last, with their indexes, and reads s once.
func TestARangeOverSlicesBackwardStoresWhatGoStores(t *testing.T) {
	scenariotest.Stores42(t, fresh, func(b *box) int { return b.out }, []scenariotest.StoreCase[*box]{
		{"from the last element, with its index", (*box).backward, (*box).backwardControl},
		{"the slice read once", (*box).backwardOnce, (*box).backwardOnceControl},
		{"a package table nothing changes", (*box).backwardTable, (*box).backwardTableControl},
	})
}

// slices.Contains and Index of booleans, integers or strings give what Go
// gives, as slices.Equal does.
func TestSlicesContainsAndIndexStoreWhatGoStores(t *testing.T) {
	scenariotest.Stores42(t, fresh, func(b *box) int { return b.out }, []scenariotest.StoreCase[*box]{
		{"whether and where a value is", (*box).search, (*box).searchControl},
		{"a value a slice does not hold", (*box).searchAbsent, (*box).searchAbsentControl},
	})
}
