package inits

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func stores42(b *box) bool { return !modelcheck.Done("a") || b.out == 42 }

func checkStored(t *testing.T, run, control func(*box)) {
	t.Helper()
	b, c := fresh(), fresh()
	run(b)
	control(c)
	if b.out != 42 || c.out == 42 {
		t.Fatalf("Go gives %d and %d", b.out, c.out)
	}
	scenariotest.Verify(t, fresh, run, "Stored", stores42)
	scenariotest.Breaks(t, fresh, control, "Stored", stores42)
}

// A package variable holds what its initializer gives, in Go's order: one
// that reads another is initialized after it.
func TestAnInitializerRunsInGosOrder(t *testing.T) {
	checkStored(t, (*box).readDerived, (*box).readDerivedControl)
}

// An initializer that calls a function of the package makes an object
// the package's code then changes, as a default sink.
func TestAnInitializerMakesAnObject(t *testing.T) {
	// The checker initializes the package afresh for each model. Give
	// the two real callers that same starting state, including on repeats.
	before := sink.n
	t.Cleanup(func() { sink.n = before })
	b, c := fresh(), fresh()
	b.addToDefault()
	sink.n = before
	c.addToDefaultControl()
	if b.out != 42 || c.out != 41 {
		t.Fatalf("Go gives %d and %d, want 42 and 41", b.out, c.out)
	}
	scenariotest.Verify(t, fresh, (*box).addToDefault, "Stored", stores42)
	scenariotest.Breaks(t, fresh, (*box).addToDefaultControl, "Stored", stores42)
}

// An initializer may call outside the package: what it gives is made up
// as any outside result is, so both names are taken.
func TestAnInitializerMayCallOutside(t *testing.T) {
	either := func(b *box) bool { return !modelcheck.Done("a") || b.out == 1 || b.out == 2 }
	scenariotest.Verify(t, fresh, (*box).readHost, "Either", either)
	scenariotest.Breaks(t, fresh, (*box).readHost, "Named", func(b *box) bool { return !modelcheck.Done("a") || b.out == 2 })
	scenariotest.Breaks(t, fresh, (*box).readHost, "Unnamed", func(b *box) bool { return !modelcheck.Done("a") || b.out == 1 })
}

// An initializer the check cannot read refuses only a scenario that
// reads its variable.
func TestAnUnreadInitializerRefusesNothingElse(t *testing.T) {
	if _, err := scenariotest.One(fresh, (*box).readDerived, "Stored", stores42).Generate("X"); err != nil {
		t.Fatalf("a scenario that never reads weird is refused: %v", err)
	}
	scenariotest.Refused(t, scenariotest.One(fresh, (*box).readWeird, "Stored", stores42),
		"complex128")
}

// The stubs below read variables initialization sets, which no function
// Setup or a caller reaches reads: retries, which an init function sets to
// 3, and wait, which one sets to 42 seconds.
func stubRetries() int        { return retries + 39 }
func stubRetriesControl() int { return retries }
func stubWait() int           { return int(wait / time.Second) }
func stubWaitControl() int    { return int(wait/time.Second) - 1 }

// A stub runs in place of the function it stands in for, so the search for
// what initialization must run reads the stub: what it reads holds what Go
// leaves in it.
func TestAStubReadsWhatInitializationGives(t *testing.T) {
	for _, test := range []struct {
		name          string
		stub, control func() int
	}{
		{"an init function", stubRetries, stubRetriesControl},
		{"another package's type", stubWait, stubWaitControl},
	} {
		t.Run(test.name, func(t *testing.T) {
			if test.stub() != 42 || test.control() == 42 {
				t.Fatalf("Go gives %d and %d", test.stub(), test.control())
			}
			check := scenariotest.One(fresh, (*box).viaStub, "Stored", stores42)
			check.Stubs = map[string]any{"count": test.stub}
			check.Verify(t, "")
			check.Stubs = map[string]any{"count": test.control}
			check.ExpectViolation(t, "", "Stored")
		})
	}
}

// An init function that sets a package variable runs after the
// initializers, as Go runs it, so the variable holds what init left.
func TestAnInitFunctionRuns(t *testing.T) {
	checkStored(t, (*box).readMode, (*box).readModeControl)
}

// An init function that only reads a variable does not change it, so it
// does not run, and code it holds that the check cannot read refuses
// nothing.
func TestAnInitThatOnlyReadsDoesNotRun(t *testing.T) {
	checkStored(t, (*box).readGreeting, (*box).readGreetingControl)
}

// An initializer whose result nothing reads still runs where it changes a
// variable the scenario reads; one call gives every variable of its
// initializer; Setup's own function may make a package variable too; and
// init functions run in the order of their files' names.
func TestWhatInitializationChanges(t *testing.T) {
	for _, test := range []struct {
		name         string
		run, control func(*box)
	}{
		{"an initializer of _", (*box).readHits, (*box).readHitsControl},
		{"one of two results", (*box).readFirst, (*box).readFirstControl},
		{"Setup's function as an initializer", (*box).readDefaultBox, (*box).readDefaultBoxControl},
		{"init functions by file", (*box).readOrder, (*box).readOrderControl},
		{"init through a copy of a pointer", (*box).readAliased, (*box).readAliasedControl},
		{"a struct of values init only reads", (*box).readLimits, (*box).readLimitsControl},
		{"a constant changed by an initializer of _", (*box).readPlain, (*box).readPlainControl},
		{"an init through a result given with the one read", (*box).readOwned, (*box).readOwnedControl},
		{"a function an initializer hands on", (*box).readTally, (*box).readTallyControl},
		{"an initializer of _ through a result given with the one read", (*box).readLeft, (*box).readLeftControl},
		{"an atomic init sets", (*box).readStarted, (*box).readStartedControl},
		{"another package's type init sets", (*box).readWait, (*box).readWaitControl},
		{"an explicit instance of a generic function", (*box).readGeneric, (*box).readGenericControl},
		{"a call on an interface runs only methods that implement it", (*box).readSpeaker, (*box).readSpeakerControl},
		{"a package variable that holds a function", (*box).readWaitSeconds, (*box).readWaitSecondsControl},
		{"an init that changes a variable through a call on an interface", (*box).readKnobbed, (*box).readKnobbedControl},
		{"an init through a variable declared as the one read", (*box).readOrigin, (*box).readOriginControl},
		{"a function given with the one read", (*box).readState, (*box).readStateControl},
	} {
		t.Run(test.name, func(t *testing.T) {
			checkStored(t, test.run, test.control)
		})
	}
}

// A goroutine started while the package initializes is refused: the model
// would start it only after Setup.
func TestAGoroutineDuringInitializationIsRefused(t *testing.T) {
	scenariotest.Refused(t, scenariotest.One(fresh, (*box).readWorker, "Stored", stores42),
		"runs while the package initializes, before Setup")
}

// An init function that changes a variable of values through a slice of it
// or a method with a pointer receiver runs, and the model refuses what it
// cannot read there rather than read the variable as declared. One that
// only reads an array does not run.
func TestAnInitTheModelCannotReadIsRefused(t *testing.T) {
	scenariotest.Refusals(t, fresh, "Stored", stores42, []scenariotest.Refusal[*box]{
		{(*box).readDigits, "a slice of the array digits"},
		{(*box).readMeter, "meter.raise calls a method with a pointer receiver"},
		{(*box).readDial, "dial.lift calls a method with a pointer receiver"},
		{(*box).readHeld, "drop is a package variable declared with the results of one call"},
		{(*box).readHeaders, "defaults is a package variable whose first value, headers, a scenario check does not read"},
		{(*box).readStock, "initialization may change view here, a variable of type sort.IntSlice"},
	})
	b := fresh()
	(*box).readSpare(b)
	if b.out != 42 {
		t.Fatalf("Go gives %d", b.out)
	}
	scenariotest.Verify(t, fresh, (*box).readSpare, "Stored", stores42)
}

// setTestLevel is an initializer of a test file, which changes a variable
// of the package.
var _ = setTestLevel()

func setTestLevel() int {
	testLevel = 7
	return 0
}

// An initializer of a test file is not the package's code, so a scenario
// reads testLevel as the package declares it, and is not refused for it.
func TestATestInitializerIsNotThePackages(t *testing.T) {
	scenariotest.Verify(t, fresh, (*box).readTestLevel, "Stored", stores42)
}

// Independent variable initializers and init functions run in file order
// even when the scenario names the later file.
func TestInitializationRunsInFileOrder(t *testing.T) {
	path := scenariotest.Contract(t, "Order",
		"EXTENDS GoData\nStored == GoDone(\"a\") => goHeap[goRoot][\"out\"] = 42\n", "INVARIANT Stored")
	check := modelcheck.SourceScenario{Setup: "fresh"}
	for _, file := range []string{"order_a.go", "order_z.go"} {
		abs, err := filepath.Abs(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{file, abs} {
			check.File = name
			check.Actors = map[string]string{"a": "orderRead"}
			check.Verify(t, path)
			check.Actors = map[string]string{"a": "orderReadControl"}
			check.ExpectViolation(t, path, "Stored")
		}
	}
	b, c := fresh(), fresh()
	readRegistrations(b)
	readReversed(c)
	if b.out != 42 || c.out == 42 {
		t.Fatalf("Go registered in order %d", registrations)
	}
	check.Actors = map[string]string{"a": "readRegistrations"}
	check.Verify(t, path)
	check.Actors = map[string]string{"a": "readReversed"}
	check.ExpectViolation(t, path, "Stored")
}

// A call through an interface runs the method of the type it holds, not
// a stub for that method, so what the method reads holds what
// initialization left in it.
func TestAnInterfaceCallReadsTheMethodNotItsStub(t *testing.T) {
	b, c := fresh(), fresh()
	b.readWaiter()
	c.readWaiterControl()
	if b.out != 42 || c.out == 42 {
		t.Fatalf("Go gives %d and %d", b.out, c.out)
	}
	stub := map[string]any{"clockWait.seconds": func(clockWait) int { return 1 }}
	check := scenariotest.One(fresh, (*box).readWaiter, "Stored", stores42)
	check.Stubs = stub
	check.Verify(t, "")
	control := scenariotest.One(fresh, (*box).readWaiterControl, "Stored", stores42)
	control.Stubs = stub
	control.ExpectViolation(t, "", "Stored")
}

// A stub for a function variable of another package runs where code calls
// it, so the search reads it: what it reads holds what initialization left.
func TestAStubForASeamOfAnotherPackageIsRead(t *testing.T) {
	check := scenariotest.One(fresh, (*box).viaHook, "Stored", stores42)
	check.Stubs = map[string]any{"hooklib.Hook": func() int { return int(wait / time.Second) }}
	check.Verify(t, "")
	check.Stubs = map[string]any{"hooklib.Hook": func() int { return int(wait/time.Second) - 1 }}
	check.ExpectViolation(t, "", "Stored")
}

func TestInitAndCallerBothCallTheFunctionVariable(t *testing.T) {
	b := fresh()
	b.advanceAgain()
	defer sequence.add(-2)
	if b.out != 42 {
		t.Fatalf("Go gives %d, want 42", b.out)
	}
	scenariotest.Verify(t, fresh, (*box).advanceAgain, "Stored", stores42)
	onlyOnce := func(b *box) bool { return !modelcheck.Done("a") || b.out == 40 }
	scenariotest.Breaks(t, fresh, (*box).advanceAgain, "OnlyOnce", onlyOnce)
}

func TestInitChangesWhatAnErrorPointsTo(t *testing.T) {
	b := fresh()
	b.readProblem()
	if b.out != 42 {
		t.Fatalf("Go gives %d", b.out)
	}
	scenariotest.Verify(t, fresh, (*box).readProblem, "Stored", stores42)
	unchanged := func(b *box) bool { return !modelcheck.Done("a") || b.out == 40 }
	scenariotest.Breaks(t, fresh, (*box).readProblem, "Unchanged", unchanged)
}

func TestInitOnlyReadsASentinel(t *testing.T) {
	b := fresh()
	b.readClosed()
	if b.out != 42 {
		t.Fatalf("Go gives %d", b.out)
	}
	check := scenariotest.One(fresh, (*box).readClosed, "Stored", stores42)
	check.Verify(t, "")
	empty := func(b *box) bool { return !modelcheck.Done("a") || b.out == 0 }
	scenariotest.Breaks(t, fresh, (*box).readClosed, "Empty", empty)
}

func TestInitStubCannotReplaceASentinel(t *testing.T) {
	check := scenariotest.One(fresh, (*box).readClosed, "Stored", stores42)
	check.Stubs = map[string]any{"checkClosed": func() { errClosed = nil }}
	if _, err := check.Generate("X"); err == nil || !strings.Contains(err.Error(), "errClosed is a package variable") {
		t.Fatalf("want an assignment refusal, got %v", err)
	}
}
