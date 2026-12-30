package afterfunc

import (
	"strconv"
	"testing"
	"time"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

// Where the caller waits for the function before it stops or resets the
// timer, the order is fixed, and the model ends as Go does.
func TestATimerTheCallerWaitsOnEndsAsInGo(t *testing.T) {
	scenariotest.AsGo(t, fresh, map[string]func(*box){
		"fire before Stop": (*box).fireFirst,
		"Reset after fire": (*box).resetAfterFire,
	}, func(b *box) string {
		return "Box.fired = " + scenariotest.Bool(b.fired) + " /\\ Box.stopped = " + scenariotest.Bool(b.stopped) + " /\\ Box.reset = " + scenariotest.Bool(b.reset) + " /\\ Box.n = " + strconv.Itoa(b.n)
	})
}

// Stop before the function runs reports true, and the function never runs
// after; the function may also run first, at the lock between, as no clock
// says when the hour has passed. Go, an hour away, stops it first.
func TestStopBeforeFireMeansTheFunctionNeverRuns(t *testing.T) {
	b := fresh()
	b.stopFirst()
	if !b.stopped || b.fired {
		t.Fatalf("Go: stopped %v, fired %v", b.stopped, b.fired)
	}
	scenariotest.Verify(t, fresh, (*box).stopFirst, "StoppedNeverRuns", func(b *box) bool { return !b.stopped || !b.fired })
	scenariotest.Breaks(t, fresh, (*box).stopFirst, "NeverStopped", func(b *box) bool { return !modelcheck.Done("a") || !b.stopped })
	scenariotest.Breaks(t, fresh, (*box).stopFirst, "AlwaysStopped", func(b *box) bool { return !modelcheck.Done("a") || b.stopped })
}

// Reset on a timer that has not fired reports true and keeps one run, so
// the Stop after it reports true too where the function has not run. The
// timer may also expire first, as no clock says when the hour has passed:
// then Reset reports false and arms the timer again, though the function
// may not have run yet.
func TestResetOnAPendingTimerKeepsOneRun(t *testing.T) {
	b := fresh()
	b.resetPending()
	if !b.reset || !b.stopped || b.n != 0 {
		t.Fatalf("Go: reset %v, stopped %v, n %d", b.reset, b.stopped, b.n)
	}
	// Reset and Stop both true: the function never ran.
	scenariotest.Verify(t, fresh, (*box).resetPending, "PendingThroughout", func(b *box) bool { return !modelcheck.Done("a") || !(b.reset && b.stopped) || b.n == 0 })
	// Reset reports false once the timer expired, which may be before the
	// function has changed anything.
	scenariotest.Breaks(t, fresh, (*box).resetPending, "FalseOnlyAfterARun", func(b *box) bool { return !modelcheck.Done("a") || b.reset || b.n >= 1 })
	scenariotest.Breaks(t, fresh, (*box).resetPending, "NeverReset", func(b *box) bool { return !modelcheck.Done("a") || !b.reset })
}

// A Reset that would start more goroutines than the check allows for one
// AfterFunc ends the check, with the reason.
func TestTooManyResetsStop(t *testing.T) {
	scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, (*box).resetMany, "Any", func(b *box) bool { return b.n >= 0 }), "",
		"this timer's Reset would start more than 4 goroutines")
}

// Reset on a timer Setup started runs its function again, from the actor
// that resets it.
func TestResetOnATimerSetupStartedRunsItAgain(t *testing.T) {
	b := freshTimed()
	b.resetSetupTimer()
	if b.n != 2 || b.reset {
		t.Fatalf("Go: n %d, reset %v", b.n, b.reset)
	}
	scenariotest.Verify(t, freshTimed, (*box).resetSetupTimer, "RanTwice", func(b *box) bool { return !modelcheck.Done("a") || b.n == 2 })
}

// The channel of a timer AfterFunc made is nil.
func TestATimerAfterFuncMadeHasANilChannel(t *testing.T) {
	scenariotest.Verify(t, fresh, (*box).readC, "NilC", func(b *box) bool { return !modelcheck.Done("a") || b.nilC })
}

// A Stop a type gets from a *time.Timer it embeds is refused.
func TestAStopFromAnEmbeddedTimerIsRefused(t *testing.T) {
	scenariotest.Refused(t, scenariotest.One(fresh, (*box).stopWrapped, "Any", func(b *box) bool { return true }),
		"is a method a type gets from a *time.Timer it embeds")
}

// Stop on a nil timer stops the program, as Go's does.
func TestStopOnANilTimerStops(t *testing.T) {
	scenariotest.PanicContaining(t, scenariotest.One(fresh, (*box).stopNil, "Any", func(b *box) bool { return b.n >= 0 }), "",
		"nil pointer dereference")
}

// Stop and Reset on a timer no function started stop the program, as in Go. The
// tests above hold what they do to one AfterFunc made.
func TestAZeroTimerStopsTheProgram(t *testing.T) {
	for name, test := range map[string]struct {
		run  func(*box)
		want string
	}{
		"Stop":       {(*box).stopZero, "time: Stop called on uninitialized Timer"},
		"held value": {(*box).stopHeld, "time: Stop called on uninitialized Timer"},
		"Reset":      {(*box).resetZero, "time: Reset called on uninitialized Timer"},
	} {
		t.Run(name, func(t *testing.T) {
			func() {
				defer func() {
					if got := recover(); got != test.want {
						t.Fatalf("Go: %v", got)
					}
				}()
				test.run(fresh())
			}()
			scenariotest.PanicWithPrefix(t, scenariotest.One(fresh, test.run, "Any", func(b *box) bool { return b.n >= 0 }), "", "panic: "+test.want)
		})
	}
}

// A timer AfterFunc made, given to a call outside the package as itself or
// inside a struct, is refused: the call may reset it, which the check
// would not see. A stub for the call stands in for it.
func TestATimerGivenOutsideIsRefused(t *testing.T) {
	b := fresh()
	b.rearmElsewhere()
	if b.n != 2 {
		t.Fatalf("Go runs it %d times", b.n)
	}
	for _, run := range []func(*box){(*box).rearmElsewhere, (*box).rearmHeld, (*box).rearmByMethod} {
		scenariotest.Refused(t, scenariotest.One(fresh, run, "AtMostOnce", func(b *box) bool { return b.n <= 1 }),
			"which may hold a timer time.AfterFunc made, whose Stop or Reset the call may run")
	}
	stubbed := scenariotest.One(fresh, (*box).rearmElsewhere, "Any", func(b *box) bool { return b.n >= 0 })
	stubbed.Stubs = map[string]any{"lib.Rearm": func(*time.Timer) {}}
	if _, err := stubbed.Generate("X"); err != nil {
		t.Errorf("want a stub to stand in, got: %v", err)
	}
}

// A library value whose own timers sit in fields the package cannot set
// is no timer of AfterFunc's.
func TestALibraryValueWithTimersOfItsOwnReads(t *testing.T) {
	scenariotest.Verify(t, fresh, (*box).closeIdle, "Closed", func(b *box) bool { return !modelcheck.Done("a") || b.stopped })
}
