package oncecalls

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func counted(t *tally) bool {
	return !modelcheck.Done("a") || !modelcheck.Done("b") || t.n == 2
}

func neverRan(t *tally) bool { return t.n != 100 }

func always(t *tally) bool { return true }

// trace.WithRegion and pprof.Do run their function once before they
// return, so a count inside it under the lock counts both callers, and a
// lock let go of between the read and the write loses one.
func TestAFunctionRunOnceRuns(t *testing.T) {
	scenariotest.Pair(fresh, (*tally).region, "Counted", counted).Verify(t, "")
	scenariotest.Pair(fresh, (*tally).regionRelocked, "Counted", counted).ExpectViolation(t, "", "Counted")
	scenariotest.Pair(fresh, (*tally).labelled, "Counted", counted).Verify(t, "")
}

// sql.Conn.Raw runs its function once and gives back the error the
// function returns, or, where it returns nil, any error. It may also fail
// before it runs the function, as on a closed connection, so a rule that
// the function ran fails.
func TestRawGivesTheFunctionsError(t *testing.T) {
	scenario := func(stop bool, name string, rule func(*conns) bool) modelcheck.Scenario[*conns] {
		setup := newConns
		if stop {
			setup = func() *conns { c := newConns(); c.stop = true; return c }
		}
		return scenariotest.One(setup, (*conns).raw, name, rule)
	}
	ran := func(c *conns) bool { return !c.done || c.n == 1 }
	scenario(false, "Ran", ran).ExpectViolation(t, "", "Ran")
	// Where it did not run the function, it gives an error.
	failed := func(c *conns) bool { return !c.done || c.n == 1 || c.failed }
	scenario(false, "Failed", failed).Verify(t, "")
	// Where the function ran, the call gives back its error.
	stopped := func(c *conns) bool { return !c.done || c.n == 0 || c.ok }
	scenario(true, "Stopped", stopped).Verify(t, "")
	scenario(false, "Stopped", stopped).ExpectViolation(t, "", "Stopped")
	// It runs at most once.
	once := func(c *conns) bool { return c.n <= 1 }
	scenario(false, "Once", once).Verify(t, "")
}

// pprof.Do gives its function the context it was given, so a value the
// context holds is found.
func TestPprofDoGivesItsContext(t *testing.T) {
	scenariotest.Pair(fresh, (*tally).labelledValue, "Counted", counted).Verify(t, "")
}

// Go reads what a call is given before the call, so an index out of range
// in the function given to context.AfterFunc, in what a method value is
// made on, or in a literal given beside a function run once stops the
// program there.
func TestWhatACallIsGivenIsRead(t *testing.T) {
	for _, run := range []func(*tally){(*tally).afterIndexed, (*tally).afterMethod, (*tally).regionNamed} {
		scenariotest.Panic(t, scenariotest.Pair(fresh, run, "Any", always), "", "index out of range [0] with length 0")
	}
}

// A deferred region runs the method value its defer statement read.
func TestADeferredRegionRunsWhatItRead(t *testing.T) {
	one := func(t *tally) bool { return !modelcheck.Done("a") || t.n == 1 }
	scenariotest.Verify(t, fresh, (*tally).regionDeferred, "One", one)
}

// A deferred Raw runs on the connection the defer statement read, so the
// check does not end on the nil the variable holds when it runs. Raw may
// still fail before it runs its function.
func TestADeferredRawRunsOnItsConnection(t *testing.T) {
	scenariotest.Verify(t, newConns, (*conns).rawDeferred, "Once", func(c *conns) bool { return c.n <= 1 })
	scenariotest.Breaks(t, newConns, (*conns).rawDeferred, "Never", func(c *conns) bool { return c.n == 0 })
}

// A function context.AfterFunc registers never runs, since a context in a
// scenario is never done. The stop function it gives returns any bool.
func TestAfterFuncNeverRuns(t *testing.T) {
	scenariotest.Pair(fresh, (*tally).afterDone, "NeverRan", neverRan).Verify(t, "")
	scenariotest.Pair(fresh, (*tally).afterRunDirectly, "NeverRan", neverRan).ExpectViolation(t, "", "NeverRan")
	notStopped := func(t *tally) bool { return !t.done || !t.stopped }
	scenariotest.Pair(fresh, (*tally).afterDone, "NotStopped", notStopped).ExpectViolation(t, "", "NotStopped")
}

// An option a library makes configures what the library is given, and
// the code around it is read.
func TestALibraryOptionIsRead(t *testing.T) {
	scenariotest.Pair(fresh, (*tally).configured, "Counted", counted).Verify(t, "")
	zero := func(t *tally) bool { return !modelcheck.Done("a") || t.n == 0 }
	scenariotest.Pair(fresh, (*tally).configured, "Zero", zero).ExpectViolation(t, "", "Zero")
}

// An option the package makes, and a function literal, may change what
// the scenario shares when the library runs them, which the check does
// not follow.
func TestAFunctionTheLibraryMayRunIsRefused(t *testing.T) {
	for _, run := range []func(*tally){(*tally).configuredOwn, (*tally).runs} {
		scenariotest.Refused(t, scenariotest.Pair(fresh, run, "Any", always),
			"which the call may run, and the check does not follow")
	}
}
