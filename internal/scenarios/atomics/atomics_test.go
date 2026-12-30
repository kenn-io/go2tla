package atomics

import (
	"context"
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func twoAdded(c *counter) bool {
	return !modelcheck.Done("a") || !modelcheck.Done("b") || c.n.Load() == 2
}

func threeAdded(c *counter) bool {
	return !modelcheck.Done("a") || !modelcheck.Done("b") || c.n.Load() == 3
}

func twoPlain(c *counter) bool {
	return !modelcheck.Done("a") || !modelcheck.Done("b") || c.plain == 2
}

func oneWinner(c *counter) bool { return c.winners <= 1 }

func check(a, b func(*counter), name string, rule func(*counter) bool) modelcheck.Scenario[*counter] {
	return modelcheck.Scenario[*counter]{Setup: fresh, Actors: map[string]func(*counter){"a": a, "b": b}, Rules: map[string]func(*counter) bool{name: rule}}
}

// An atomic operation is one step: two adds lose nothing, and a load and
// a store in two steps lose an add.
func TestAnAtomicAddIsOneStep(t *testing.T) {
	t.Chdir(t.TempDir()) // Source lookup must still find the test package under -trimpath.
	check((*counter).add, (*counter).add, "TwoAdded", twoAdded).Verify(t, "")
	check((*counter).loadStore, (*counter).loadStore, "TwoAdded", twoAdded).ExpectViolation(t, "", "TwoAdded")
	check((*counter).addPlain, (*counter).addPlain, "TwoPlain", twoPlain).Verify(t, "")
	check((*counter).loadStorePlain, (*counter).loadStorePlain, "TwoPlain", twoPlain).ExpectViolation(t, "", "TwoPlain")
}

// A compare-and-swap loop retries until its swap works, and loses nothing.
func TestACompareAndSwapLoopLosesNothing(t *testing.T) {
	check((*counter).casOne, (*counter).casTwo, "ThreeAdded", threeAdded).Verify(t, "")
	// Control: the loops end, with 3: a rule that forbids it fails.
	check((*counter).casOne, (*counter).casTwo, "NotThree", notThree).ExpectViolation(t, "", "NotThree")
}

// A compare-and-swap of a flag lets one caller win. A load and a store let
// both.
func TestACompareAndSwapOfAFlagHasOneWinner(t *testing.T) {
	check((*counter).claim, (*counter).claim, "OneWinner", oneWinner).Verify(t, "")
	check((*counter).claimLoadStore, (*counter).claimLoadStore, "OneWinner", oneWinner).ExpectViolation(t, "", "OneWinner")
}

// Add gives the new value and Swap the old, as Go does.
func TestAddAndSwapGiveWhatGoGives(t *testing.T) {
	c := fresh()
	c.results()
	if c.got != 58 {
		t.Fatalf("Go keeps %d, and the fixture is written for 58", c.got)
	}
	check((*counter).results, (*counter).idle, "Kept", kept).Verify(t, "")
	check((*counter).results, (*counter).idle, "Wrong", wrong).ExpectViolation(t, "", "Wrong")
}

func kept(c *counter) bool  { return !modelcheck.Done("a") || c.got == 58 }
func wrong(c *counter) bool { return !modelcheck.Done("a") || c.got == 57 }

// A copy of a typed atomic, and an operation the check does not read, are
// refused.
func TestWhatTheCheckDoesNotReadOfAnAtomicIsRefused(t *testing.T) {
	scenariotest.Refused(t, check((*counter).and, (*counter).idle, "OneWinner", oneWinner),
		"an atomic is read with Load, Store, Add, Swap and CompareAndSwap")
}

// A copy of a typed atomic is refused. go vet reports the copy, so the
// fixture is under testdata, where it is read and never built.
func TestACopyOfAnAtomicIsRefused(t *testing.T) {
	for _, actor := range []string{"copyIt", "copyThroughPointer"} {
		t.Run(actor, func(t *testing.T) {
			check := modelcheck.SourceScenario{File: "testdata/copy/copy.go", Setup: "fresh", Actors: map[string]string{"A": actor}}
			scenariotest.Refused(t, check, "copies a atomic.Int64, which Go says not to copy")
		})
	}
}

// A compare-and-swap that can win does win: a rule that nobody wins fails.
func TestACompareAndSwapCanSucceed(t *testing.T) {
	check((*counter).claim, (*counter).idle, "NoWinner", noWinner).ExpectViolation(t, "", "NoWinner")
}

func noWinner(c *counter) bool { return c.winners == 0 }

// Each width, and Swap and CompareAndSwap on a plain field, give what Go
// gives.
func TestEveryWidthGivesWhatGoGives(t *testing.T) {
	w := freshWidths()
	w.every()
	if w.got != -2543 {
		t.Fatalf("Go keeps %d, and the fixture is written for -2543", w.got)
	}
	scenariotest.Verify(t, freshWidths, (*widths).every, "Kept", keptEvery)
	scenariotest.Breaks(t, freshWidths, (*widths).every, "Wrong", wrongEvery)
}

func keptEvery(w *widths) bool  { return !modelcheck.Done("a") || w.got == -2543 }
func wrongEvery(w *widths) bool { return !modelcheck.Done("a") || w.got == -2544 }

// A sum that leaves what the model holds ends the check unfinished, as any
// integer that does, and is never a wrong value.
func TestAnAtomicAddPastItsRangeEndsTheCheck(t *testing.T) {
	scenariotest.UnfinishedBecause(t, scenariotest.One(freshWidths, (*widths).overflow, "Any", anyWidths), "", "uint64")
}

func anyWidths(w *widths) bool { return true }

// An atomic stored in Setup holds its value when the callers start.
func TestAnAtomicStoredInSetupHoldsItsValue(t *testing.T) {
	scenariotest.Verify(t, started, (*widths).addOne, "Six", six)
	scenariotest.Breaks(t, freshWidths, (*widths).addOne, "Six", six)
}

func six(w *widths) bool { return !modelcheck.Done("a") || w.n.Load() == 6 }

// A deferred atomic call runs when its function returns.
func TestADeferredAtomicCallRunsOnReturn(t *testing.T) {
	scenariotest.Pair(freshWidths, (*widths).inflight, "AllOut", allOut).Verify(t, "")
	scenariotest.Pair(freshWidths, (*widths).inflightLeaky, "AllOut", allOut).ExpectViolation(t, "", "AllOut")
}

func allOut(w *widths) bool {
	return !modelcheck.Done("a") || !modelcheck.Done("b") || w.n.Load() == 0
}

// A pointer to an atomic.Pointer is a cell that holds the pointer it
// stores. A copy of an atomic into a slice is refused.
func TestAPointerToAnAtomicPointerIsACell(t *testing.T) {
	run := func(other func(*pointers)) modelcheck.Scenario[*pointers] {
		return modelcheck.Scenario[*pointers]{Setup: freshPointers, Actors: map[string]func(*pointers){"a": (*pointers).add, "b": other}, Rules: map[string]func(*pointers) bool{"Stored": stored}}
	}
	run((*pointers).idle).Verify(t, "")
	run((*pointers).clear).ExpectViolation(t, "", "Stored")
	slice := modelcheck.SourceScenario{File: "testdata/copy/copy.go", Setup: "fresh", Actors: map[string]string{"A": "copyIntoSlice"}}
	scenariotest.Refused(t, slice, "which Go says not to copy")
}

// stored holds once a has stored a counter and b has run.
func stored(p *pointers) bool {
	return !modelcheck.Done("a") || !modelcheck.Done("b") || p.p.Load() != nil
}

func notThree(c *counter) bool {
	return !modelcheck.Done("a") || !modelcheck.Done("b") || c.n.Load() != 3
}

// A deferred atomic function on a field runs on return too.
func TestADeferredAtomicFunctionRunsOnReturn(t *testing.T) {
	scenariotest.Pair(freshWidths, (*widths).inflightPlain, "AllOut", plainOut).Verify(t, "")
	scenariotest.Pair(freshWidths, (*widths).inflightPlainLeaky, "AllOut", plainOut).ExpectViolation(t, "", "AllOut")
}

func plainOut(w *widths) bool {
	return !modelcheck.Done("a") || !modelcheck.Done("b") || w.pl == 0
}

func onRegistry(setup func() *registry, a, b func(*registry), name string, rule func(*registry) bool) modelcheck.Scenario[*registry] {
	actors := map[string]func(*registry){"a": a}
	if b != nil {
		actors["b"] = b
	}
	return modelcheck.Scenario[*registry]{Setup: setup, Actors: actors, Rules: map[string]func(*registry) bool{name: rule}}
}

func onePublished(r *registry) bool { return r.published <= 1 }
func done(r *registry) bool         { return !modelcheck.Done("a") || r.ok }

// An atomic.Pointer compares and swaps in one step, so one caller
// publishes. A load and a store in two steps let both.
func TestAnAtomicPointerPublishesOnce(t *testing.T) {
	r := freshRegistry()
	r.publish()
	r.publish()
	if r.published != 1 {
		t.Fatalf("Go publishes %d times", r.published)
	}
	onRegistry(freshRegistry, (*registry).publish, (*registry).publish, "OnePublished", onePublished).Verify(t, "")
	onRegistry(freshRegistry, (*registry).publishLoadStore, (*registry).publishLoadStore, "OnePublished", onePublished).ExpectViolation(t, "", "OnePublished")
	// Control: the swap does publish, so a rule that none does fails.
	onRegistry(freshRegistry, (*registry).publish, nil, "NonePublished", func(r *registry) bool { return r.published == 0 }).ExpectViolation(t, "", "NonePublished")
}

// Load gives the object Setup stored, or nil where it stored none, and
// Swap gives the old one.
func TestAnAtomicPointerGivesWhatWasStored(t *testing.T) {
	for name, run := range map[string]func(*registry){"use": (*registry).use, "retire": (*registry).retire} {
		t.Run(name, func(t *testing.T) {
			r := running()
			run(r)
			if !r.ok {
				t.Fatalf("Go leaves ok false")
			}
			onRegistry(running, run, nil, "Done", done).Verify(t, "")
			onRegistry(freshRegistry, run, nil, "Done", done).ExpectViolation(t, "", "Done")
		})
	}
}

func ownsA(o *owners) bool { return !modelcheck.Done("a") || o.ok }

// An atomic.Pointer to a map stores and loads a pointer cell that holds
// the map, so a map published whole is read back through it.
func TestAnAtomicPointerToAMap(t *testing.T) {
	scenariotest.Verify(t, freshOwners, (*owners).publishA, "OwnsA", ownsA)
	scenariotest.Breaks(t, freshOwners, (*owners).publishB, "OwnsA", ownsA)
}

func patternsCheck(run func(*patterns)) modelcheck.Scenario[*patterns] {
	return scenariotest.One(freshPatterns, run, "Any", anyPatterns)
}

func anyPatterns(*patterns) bool { return true }

// A compare-and-swap of a pointer another package gives, against one that
// is not nil, is refused: the check holds every such pointer as one value,
// so it would swap where Go does not. Against nil it reads.
func TestAnAtomicPointerToAHandleComparesOnlyWithNil(t *testing.T) {
	for _, test := range []struct {
		run  func(*patterns)
		want string
	}{
		{(*patterns).replace, "p.current.CompareAndSwap compares a *regexp.Regexp with one that is not nil"},
		{(*patterns).replaceThroughFunc, "cas compares a *regexp.Regexp with one that is not nil"},
	} {
		p := freshPatterns()
		test.run(p)
		if p.ok {
			t.Fatal("Go swapped two distinct patterns")
		}
		scenariotest.Refused(t, patternsCheck(test.run), test.want)
	}
	for _, run := range []func(*patterns){(*patterns).publish, (*patterns).publishThroughFunc} {
		if _, err := patternsCheck(run).Generate("X"); err != nil {
			t.Errorf("want a swap against nil read, got: %v", err)
		}
	}
}

// Two pointers of another package's type that functions of that package
// made, as regexp.MustCompile does, are two objects: in code they compare
// as Go compares them. A rule still compares one with nil only. A
// comparison with nil reads, and pointers to objects the scenario made
// keep their identity.
func TestPointersTheCheckCannotTellApartAreNotCompared(t *testing.T) {
	p, c := freshPatterns(), freshPatterns()
	p.samePattern()
	c.samePatternControl()
	if p.ok || !c.ok {
		t.Fatal("Go does not tell the two patterns apart, or the one from itself")
	}
	differ := func(run func(*patterns)) modelcheck.Scenario[*patterns] {
		return scenariotest.One(freshPatterns, run, "Differ", func(p *patterns) bool { return !modelcheck.Done("a") || !p.ok })
	}
	differ((*patterns).samePattern).Verify(t, "")
	differ((*patterns).samePatternControl).ExpectViolation(t, "", "Differ")
	err := scenariotest.One(freshPatterns, (*patterns).idle, "Same", samePatterns).Check(context.Background(), "")
	if want := "a rule compares *regexp.Regexp with nil only"; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("want %q, got: %v", want, err)
	}
	scenariotest.Verify(t, freshPatterns, (*patterns).stored, "Stored", storedPattern)
	scenariotest.Breaks(t, freshPatterns, (*patterns).idle, "Stored", storedPattern)
	onRegistry(freshRegistry, (*registry).same, nil, "Done", done).Verify(t, "")
	onRegistry(freshRegistry, (*registry).other, nil, "Done", done).ExpectViolation(t, "", "Done")
}

func samePatterns(p *patterns) bool  { return p.first == p.first }
func storedPattern(p *patterns) bool { return !modelcheck.Done("a") || p.ok }

func onDesk(a, b func(*desk), name string, rule func(*desk) bool) modelcheck.Scenario[*desk] {
	return modelcheck.Scenario[*desk]{Setup: freshDesk, Actors: map[string]func(*desk){"a": a, "b": b}, Rules: map[string]func(*desk) bool{name: rule}}
}

func oneOnDesk(d *desk) bool {
	return !modelcheck.Done("a") || !modelcheck.Done("b") || d.winners == 1
}

// A pointer to an atomic, made by new or &atomic.Int64{}, is shared by
// every copy of it: one caller wins the flag in a struct passed by value,
// and one sees the second add.
func TestAPointerToAnAtomicIsShared(t *testing.T) {
	for _, run := range []func(*desk){(*desk).take, (*desk).count} {
		d := freshDesk()
		run(d)
		run(d)
		if d.winners != 1 {
			t.Fatalf("Go has %d winners, and the fixture is written for 1", d.winners)
		}
	}
	onDesk((*desk).take, (*desk).take, "One", oneOnDesk).Verify(t, "")
	onDesk((*desk).takeLoadStore, (*desk).takeLoadStore, "One", oneOnDesk).ExpectViolation(t, "", "One")
	onDesk((*desk).count, (*desk).count, "One", oneOnDesk).Verify(t, "")
	onDesk((*desk).countLoadStore, (*desk).countLoadStore, "One", oneOnDesk).ExpectViolation(t, "", "One")
}

// A method called on a nil pointer to an atomic stops the program.
func TestANilPointerToAnAtomicStopsTheProgram(t *testing.T) {
	scenariotest.PanicContaining(t, onDesk((*desk).takeNil, (*desk).take, "Any", func(d *desk) bool { return true }), "",
		"panic: runtime error: invalid memory address or nil pointer dereference")
}

// A rule reads an atomic through a pointer, and an atomic made inside a
// slice literal that leaves out the & starts at its zero value.
func TestAnAtomicThroughAPointerInARuleAndALiteral(t *testing.T) {
	d := freshDesk()
	d.count()
	d.count()
	d.takeFlag()
	d.takeFlag()
	if d.counted.Load() != 2 || d.winners != 2 {
		t.Fatalf("Go gives %d, %d", d.counted.Load(), d.winners)
	}
	onDesk((*desk).count, (*desk).count, "Two", countedTwo).Verify(t, "")
	onDesk((*desk).count, (*desk).count, "One", countedOne).ExpectViolation(t, "", "One")
	onDesk((*desk).takeFlag, (*desk).takeFlag, "One", oneOnDesk).Verify(t, "")
	onDesk((*desk).takeFlag, (*desk).takeFlag, "None", noneOnDesk).ExpectViolation(t, "", "None")
}

func countedTwo(d *desk) bool {
	return !modelcheck.Done("a") || !modelcheck.Done("b") || d.counted.Load() == 2
}

func countedOne(d *desk) bool {
	return !modelcheck.Done("a") || !modelcheck.Done("b") || d.counted.Load() == 1
}

func noneOnDesk(d *desk) bool {
	return !modelcheck.Done("a") || !modelcheck.Done("b") || d.winners == 0
}
