package funcslices

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func check(setup func() *store, actors map[string]func(*store), name string, rule func(*store) bool) modelcheck.Scenario[*store] {
	return modelcheck.Scenario[*store]{Setup: setup, Actors: actors, Rules: map[string]func(*store) bool{name: rule}}
}

func one(run func(*store)) map[string]func(*store) { return map[string]func(*store){"a": run} }

func ends(s *store) string {
	return fmt.Sprintf("Box.trace = %d /\\ Box.handed = %s /\\ Box.failed = %s", s.trace, strings.ToUpper(fmt.Sprint(s.handed)), strings.ToUpper(fmt.Sprint(s.failed)))
}

// A loop over a slice of functions runs the function of each turn, in
// order, and a return in the body ends it.
func TestALoopRunsTheFunctionOfEachTurn(t *testing.T) {
	for name, setup := range map[string]func() *store{"none": fresh, "second": second, "failing": failing} {
		t.Run(name, func(t *testing.T) {
			scenariotest.AsGo(t, setup, map[string]func(*store){
				"package functions": (*store).packageFunctions,
			}, ends)
		})
	}
	scenariotest.AsGo(t, failing, map[string]func(*store){"method values": (*store).methodValues}, ends)
	scenariotest.AsGo(t, fresh, map[string]func(*store){
		"all method values":   (*store).methodValues,
		"method expressions":  (*store).expressions,
		"receivers":           (*store).receivers,
		"literals":            (*store).literals,
		"literals of a turn":  (*store).perTurn,
		"nil skipped":         (*store).nilSkipped,
		"backward":            (*store).backward,
		"variable replaced":   (*store).replaced,
		"slice in a variable": (*store).inVariable,
		"slice passed":        (*store).passed,
		"slice returned":      (*store).returned,
		"one caller followed": (*store).listedMany,
		"one return followed": (*store).returnedFirst,
		"no functions":        (*store).listedNone,
	}, ends)
}

func stopsAtSecond(s *store) bool { return !modelcheck.Done("a") || s.trace == 12 }

// The loop that stops at the function that handles the work runs no later
// one, and the loop that does not stop breaks that rule.
func TestALoopThatDoesNotStopBreaksTheRule(t *testing.T) {
	check(second, one((*store).packageFunctions), "StopsAtSecond", stopsAtSecond).Verify(t, "")
	check(second, one((*store).keepsGoing), "StopsAtSecond", stopsAtSecond).ExpectViolation(t, "", "StopsAtSecond")
}

// A call of an element runs what the slice holds when Go reads the element.
func TestACallOfAnElement(t *testing.T) {
	scenariotest.AsGo(t, fresh, map[string]func(*store){
		"by index":    (*store).byIndex,
		"index moves": (*store).indexMoves,
		"deferred":    (*store).deferred,
	}, ends)
}

// A slice changed before or during the loop runs what Go runs, where a
// literal lists every function it comes to hold.
func TestASliceChangedAroundTheLoop(t *testing.T) {
	scenariotest.AsGo(t, fresh, map[string]func(*store){
		"elements swapped":              (*store).swapped,
		"variable assigned":             (*store).assigned,
		"append during the loop":        (*store).appendedDuring,
		"same method, another receiver": (*store).otherReceiver,
		"same literal, another capture": (*store).otherCapture,
	}, ends)
	scenariotest.AsGo(t, hooked, map[string]func(*store){
		"field":       (*store).runHooks,
		"field reset": (*store).resetHooks,
	}, ends)
}

// Another caller may change an element before this one reads it, or after.
func TestAnotherCallerChangesAnElement(t *testing.T) {
	before, after := hooked(), hooked()
	before.swapHook()
	before.runLocked()
	after.runLocked()
	after.swapHook()
	if before.trace != 11 || after.trace != 12 {
		t.Fatalf("Go gives %d and %d", before.trace, after.trace)
	}
	actors := map[string]func(*store){"a": (*store).runLocked, "b": (*store).swapHook}
	check(hooked, actors, "Either", func(s *store) bool { return !modelcheck.Done("a") || s.trace == 11 || s.trace == 12 }).Verify(t, "")
	check(hooked, actors, "Not11", func(s *store) bool { return s.trace != 11 }).ExpectViolation(t, "", "Not11")
	check(hooked, actors, "Not12", func(s *store) bool { return s.trace != 12 }).ExpectViolation(t, "", "Not12")
}

// A stub stands in for a function of the slice, as it does for a direct
// call.
func TestAStubStandsInForAnElement(t *testing.T) {
	stubbed := func(name string, rule func(*store) bool) modelcheck.Scenario[*store] {
		c := check(fresh, one((*store).packageFunctions), name, rule)
		c.Stubs = map[string]any{"handSecond": func(_ context.Context, s *store, work dispatchWork) (bool, error) {
			s.trace = s.trace*10 + work.id + 6
			return false, nil
		}}
		return c
	}
	stubbed("Stubbed", func(s *store) bool { return !modelcheck.Done("a") || s.trace == 173 }).Verify(t, "")
	stubbed("Unstubbed", func(s *store) bool { return !modelcheck.Done("a") || s.trace == 123 }).ExpectViolation(t, "", "Unstubbed")
}

// A nil element, and an index past the end, stop the program where Go's do.
func TestAnElementThatStopsTheProgram(t *testing.T) {
	for name, stop := range map[string]struct {
		run   func(*store)
		want  string
		trace int
	}{
		"nil":          {(*store).nilElement, "invalid memory address or nil pointer dereference", 1},
		"past the end": {(*store).pastTheEnd, "index out of range [2] with length 2", 12},
	} {
		t.Run(name, func(t *testing.T) {
			s := fresh()
			func() {
				defer func() {
					if got := fmt.Sprint(recover()); !strings.Contains(got, stop.want) || s.trace != stop.trace {
						t.Fatalf("Go stops with %q after %d", got, s.trace)
					}
				}()
				stop.run(s)
			}()
			stopped := scenariotest.Panic(t, check(fresh, one(stop.run), "Any", func(s *store) bool { return true }), "")
			if got := stopped.State["fatal error"]; !strings.Contains(got, stop.want) {
				t.Errorf("want %q, got %q", stop.want, got)
			}
			if got, want := stopped.State["goHeap"], fmt.Sprintf("trace |-> %d,", stop.trace); !strings.Contains(got, want) {
				t.Errorf("want %q, got %s", want, got)
			}
		})
	}
}

// A function that reached the slice another way than from a literal ends
// the check where it is called.
func TestAFunctionNoLiteralListsEndsTheCheck(t *testing.T) {
	const want = "the check knows a function a slice holds only where a slice literal lists the function itself, so list it there, or call it by its name"
	always := func(s *store) bool { return true }
	for name, run := range map[string]func(*store){
		"stored":           (*store).stored,
		"stored, by index": (*store).storedByIndex,
		"stored elsewhere": (*store).storedElsewhere,
		"appended":         (*store).appended,
		"appended, passed": (*store).appendedMany,
		"variadic":         (*store).listed,
	} {
		t.Run(name, func(t *testing.T) {
			stopped := scenariotest.Unfinished(t, check(fresh, one(run), "Any", always), "")
			if !strings.Contains(stopped.Reason, want) {
				t.Errorf("want %q, got: %s", want, stopped.Reason)
			}
		})
	}
	actors := map[string]func(*store){"a": (*store).runLocked, "b": (*store).storeHook}
	stopped := scenariotest.Unfinished(t, check(hooked, actors, "Any", always), "")
	if !strings.Contains(stopped.Reason, want) {
		t.Errorf("want %q, got: %s", want, stopped.Reason)
	}
}

// A call of an element of a slice the check cannot follow is refused,
// naming the slice.
func TestAnElementOfAnUnfollowedSliceIsRefused(t *testing.T) {
	_, err := check(fresh, one((*store).appendedByIndex), "Any", func(s *store) bool { return true }).Generate("X")
	if want := "runs[2] is a call through a value that holds a function, and the check cannot tell which function it runs: append(runs, s.three) gives it, and the check follows a function only out of a function of the package or a stub. The check knows a function a slice holds only where a slice literal lists the function itself, so list it there, or call it by its name"; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("want %q, got: %v", want, err)
	}
}

// Where an element holds a function no literal lists, the check must not run
// a listed one in its place, or take it to do nothing: it ends, or is refused.
func TestAnUnseenFunctionIsNotTakenForAListedOne(t *testing.T) {
	for name, form := range map[string]struct {
		run  func(*store)
		want string
	}{
		"library function for a cancel":        {(*store).released, "runs[0] may come out of a slice, which may hold a function another package gave that no slice literal lists, which may change what it is given"},
		"library function, taken back":         {(*store).takenBack, "end may come out of a slice, which may hold a function another package gave that no slice literal lists, which may change what it is given"},
		"library function, method that writes": {(*store).releasedQuiet, "runs[0] may come out of a slice, which may hold a function another package gave that no slice literal lists, which may run the Error of what it is given"},
		"clock, by index":                      {(*store).asked, "the value holds a function the check did not see the package make"},
		"clock, by range":                      {(*store).askedByRange, "the value holds a function the check did not see the package make"},
		"function a library runs, by range":    {(*store).searchedStored, "the value holds a function the check did not see the package make"},
		"function a library runs, by element":  {(*store).searchedByIndex, "the value holds a function the check did not see the package make"},
		"copied into the slice":                {(*store).copied, "the value holds a function the check did not see the package make"},
	} {
		t.Run(name, func(t *testing.T) {
			stopped := scenariotest.Unfinished(t, check(fresh, one(form.run), "Any", func(*store) bool { return true }), "")
			if !strings.Contains(stopped.Reason, form.want) {
				t.Errorf("want %q, got: %s", form.want, stopped.Reason)
			}
		})
	}
	// In Go each of them changes the store.
	for name, ran := range map[string]func(*store) bool{
		"released":   func(s *store) bool { s.released(); return s.trace == 1 },
		"taken back": func(s *store) bool { s.takenBack(); return s.trace == 1 },
		"asked":      func(s *store) bool { s.asked(); return s.failed },
		"searched":   func(s *store) bool { s.searchedStored(); return s.handed },
	} {
		if !ran(fresh()) {
			t.Errorf("Go does not run the function stored: %s", name)
		}
	}
	scenariotest.AsGo(t, fresh, map[string]func(*store){"listed only": (*store).searched, "cancels": (*store).cancels, "function that is no cancel": (*store).counted, "part of a slice": (*store).resliced, "package variable": (*store).marked}, ends)
}

// The check does not run a method of an object a library made out of a slice.
// The element may hold the same method of an object the scenario shares, or of
// a nil one, which stops the program.
func TestAMethodOfALibraryObjectInASliceEndsTheCheck(t *testing.T) {
	for name, run := range map[string]func(*prober){"made": (*prober).made, "nil": (*prober).madeOfNone, "shared": (*prober).sharedByRange} {
		t.Run(name, func(t *testing.T) {
			s := modelcheck.Scenario[*prober]{Setup: newProber, Actors: map[string]func(*prober){"a": run}, Rules: map[string]func(*prober) bool{"Any": func(p *prober) bool { return true }}}
			stopped := scenariotest.Unfinished(t, s, "")
			if want := "a method of another package, which a scenario check does not call through a value yet"; !strings.Contains(stopped.Reason, want) {
				t.Errorf("want %q, got: %s", want, stopped.Reason)
			}
		})
	}
}

func TestAPackageVariableThatHoldsASliceOfMethodExpressionsIsRefused(t *testing.T) {
	_, err := check(fresh, one((*store).tabled), "Any", func(*store) bool { return true }).Generate("X")
	if err == nil || !strings.Contains(err.Error(), "steps is ") {
		t.Errorf("want a refusal that names steps, got: %v", err)
	}
}

// A cancel that is called through a value that may be another library's function
// still gives its context a cause, which the check does not keep.
func TestACauseGivenThroughAValueThatMayBeACancel(t *testing.T) {
	for name, run := range map[string]func(*store){"element": (*store).caused, "variable": (*store).causedByEither} {
		t.Run(name, func(t *testing.T) {
			s := fresh()
			run(s)
			if !s.failed {
				t.Fatal("Go gives the context no cause")
			}
			stopped := scenariotest.Unfinished(t, check(fresh, one(run), "NoCause", func(s *store) bool { return !s.failed }), "")
			if want := "the check does not know which one context.Cause gives back"; !strings.Contains(stopped.Reason, want) {
				t.Errorf("want %q, got: %s", want, stopped.Reason)
			}
		})
	}
}
