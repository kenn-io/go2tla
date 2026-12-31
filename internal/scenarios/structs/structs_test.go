package structs

import (
	"strconv"
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func fresh() *box { return &box{cur: &inner{}} }

func TestTheModelOfAStructStoresWhatGoStores(t *testing.T) {
	scenariotest.Stores42(t, fresh, func(b *box) int { return b.out }, []scenariotest.StoreCase[*box]{
		{"a copy and a later write", (*box).copyKeeps, (*box).copyKeepsControl},
		{"a field of a struct in a struct", (*box).nestedWrite, (*box).nestedWriteControl},
		{"two structs compared", (*box).equal, (*box).equalControl},
		{"a field of an embedded struct", (*box).promotedField, (*box).promotedFieldControl},
		{"a method with a value receiver", (*box).valueReceiver, (*box).valueReceiverControl},
		{"a value receiver called through a pointer", (*box).throughAPointer, (*box).throughAPointerControl},
		{"methods of embedded structs", (*box).promotedMethods, (*box).promotedMethodsControl},
		{"a field and methods of an embedded pointer", (*box).throughAnEmbeddedPointer, (*box).throughAnEmbeddedPointerControl},
		{"an embedded pointer of another package that cannot be named", (*box).throughAnotherPackage, (*box).throughAnotherPackageControl},
		{"a struct in a map", (*box).inAMap, (*box).inAMapControl},
		{"a struct passed and returned", (*box).passed, (*box).passedControl},
		{"a zero struct and a struct as written", (*box).zeroAndLiteral, (*box).zeroAndLiteralControl},
		{"fields that trade their values", (*box).swap, (*box).swapControl},
		{"a store through a pointer embedded in a map's entry", (*box).throughAMapEntry, (*box).throughAMapEntryControl},
		{"a store through a pointer embedded in a call's result", (*box).throughACallResult, (*box).throughACallResultControl},
		{"a struct with an array of no elements copies whole", (*box).copyToken, (*box).copyTokenControl},
	})
}

// A contract reads a struct held by value as it reads an object: field by
// field, by name.
func TestAContractReadsAStructFieldByField(t *testing.T) {
	rule := func(name, x string) string {
		return scenariotest.Contract(t, name, "EXTENDS GoData, Integers\nSeg == goHeap[goRoot][\"seg\"]\n"+
			name+" == GoDone(\"A\") => Seg[\"from\"][\"x\"] = 40 /\\ Seg[\"to\"][\"y\"] = 2 /\\ Seg[\"to\"][\"x\"] = "+x+" /\\ Seg[\"name\"] = \"a\"\n", "INVARIANT "+name)
	}
	scenariotest.WithContract(scenariotest.Actor(fresh, (*box).nestedWrite), rule("Kept", "0")).Verify(t)
	// Control: the other function leaves another number there.
	scenariotest.WithContract(scenariotest.Actor(fresh, (*box).nestedWriteControl), rule("Kept", "0")).ExpectViolation(t, "Kept")
	scenariotest.WithContract(scenariotest.Actor(fresh, (*box).nestedWriteControl), rule("Kept", "5")).Verify(t)
}

// What stops a Go program on a struct stops the model, with Go's message
// and at Go's place.
func TestWhatStopsAGoProgramOnAStructStopsTheModel(t *testing.T) {
	for _, test := range []struct {
		name string
		run  func(*box)
		at   string
	}{
		{"a value receiver called on a nil pointer", (*box).valueReceiverOnNil, "structs.go:259:10"},
		{"a field read through a nil embedded pointer", (*box).fieldThroughNil, "structs.go:265:2"},
		{"a method that reads through a nil embedded pointer", (*box).methodThroughNil, "structs.go:31:26"},
	} {
		t.Run(test.name, func(t *testing.T) {
			want := scenariotest.GoPanic(t, fresh(), test.run) + " at " + test.at
			scenariotest.PanicWithPrefix(t, scenariotest.WithContract(scenariotest.Actor(fresh, test.run), scenariotest.Stored(t, 42)), want)
		})
	}
}

// counted is the rule that two callers have counted n between them.
func counted(t *testing.T, where, n string) string {
	t.Helper()
	return scenariotest.Contract(t, "Counted",
		"EXTENDS GoData, Integers\nCounted == GoDone(\"First\") /\\ GoDone(\"Second\") => "+where+" = "+n+"\n", "INVARIANT Counted")
}

// A mutex embedded in a struct is locked by the struct's own name, and one
// in a struct held by value is locked where it is. With the lock held from
// the read to the write no update is lost. Each control lets go in between.
func TestAMutexInsideAStructIsTheLockItIs(t *testing.T) {
	embedded := func(run func(*guarded)) go2tla.Scenario[*guarded] {
		return scenariotest.TwoActors(func() *guarded { return &guarded{} }, run, run)
	}
	rule := counted(t, `goHeap[goRoot]["n"]`, "2")
	scenariotest.WithContract(embedded((*guarded).add), rule).Verify(t)
	scenariotest.WithContract(embedded((*guarded).addRelocked), rule).ExpectViolation(t, "Counted")

	nested := func(run func(*vault)) go2tla.Scenario[*vault] {
		return scenariotest.TwoActors(func() *vault { return &vault{} }, run, run)
	}
	rule = counted(t, `goHeap[goRoot]["in"]["n"]`, "2")
	scenariotest.WithContract(nested((*vault).add), rule).Verify(t)
	scenariotest.WithContract(nested((*vault).addRelocked), rule).ExpectViolation(t, "Counted")
}

func freshDesk() *desk { return &desk{cur: &cell{}} }

// A struct beside a call is read after the call, as gc reads it. Each
// function runs for real, and the model must store what Go stored, and
// only that.
func TestAStructBesideACallIsReadAsGoReadsIt(t *testing.T) {
	for _, test := range []struct {
		name string
		run  func(*desk)
	}{
		{"the copy for a value receiver", (*desk).copyBesideACall},
		{"a field of a struct held in an object", (*desk).fieldBesideACall},
		{"a struct in a local variable", (*desk).localBesideACall},
	} {
		t.Run(test.name, func(t *testing.T) {
			asGo(t, freshDesk, test.run, func(d *desk) int { return d.out })
		})
	}
}

// A struct with a sync.Mutex in it is held where it is, and its mutex is
// locked there. A copy of the struct is a copy of the lock, which is
// another lock, so a copy is refused.
func TestACopyOfAStructWithAMutexIsRefused(t *testing.T) {
	const file = "testdata/locks/locks.go"
	for name, actor := range map[string]string{"assigned": "whole", "passed to a function": "passed"} {
		t.Run(name, func(t *testing.T) {
			check := go2tla.SourceScenario{File: file, Setup: "fresh", Actors: map[string]string{"A": actor}}
			scenariotest.Refused(t, check, "copies a struct the check cannot copy as a whole: its field mu is a sync.Mutex")
		})
	}
	// Control: locked where it is, the struct is read.
	rule := scenariotest.Contract(t, "One", "EXTENDS GoData\nOne == GoDone(\"A\") => goHeap[goRoot][\"n\"] = 1\n", "INVARIANT One")
	go2tla.SourceScenario{File: file, Setup: "fresh", Actors: map[string]string{"A": "inPlace"}, Contract: rule}.Verify(t)
}

// asGo requires the model of a function to store what Go stores, and
// nothing else: the rule that it stores Go's number passes, and the rule
// that it does not fails.
func asGo[T any](t *testing.T, setup func() T, run func(T), out func(T) int) {
	t.Helper()
	own := setup()
	run(own)
	check := scenariotest.Actor(setup, run)
	rule := func(name, body string) string {
		return scenariotest.Contract(t, name, "EXTENDS GoData, Integers\nOut == goHeap[goRoot][\"out\"]\n"+name+" == GoDone(\"A\") => "+body+"\n", "INVARIANT "+name)
	}
	scenariotest.WithContract(check, rule("AsGo", "Out = "+strconv.Itoa(out(own)))).Verify(t)
	scenariotest.WithContract(check, rule("NotGo", "Out # "+strconv.Itoa(out(own)))).ExpectViolation(t, "NotGo")
}

// A pointer kept in an object is read after the call beside it, and so is
// what it points to. That holds for the form that names an embedded pointer
// and for the short form that leaves it out, which is followed where it is.
func TestAPointerBesideACallIsFollowedAsGoFollowsIt(t *testing.T) {
	freshRack := func() *rack { return &rack{at: slot{cur: &cell{}}} }
	out := func(r *rack) int { return r.out }
	t.Run("a field", func(t *testing.T) { asGo(t, freshRack, (*rack).pointerThenField, out) })
	t.Run("the copy for a value receiver", func(t *testing.T) { asGo(t, freshRack, (*rack).pointerThenCopy, out) })

	freshTray := func() *tray { return &tray{cell: &cell{}} }
	of := func(t *tray) int { return t.out }
	t.Run("a field of an embedded pointer, by its own name", func(t *testing.T) { asGo(t, freshTray, (*tray).shortField, of) })
	t.Run("a method of an embedded pointer, by its own name", func(t *testing.T) { asGo(t, freshTray, (*tray).shortCopy, of) })
	t.Run("an assignment to a field of an embedded pointer", func(t *testing.T) { asGo(t, freshTray, (*tray).assignByShortName, of) })
}

// A field of a struct literal on the right of && is read only where Go
// gets to it, with what reading it may do. With the left side false, the
// conversion the model cannot follow is skipped and the check ends. With
// it true, the check ends unfinished at the conversion.
func TestAFieldOnTheRightOfAndIsReadOnlyWhereGoGetsToIt(t *testing.T) {
	for _, run := range []func(*box){(*box).skippedConversion, (*box).reachedConversion} {
		if got := scenariotest.Run(t, fresh, run).out; got != 42 {
			t.Fatalf("Go stores %d, and the fixture is written to store 42", got)
		}
	}
	scenariotest.WithContract(scenariotest.Actor(fresh, (*box).skippedConversion), scenariotest.Stored(t, 42)).Verify(t)
	scenariotest.WithContract(scenariotest.Actor(fresh, (*box).skippedConversion), scenariotest.Stored(t, 0)).ExpectViolation(t, "Stored")
	scenariotest.UnfinishedBecause(t, scenariotest.WithContract(scenariotest.Actor(fresh, (*box).reachedConversion), scenariotest.Stored(t, 42)),
		"structs.go:")
}

// A store through a pointer embedded in the entry of a nil map reads the
// entry as the zero value, as Go does, and stops at the nil pointer after
// the stores before it.
func TestAStoreThroughANilMapsEntryStopsAtThePointer(t *testing.T) {
	want := scenariotest.GoPanic(t, fresh(), (*box).throughANilMap)
	rule := func(name string, n int) string {
		return scenariotest.Contract(t, name, "EXTENDS GoData\n"+name+" == goFatal # \"\" => goHeap[goRoot][\"out\"] = "+strconv.Itoa(n)+"\n", "INVARIANT "+name)
	}
	failure := scenariotest.Panic(t, scenariotest.WithContract(scenariotest.Actor(fresh, (*box).throughANilMap), rule("Stored", 42)))
	if got := failure.State["fatal error"]; !strings.HasPrefix(got, want+" at structs.go:") || failure.Broke != "" {
		t.Errorf("fatal error %q and broken rule %q, want Go's %q and no rule", got, failure.Broke, want)
	}
	scenariotest.StopBreaks(t, scenariotest.WithContract(scenariotest.Actor(fresh, (*box).throughANilMap), rule("NotStored", 0)), "NotStored")
}
