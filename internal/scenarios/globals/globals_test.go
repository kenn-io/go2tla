package globals

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/extract"
	"go.kenn.io/go2tla/internal/scenarios/globals/lib"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func four(b *box) bool  { return !b.done || b.n == 4 }
func three(b *box) bool { return !b.done || b.n == 3 }
func same(b *box) bool  { return !b.done || b.text == "a" }

// A package variable that holds a function the package never assigns runs
// what it is declared with: a literal, a function of the package, or a
// function of another package, which the outside call policy stands in
// for.
func TestAFuncVariableRunsWhatItIsDeclaredWith(t *testing.T) {
	_ = replaceDouble
	b := fresh()
	b.twice()
	if b.n != 4 {
		t.Fatalf("Go gives %d", b.n)
	}
	scenariotest.Verify(t, fresh, (*box).twice, "Four", four)
	scenariotest.Breaks(t, fresh, (*box).twice, "Three", three)
	b = fresh()
	b.next()
	if b.n != 3 {
		t.Fatalf("Go gives %d", b.n)
	}
	scenariotest.Verify(t, fresh, (*box).next, "Three", three)
	scenariotest.Breaks(t, fresh, (*box).next, "Four", four)
	scenariotest.Breaks(t, fresh, (*box).loud, "Same", same)
}

func codeB(b *box) bool  { return !b.done || (b.text == "code b" && b.n == 2) }
func codeA(b *box) bool  { return !b.done || b.text == "code a" }
func always(b *box) bool { return true }

// A table the package declares as a slice literal and only ranges over is
// read as it is written.
func TestATableIsReadAsWritten(t *testing.T) {
	b := fresh()
	b.lookupB()
	if b.text != "code b" {
		t.Fatalf("Go gives %q", b.text)
	}
	scenariotest.Verify(t, fresh, (*box).lookupB, "CodeB", codeB)
	scenariotest.Breaks(t, fresh, (*box).lookupB, "CodeA", codeA)
}

// A map written as a literal that the package only looks up, ranges over,
// takes the len of, or passes to a function that only looks it up, reads
// as written; one the package writes into, directly or through a function
// it passes the map to, and one whose values are maps, are refused.
func TestAMapTableIsReadAsWritten(t *testing.T) {
	b := fresh()
	b.lookupStatus()
	if !b.done {
		t.Fatal("Go gives false")
	}
	b.sumWeights()
	if b.n != 5 {
		t.Fatalf("Go gives %d", b.n)
	}
	scenariotest.Verify(t, fresh, (*box).lookupStatus, "Valid", func(b *box) bool { return !modelcheck.Done("a") || b.done })
	scenariotest.Breaks(t, fresh, (*box).lookupStatus, "Invalid", func(b *box) bool { return !modelcheck.Done("a") || !b.done })
	scenariotest.Verify(t, fresh, (*box).sumWeights, "Five", func(b *box) bool { return !modelcheck.Done("a") || b.n == 5 })
	scenariotest.Breaks(t, fresh, (*box).sumWeights, "Three", func(b *box) bool { return !modelcheck.Done("a") || b.n == 3 })
	// A map passed to a function of the package that only looks it up.
	scenariotest.Verify(t, fresh, (*box).viaHelper, "Three", func(b *box) bool { return !modelcheck.Done("a") || b.n == 3 })
	scenariotest.Breaks(t, fresh, (*box).viaHelper, "One", func(b *box) bool { return !modelcheck.Done("a") || b.n == 1 })
	// A map the package changes is shared state that starts as written:
	// its entry is 1 before setIn and 2 after.
	scenariotest.Verify(t, fresh, (*box).viaSetterSum, "Twelve", func(b *box) bool { return !modelcheck.Done("a") || b.n == 12 })
	scenariotest.Breaks(t, fresh, (*box).viaSetterSum, "Two", func(b *box) bool { return !modelcheck.Done("a") || b.n == 2 })
	scenariotest.Refused(t, scenariotest.One(fresh, (*box).readNestedMap, "Any", always),
		"nestedMap is a package variable whose value at globals.go:")
}

// A table the package passes on, or stores into, may change, and is
// refused with the place.
// A table passed to functions of the package that only range over it,
// index it or take its len is read; one passed to a function that writes
// into it is refused.
func TestATablePassedToAReaderIsRead(t *testing.T) {
	b := fresh()
	b.checkLevel()
	if !b.done {
		t.Fatal("Go gives false")
	}
	scenariotest.Verify(t, fresh, (*box).checkLevel, "Valid", func(b *box) bool { return !modelcheck.Done("a") || b.done })
	scenariotest.Breaks(t, fresh, (*box).checkLevel, "Invalid", func(b *box) bool { return !modelcheck.Done("a") || !b.done })
	// So does an explicit instance of a generic reader.
	scenariotest.Verify(t, fresh, (*box).checkFormat, "Valid", func(b *box) bool { return !modelcheck.Done("a") || b.done })
	scenariotest.Breaks(t, fresh, (*box).checkFormat, "Invalid", func(b *box) bool { return !modelcheck.Done("a") || !b.done })
	// A function that writes into it, a method expression, which passes it
	// as the receiver, and a method of an interface, whose code the check
	// does not see there, keep it refused.
	scenariotest.Refusals(t, fresh, "Any", always, []scenariotest.Refusal[*box]{
		{(*box).spoil, "spoiled is a package variable of type []string that the package uses at globals.go:"},
		{(*box).readNamed, "named is a package variable of type names that the package uses at globals.go:"},
		{(*box).eraseThrough, "erased is a package variable of type []string that the package uses at globals.go:"},
	})
}

// A package variable that holds a method value of an object another
// package makes from constants runs it as a call outside the package, so
// it may give any text; one made from a package variable, and a method of
// an interface, are refused.
func TestALibraryMethodValueRunsAsAnOutsideCall(t *testing.T) {
	b := fresh()
	b.probe()
	if !b.done || b.text != "" {
		t.Fatalf("Go gives %v, %q", b.done, b.text)
	}
	scenariotest.Verify(t, fresh, (*box).probe, "Done", func(b *box) bool { return !modelcheck.Done("a") || b.done })
	scenariotest.Breaks(t, fresh, (*box).probe, "NotDone", func(b *box) bool { return !modelcheck.Done("a") || !b.done })
	scenariotest.Breaks(t, fresh, (*box).probe, "Empty", func(b *box) bool { return !modelcheck.Done("a") || b.text == "" })
	// So does one kept in a local.
	scenariotest.Verify(t, fresh, (*box).probeLocal, "Done", func(b *box) bool { return !modelcheck.Done("a") || b.done })
	scenariotest.Breaks(t, fresh, (*box).probeLocal, "Empty", func(b *box) bool { return !modelcheck.Done("a") || b.text == "" })
	scenariotest.Refusals(t, fresh, "Any", always, []scenariotest.Refusal[*box]{
		{(*box).probeOther, "probeFor is a package variable declared as lib.NewProberFor(prober).Running"},
		{(*box).probeRunner, "viaRunner is a package variable declared as lib.Runner(lib.NewProber()).Running"},
		{(*box).probeFactory, "viaFactory is a package variable declared as factory.Make().Running"},
	})
}

// A sealed method value that writes into what it is given writes into it,
// as the policy for calls outside the package has it.
func TestASealedMethodValueWritesItsArguments(t *testing.T) {
	scenariotest.Verify(t, fresh, (*box).readInto, "Done", func(b *box) bool { return !modelcheck.Done("a") || b.done })
	scenariotest.Breaks(t, fresh, (*box).readInto, "Zero", func(b *box) bool { return !modelcheck.Done("a") || b.n == 0 })
}

// A stub for the method stands in for a call through a value only where
// the value carries the object it was made on, so the package variable is
// refused.
func TestAStubbedSealedMethodValueIsRefused(t *testing.T) {
	check := scenariotest.One(fresh, (*box).probe, "Any", always)
	check.Stubs = map[string]any{"lib.Prober.Running": func(p *lib.Prober, component string) string { return "" }}
	scenariotest.Refused(t, check,
		"running is a package variable declared as lib.NewProber().Running")
}

// A stub for the function that makes the object makes it in the
// scenario's place, and may make nil, so the package variable is refused.
func TestASealedMethodValueOfAStubbedMakerIsRefused(t *testing.T) {
	check := scenariotest.One(fresh, (*box).probe, "Any", always)
	check.Stubs = map[string]any{"lib.NewProber": func() *lib.Prober { return nil }}
	scenariotest.Refused(t, check,
		"running is a package variable declared as lib.NewProber().Running")
}

// One value that may hold the method of an object the scenario holds is
// no sealed value, whichever place sets it first: the call ends the check.
func TestAMethodValueFromAHeldObjectIsNotSealed(t *testing.T) {
	for _, run := range []func(*held){(*held).either, (*held).eitherFirst} {
		check := scenariotest.One(freshHeld, run, "Any", func(h *held) bool { return true })
		scenariotest.Unfinished(t, check, "")
	}
}

func TestATableThatMayChangeIsRefused(t *testing.T) {
	scenariotest.Refusals(t, fresh, "Any", always, []scenariotest.Refusal[*box]{
		{(*box).sortIt, "sorted is a package variable of type []int that the package uses at globals.go:"},
		{(*box).storeIt, "stored is a package variable that the package assigns, at globals.go:"},
	})
}

// replaceDouble is how a test replaces a seam. An assignment in a test
// file does not count as the package assigning the variable, so the tests
// above still read double.
func replaceDouble(t *testing.T) {
	saved := double
	double = func(n int) int { return n }
	t.Cleanup(func() { double = saved })
}

// A stub stands in for the function a seam is declared with.
func TestAStubStandsInForASeam(t *testing.T) {
	stubbed := scenariotest.One(fresh, (*box).loud, "Loud", func(b *box) bool { return !b.done || b.text == "LOUD" })
	stubbed.Stubs = map[string]any{"strings.ToUpper": func(s string) string { return "LOUD" }}
	stubbed.Verify(t, "")
	scenariotest.Breaks(t, fresh, (*box).loud, "Loud", func(b *box) bool { return !b.done || b.text == "LOUD" })
}

// A table of constant expressions reads as Go computes them.
func TestATableOfConstants(t *testing.T) {
	b := fresh()
	b.firstLimit()
	if b.n != 15 {
		t.Fatalf("Go gives %d", b.n)
	}
	scenariotest.Verify(t, fresh, (*box).firstLimit, "Fifteen", func(b *box) bool { return !b.done || b.n == 15 })
	scenariotest.Breaks(t, fresh, (*box).firstLimit, "Sixteen", func(b *box) bool { return !b.done || b.n == 16 })
}

// A table whose elements are objects, or whose element a method changes,
// is refused with the place.
func TestATableOfObjectsIsRefused(t *testing.T) {
	scenariotest.Refusals(t, fresh, "Any", always, []scenariotest.Refusal[*box]{
		{(*box).readNested, "nested is a package variable whose element at globals.go:"},
		{(*box).readPointers, "pointers is a package variable whose element at globals.go:"},
	})
}

// A seam a test file declares holds what it is declared with, as a stub
// that calls it shows.
func TestASeamOfATestFileRuns(t *testing.T) {
	stubbed := scenariotest.One(fresh, (*box).next, "Four", four)
	stubbed.Stubs = map[string]any{"addOne": func(n int) int { return testDouble(n) }}
	stubbed.Verify(t, "")
	stubbed = scenariotest.One(fresh, (*box).next, "Three", three)
	stubbed.Stubs = map[string]any{"addOne": func(n int) int { return testDouble(n) }}
	stubbed.ExpectViolation(t, "", "Three")
}

// A scenario whose Setup or actor replaces a seam is refused, so the check
// never reads the declared function where the scenario runs a fake: a
// stub gives a seam another function.
func TestASeamTheScenarioReplacesIsRefused(t *testing.T) {
	for name, test := range map[string]struct {
		setup func() *box
		run   func(*box)
	}{"setup": {setupFake, (*box).twice}, "actor": {fresh, (*box).twiceFake}} {
		t.Run(name, func(t *testing.T) {
			scenario := scenariotest.One(fresh, test.run, "Four", four)
			scenario.Setup = test.setup
			scenariotest.Refused(t, scenario,
				"double is a package variable, which a scenario check reads but does not assign")
		})
	}
}

// A map table whose values are slices is read where the package only
// reads those slices: by index, len, range, a comparison with nil, or a
// function of slices that only reads them, also through a variable it
// keeps one in. One whose slices the package changes is refused with the
// place.
func TestAMapTableOfSlicesIsRead(t *testing.T) {
	b, c := fresh(), fresh()
	b.validRetry()
	c.validRetryControl()
	if b.n != 720 || c.n == 720 || !b.done {
		t.Fatalf("Go gives %d and %d", b.n, c.n)
	}
	// slices.Contains of the slice read out of the table is Go's answer.
	valid := func(b *box) bool { return !modelcheck.Done("a") || b.n == 720 && b.done }
	scenariotest.Verify(t, fresh, (*box).validRetry, "Valid", valid)
	scenariotest.Breaks(t, fresh, (*box).validRetryControl, "Valid", valid)
	scenariotest.Refusals(t, fresh, "Any", always, []scenariotest.Refusal[*box]{
		{(*box).changeKept, "grownParams is a package variable whose slices the package may change at params.go:50:12"},
		{(*box).sortParams, "sortedParams is a package variable whose slices the package may change at params.go:54:42"},
		{(*box).passParams, "passedParams is a package variable whose slices the package may change at params.go:61:39"},
		{(*box).bumpItem, "itemParams is a package variable whose values are slices of param"},
		{(*box).raiseLevel, "levelParams is a package variable whose values are slices of level, which has a method that can change an element in place"},
	})
}

// A table handed to a function of slices that only reads it, as
// slices.Contains or slices.Equal, directly or through a helper of the
// package, is read.
func TestATableASlicesFunctionReadsIsRead(t *testing.T) {
	b := fresh()
	b.checkLevels()
	if !b.done || b.n != 32 {
		t.Fatalf("Go gives %v %d", b.done, b.n)
	}
	scenariotest.Verify(t, fresh, (*box).checkLevels, "Read", func(b *box) bool { return !modelcheck.Done("a") || b.n == 32 })
	scenariotest.Breaks(t, fresh, (*box).checkLevels, "Other", func(b *box) bool { return !modelcheck.Done("a") || b.n == 23 })
}

// A table an init function changes holds what init left: init bumps the
// first item from 1 to 2.
func TestATableInitChangesHoldsWhatInitLeft(t *testing.T) {
	b := fresh()
	b.readItems()
	if b.n != 2 {
		t.Fatalf("Go gives %d", b.n)
	}
	scenariotest.Verify(t, fresh, (*box).readItems, "Two", func(b *box) bool { return !modelcheck.Done("a") || b.n == 2 })
	scenariotest.Breaks(t, fresh, (*box).readItems, "One", func(b *box) bool { return !modelcheck.Done("a") || b.n == 1 })
}

func TestTableReads(t *testing.T) {
	for _, run := range []func(*box){(*box).explicitReads, (*box).inferredReads, (*box).plainReads} {
		b := fresh()
		run(b)
		if !b.done || b.n != 4 {
			t.Fatal(b)
		}
		scenariotest.Verify(t, fresh, run, "Four", four)
		scenariotest.Breaks(t, fresh, run, "Three", three)
	}
	for _, row := range []struct {
		name      string
		run       func(*box)
		table, at string
	}{
		{"Clone", (*box).copiedAlias, "rowsToCopy", "table_reads.go:46:24"},
		{"ContainsFunc", (*box).retainedElement, "rowsToSearch", "table_reads.go:52:40"},
		{"mutable elements", (*box).mutableElements, "mutableTable", "constrained.go:43:19"},
		{"mixed union", (*box).mixedElements, "mixedTable", "constrained.go:67:19"},
	} {
		t.Run(row.name, func(t *testing.T) {
			_, err := scenariotest.One(fresh, row.run, "Four", four).Generate("X")
			var refused *extract.Refused
			if !errors.As(err, &refused) || !slices.ContainsFunc(refused.Items, func(item extract.Refusal) bool {
				return item.Pos.String() == row.at &&
					strings.HasPrefix(item.Message, row.table+" is a package variable") &&
					strings.Contains(item.Message, "uses at "+row.at+" other than by range")
			}) {
				t.Fatalf("want the table use of %s refused at %s, got %v", row.table, row.at, err)
			}
		})
	}
}
