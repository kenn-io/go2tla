package anyheld

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func unasked(f *failing) bool { return f.n == 0 }
func undone(f *failing) bool  { return !modelcheck.Done("a") || !f.done }

// The model keeps no cause, so it would skip what the code does with one.
func TestAskingForACauseTheCodeGaveStops(t *testing.T) {
	for name, run := range map[string]func(*failing){
		"cancel":              (*failing).cancel,
		"deferred cancel":     (*failing).cancelDeferred,
		"cause of a timeout":  (*failing).timeout,
		"cause of a deadline": (*failing).deadline,
		"compared":            (*failing).compared,
	} {
		t.Run(name, func(t *testing.T) {
			if f := scenariotest.Run(t, breaks, run); f.n != 1 {
				t.Fatalf("Go counts %d", f.n)
			}
			scenariotest.UnfinishedBecause(t, scenariotest.One(breaks, run, "Unasked", unasked), "",
				"the check does not know which one context.Cause gives back: add a stub for context.Cause")
		})
	}
	for name, run := range map[string]func(*failing){"unread": (*failing).unread, "uncaused": (*failing).uncaused} {
		t.Run(name, func(t *testing.T) {
			if f := scenariotest.Run(t, breaks, run); f.n != 0 {
				t.Fatalf("Go counts %d", f.n)
			}
			scenariotest.Verify(t, breaks, run, "Unasked", unasked)
			scenariotest.Breaks(t, breaks, run, "Undone", undone)
		})
	}
}

// The model makes up what recover gives, so it does not run the method that Go
// runs.
func TestAnErrorThatWritesStopsWhereAPanicIsRecovered(t *testing.T) {
	const recovers = "The code that recovers the panic may "
	for name, form := range map[string]struct {
		run  func(*failing)
		want string
	}{
		"recover":              {(*failing).recovered, "the panic holds a value of type broken. " + recovers + "run broken.Error, which stores into *b.at"},
		"recover after a call": {(*failing).recoveredFromCall, "the panic holds a value of type broken. " + recovers + "run broken.Error"},
		"joined":               {(*failing).recoveredJoined, "the panic holds an error that wraps a value of type broken. " + recovers + "run broken.Error"},
		"in a field":           {(*failing).recoveredInside, "the panic holds a value of type *fs.PathError, which holds an interface. " + recovers + "find a broken in it, and broken.Error stores into *b.at"},
	} {
		t.Run(name, func(t *testing.T) {
			if f := scenariotest.Run(t, breaks, form.run); f.n != 1 {
				t.Fatalf("Go runs the method %d times", f.n)
			}
			scenariotest.UnfinishedBecause(t, scenariotest.One(breaks, form.run, "Unasked", unasked), "", form.want)
			// The same calls read with an error that only reads.
			scenariotest.Verify(t, reads, form.run, "Unasked", unasked)
			scenariotest.Breaks(t, reads, form.run, "Undone", undone)
		})
	}
}

func TestATextThatWritesStopsWhereAPanicIsRecovered(t *testing.T) {
	// Two panics may have one message and hold values of two types.
	for name, run := range map[string]func(*failing){"one": (*failing).recoveredText, "one of two": (*failing).recoveredEither} {
		t.Run(name, func(t *testing.T) {
			if f := scenariotest.Run(t, reads, run); f.n != 1 {
				t.Fatalf("Go runs the method %d times", f.n)
			}
			scenariotest.UnfinishedBecause(t, scenariotest.One(reads, run, "Unasked", unasked), "",
				"the panic holds a value of type word. The code that recovers the panic may run word.String, which stores into words")
		})
	}
}

// The panic that runs decides, whatever another with its message holds.
func TestARecoveredPanicIsJudgedByTheValueItHolds(t *testing.T) {
	calm := func() *failing { return &failing{} }
	if f := scenariotest.Run(t, calm, (*failing).recoveredEither); f.n != 0 {
		t.Fatalf("Go runs the method %d times", f.n)
	}
	scenariotest.Verify(t, calm, (*failing).recoveredEither, "Unasked", unasked)
	scenariotest.Breaks(t, calm, (*failing).recoveredEither, "Undone", undone)
}

// A function another package gave may run a method of what it is given.
func TestAnErrorGivenToAFunctionOfAnotherPackageIsJudged(t *testing.T) {
	if f := scenariotest.Run(t, reads, (*failing).report); f.n != 1 {
		t.Fatalf("Go runs the method %d times", f.n)
	}
	scenariotest.UnfinishedBecause(t, scenariotest.One(reads, (*failing).report, "Unasked", unasked), "",
		"which may run the Error of what it is given", "a loud, which stores into words")
	scenariotest.Verify(t, reads, (*failing).reportFlat, "Unasked", unasked)
	scenariotest.Breaks(t, reads, (*failing).reportFlat, "Undone", undone)
}

// Go reads what a cause is made of where it is given.
func TestMakingACauseMayStopTheProgram(t *testing.T) {
	message := scenariotest.GoPanic(t, reads(), (*failing).noText)
	scenariotest.PanicWithPrefix(t, scenariotest.One(reads, (*failing).noText, "Unasked", unasked), "", message[:len("panic: runtime error: invalid memory address")])
}

// Nothing gets back the value of a panic that stops the program, so the check
// still reports the crash.
func TestAPanicNothingRecoversIsStillReported(t *testing.T) {
	scenariotest.PanicContaining(t, scenariotest.One(breaks, (*failing).crash, "Unasked", unasked), "", "panic: ")
}
