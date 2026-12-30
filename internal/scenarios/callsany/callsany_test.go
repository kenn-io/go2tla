package callsany

import (
	"strings"
	"testing"
	"time"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

const untrackedCallback = "which the call may run, and the check does not follow"

func always(t *tally) bool { return true }

// A function of another package of the module that runs the function it is
// given only while it runs, given a literal that only logs its own
// parameters through a logger it checks for nil, reads as a call outside
// the package: its result is made up, and the runs change nothing.
func TestAHarmlessFunctionRunDuringTheCallReads(t *testing.T) {
	checkUntrackedResult(t, (*tally).logNames)
}

// A function of another package of the module that runs the function it is
// given only while it runs, given a literal that reaches nothing outside
// itself, reads as a call outside the package: its result is made up, and
// the runs change nothing. So does one that passes the function on to
// itself, as a walk of a tree of errors does.
func TestASelfContainedFunctionRunDuringTheCallReads(t *testing.T) {
	checkUntrackedResult(t, (*tally).mapNames)
	checkUntrackedResult(t, (*tally).everyMissing)
}

func checkUntrackedResult(t *testing.T, run func(*tally)) {
	t.Helper()
	g := fresh()
	run(g)
	if g.n != 2 || !g.done {
		t.Fatalf("Go gives n=%d, done=%t", g.n, g.done)
	}
	scenariotest.Verify(t, fresh, run, "Done", func(g *tally) bool { return !modelcheck.Done("a") || g.done })
	scenariotest.Breaks(t, fresh, run, "NotDone", func(g *tally) bool { return !modelcheck.Done("a") || !g.done })
	scenariotest.Breaks(t, fresh, run, "Two", func(g *tally) bool { return !modelcheck.Done("a") || g.n == 2 })
}

// A function that does more than log its own parameters through a logger
// it checks for nil, or that is not given as a literal, one the call
// keeps, starts a goroutine with, keeps in a literal or passes to another
// object, and a method with a pointer receiver on a value the box holds,
// are refused. So is a literal that writes the box or a variable of its
// function, calls a function of the package, calls a method of an
// interface a type of the package implements, hands a library a function
// or a value of the package, or an error it is given, which may be one of
// the package's, or gives that error back, under its own name or one a
// type assertion or a type switch binds, takes back out of a context what its maker put there, or
// may stop the program, as a division by a length or an index into a name
// does, and a walk that keeps what it passes on to itself.
func TestWhatTheCheckCannotFollowIsRefused(t *testing.T) {
	g := fresh()
	before := errorCalls
	g.reportSprinted()
	g.visitCleared()
	g.reportReturned()
	g.reportSwitched()
	if errorCalls-before != 4 || g.buf[0] != 0 {
		t.Fatalf("Go formats the failure %d times and leaves the byte %d", errorCalls-before, g.buf[0])
	}
	for _, run := range []func(*tally){
		(*tally).countNames, (*tally).logUnguarded, (*tally).logCaptured, (*tally).logVia,
		(*tally).logPackage, (*tally).logGiven, (*tally).logOutcome, (*tally).logAll, (*tally).logReassigned,
		(*tally).keep, (*tally).later, (*tally).wrap, (*tally).pass, (*tally).sweep,
		(*tally).visitWrapped, (*tally).mapCounted, (*tally).mapLocal, (*tally).mapPackage,
		(*tally).everyFormatted, (*tally).everyKept,
		(*tally).mapDivided, (*tally).mapIndexed, (*tally).mapShouted, (*tally).mapSunk,
		(*tally).reportSprinted, (*tally).visitCleared, (*tally).reportReturned,
		(*tally).reportAsserted, (*tally).reportSwitched,
	} {
		scenariotest.Refused(t, scenariotest.One(fresh, run, "Any", always), untrackedCallback)
	}
	scenariotest.Refused(t, scenariotest.One(fresh, (*tally).countOn, "Any", always),
		"is called on t.count, a value the scenario holds, through a pointer")
}

// A library given a clock it keeps, every function of which only reads
// the time, reads as a call outside the package; one that counts its
// reads in the box, or steps a time it holds, is refused.
func TestALibraryThatKeepsAClockReads(t *testing.T) {
	g := fresh()
	g.withClock()
	if g.manager == nil || !g.done {
		t.Fatal("Go makes no manager")
	}
	for _, run := range []func(*tally){(*tally).withClock, (*tally).withNow, (*tally).withReal} {
		scenariotest.Verify(t, fresh, run, "Done", func(g *tally) bool { return !modelcheck.Done("a") || g.done })
		scenariotest.Breaks(t, fresh, run, "NotDone", func(g *tally) bool { return !modelcheck.Done("a") || !g.done })
	}
	// A method value of an interface, which the check reads nowhere, a
	// library with no default for nil, given a clock or nil, and one whose
	// default may itself be nil, are refused.
	scenariotest.Refusals(t, fresh, "Any", always, []scenariotest.Refusal[*tally]{
		{(*tally).withNilClock, "c.Now is a method value of an interface"},
		{(*tally).withInterface, "c.Now is a method value of an interface"},
		{(*tally).withKeeper, untrackedCallback},
		{(*tally).withNilKeeper, "rows.NewKeeper is given a nil clock"},
		{(*tally).withLoose, untrackedCallback},
		{(*tally).withHolder, "rows.NewHolder"},
		{(*tally).useWrapped, untrackedCallback},
	})
	// A stub for time.Now, or for a clock's method, may do anything, so the
	// clock is refused.
	for _, test := range []struct {
		run  func(*tally)
		stub string
		f    any
	}{
		{(*tally).withNow, "time.Now", func() time.Time { return time.Time{} }},
		{(*tally).withReal, "realClock.Now", func(realClock) time.Time { return time.Time{} }},
		{(*tally).withReal, "time.Now", func() time.Time { return time.Time{} }},
	} {
		check := scenariotest.One(fresh, test.run, "Any", always)
		check.Stubs = map[string]any{test.stub: test.f}
		if _, err := check.Generate("X"); err == nil || !strings.Contains(err.Error(), untrackedCallback) {
			t.Errorf("want %s stubbed refused, got: %v", test.stub, err)
		}
	}
	// A clock set where the check did not see ends the check.
	counting := scenariotest.One(freshCounting, (*tally).withClock, "Any", always)
	scenariotest.Unfinished(t, counting, "")
	for _, run := range []func(*tally){(*tally).withCounting, (*tally).withStepper} {
		scenariotest.Refused(t, scenariotest.One(fresh, run, "Any", always),
			untrackedCallback)
	}
}

// A value method called through a nil pointer stops the program before it
// runs anything, as Go's dereference does; through a pointer to a value it
// reads the value.
func TestAValueMethodThroughANilPointerStops(t *testing.T) {
	scenariotest.PanicContaining(t, scenariotest.One(fresh, (*tally).visitNil, "Any", always), "",
		"invalid memory address or nil pointer dereference")
	scenariotest.Verify(t, fresh, (*tally).visitCell, "Ran", func(g *tally) bool { return !modelcheck.Done("a") || g.n == 1 })
}
