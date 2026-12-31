package recovers

import (
	"fmt"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

// A recover in a deferred function stops the panic, and the function
// returns as Go's does. Each control runs without a panic, where recover
// gives nil, and stores another number, in Go and in the model.
func TestARecoverStopsThePanicAsGoDoes(t *testing.T) {
	scenariotest.Stores42(t, fresh, func(b *box) int { return b.out }, []scenariotest.StoreCase[*box]{
		{"in a deferred literal", (*box).recoverInLiteral, (*box).recoverInLiteralControl},
		{"in a deferred method", (*box).recoverInMethod, (*box).recoverInMethodControl},
		{"in a call read in place, which returns", (*box).returnsAfterTheRecover, (*box).returnsAfterTheRecoverControl},
		{"of a call of panic", (*box).recoverAPanicCall, (*box).recoverAPanicCallControl},
		{"in a method of an interface", (*box).throughAnInterface, (*box).recoverInLiteralControl},
		{"of an index out of range", (*box).outOfRange, (*box).inRange},
		{"of what a call passes on", (*box).recoverWhatACallPassesOn, (*box).recoverWhatACallPassesOnControl},
		{"with no recover in the type the check reads", (*box).closedThroughAnInterface, (*box).closedControl},
		{"with more locals than one map holds", (*box).returnsAfterTheRecoverPadded, (*box).returnsAfterTheRecoverPaddedControl},
		{"after a call's deferred unlock", (*box).throughADeferral, (*box).throughADeferralControl},
		{"in a generic function with its type argument", (*box).throughAGenericRecover, (*box).throughADeferralControl},
		{"after the deferred calls of two calls", (*box).throughTwoDeferrals, (*box).throughTwoDeferralsControl},
		{"in a call below one with deferred calls", (*box).stoppedBelow, (*box).stoppedBelowControl},
		{"above a call that recovers too late", (*box).lateRecover, (*box).throughADeferralControl},
		{"outside a panic", (*box).recoverOutsideAPanic, (*box).recoverInLiteralControl},
		{"beside a type whose method the check took back", (*box).besideAnUnreadType, (*box).besideAnUnreadTypeControl},
	})
}

// What recover gives is not nil in a panic, and nil outside one.
func TestRecoverGivesAValueOnlyInAPanic(t *testing.T) {
	kept := func(nonNil bool) string {
		op := "="
		if nonNil {
			op = "#"
		}
		return scenariotest.Contract(t, "Kept", "EXTENDS GoData\nKept == GoDone(\"A\") => GoTypeOf(goHeap[goRoot][\"got\"]) "+op+" \"\"\n", "INVARIANT Kept")
	}
	b := fresh()
	b.keepsTheValue()
	if b.got == nil {
		t.Fatal("Go's recover gives nil in the panic, and the fixture is written for a value")
	}
	scenariotest.WithContract(scenariotest.Actor(fresh, (*box).keepsTheValue), kept(true)).Verify(t)
	scenariotest.WithContract(scenariotest.Actor(fresh, (*box).keepsTheValueControl), kept(false)).Verify(t)
	scenariotest.WithContract(scenariotest.Actor(fresh, (*box).keepsTheValueControl), kept(true)).ExpectViolation(t, "Kept")
}

// A recover that Go does not let stop the panic leaves the program stopped,
// with Go's message: one called by a helper of the deferred function, and
// one deferred after the panic.
func TestARecoverGoIgnoresLeavesThePanic(t *testing.T) {
	for name, run := range map[string]func(*box){
		"called by a helper":      (*box).recoverInAHelper,
		"armed after the panic":   (*box).armedTooLate,
		"no recover at all, here": func(b *box) { b.out = b.next.n },
	} {
		t.Run(name, func(t *testing.T) {
			func() {
				defer func() {
					if recover() == nil {
						t.Fatal("Go runs this function without a panic, and the fixture is written to stop there")
					}
				}()
				run(fresh())
			}()
			scenariotest.PanicWithPrefix(t, scenariotest.WithContract(scenariotest.Actor(fresh, run), scenariotest.Stored(t, 42)),
				"panic: runtime error: invalid memory address or nil pointer dereference at ")
		})
	}
}

// The deferred calls run on the panic as on a return: a deferred unlock
// lets the lock go before the recover, so another caller can take it.
func TestADeferredUnlockRunsOnThePanic(t *testing.T) {
	both := func(run func(*box)) go2tla.Scenario[*box] {
		return go2tla.Scenario[*box]{Setup: fresh, Actors: map[string]func(*box){"A": run, "B": (*box).lockAndAdd}}
	}
	added := scenariotest.Contract(t, "Added", "EXTENDS GoData\nAdded == GoDone(\"B\") => goHeap[goRoot][\"out\"] = 42\n", "INVARIANT Added")
	scenariotest.WithContract(both((*box).unlockedOnThePanic), added).Verify(t)
	// Without the deferred unlock the lock stays held after the panic, and
	// B waits for good.
	scenariotest.Deadlock(t, scenariotest.WithContract(both((*box).unlockedControl), added))
}

// The deferred calls of a call the panic leaves run too, so another caller
// can take the lock. Without the deferred unlock it stays held.
func TestADeferredUnlockOfACallRunsOnThePanic(t *testing.T) {
	both := func(run func(*box)) go2tla.Scenario[*box] {
		return go2tla.Scenario[*box]{Setup: fresh, Actors: map[string]func(*box){"A": run, "B": (*box).lockAndAdd}}
	}
	added := scenariotest.Contract(t, "Added", "EXTENDS GoData\nAdded == GoDone(\"B\") => goHeap[goRoot][\"out\"] = 42\n", "INVARIANT Added")
	scenariotest.WithContract(both((*box).recoverRead), added).Verify(t)
	scenariotest.Deadlock(t, scenariotest.WithContract(both((*box).keepsTheLock), added))
	scenariotest.WithContract(both((*box).recoverGenerically), added).Verify(t)
	scenariotest.Deadlock(t, scenariotest.WithContract(both((*box).keepsTheLockGenerically), added))
}

// A panic on its way to a recover ends the check without a verdict where a
// deferred call it runs panics too, and where the check did not find the
// recover before it read the call that panics.
func TestAPanicThroughDeferredCallsTheModelDoesNotFollow(t *testing.T) {
	for name, r := range map[string]struct {
		run  func(*box)
		want string
	}{
		"a second panic":                     {(*box).panicsWhileUnwinding, "a panic in a deferred call, which a deferred recover of box.panicsWhileUnwinding may stop"},
		"a recover deferred by an interface": {(*box).throughAnInterfaceDeferral, "which a scenario check does not follow yet"},
	} {
		t.Run(name, func(t *testing.T) {
			scenariotest.Run(t, fresh, r.run)
			scenariotest.UnfinishedBecause(t, scenariotest.WithContract(scenariotest.Actor(fresh, r.run), scenariotest.Stored(t, -1)), r.want)
		})
	}
}

// panic of a string or an error stops the program with Go's message.
func TestPanicStopsTheProgramWithGosMessage(t *testing.T) {
	for name, run := range map[string]func(*box){
		"a string":    (*box).panicWithText,
		"an error":    (*box).panicWithAnError,
		"a nil error": (*box).panicWithNil,
	} {
		t.Run(name, func(t *testing.T) {
			var want string
			func() {
				defer func() {
					r := recover()
					if r == nil {
						t.Fatal("Go runs this function without a panic, and the fixture is written to stop there")
					}
					want = fmt.Sprint("panic: ", r)
				}()
				run(fresh())
			}()
			scenariotest.PanicWithPrefix(t, scenariotest.WithContract(scenariotest.Actor(fresh, run), scenariotest.Stored(t, 42)), want+" at recovers.go:")
		})
	}
}

// panic of another type is refused.
func TestPanicOfANumberIsRefused(t *testing.T) {
	scenariotest.Refused(t, scenariotest.Actor(fresh, (*box).panicWithANumber),
		"a scenario check reads panic of a string or an error, and this is a int")
}

// Where the check does not know an error's text, the message says so.
func TestPanicOfAnErrorOfUnknownTextSaysSo(t *testing.T) {
	for name, run := range map[string]func(*box){
		"in an error":     (*box).panicWithAFault,
		"of its own type": (*box).panicWithAConcreteFault,
	} {
		t.Run(name, func(t *testing.T) {
			scenariotest.PanicWithPrefix(t, scenariotest.WithContract(scenariotest.Actor(fresh, run), scenariotest.Stored(t, 42)),
				"panic: (an error whose text the check does not know) at recovers.go:")
		})
	}
}

// A panic the model does not follow to the recover that would stop it ends
// the check without a verdict: one whose code changed what the model holds
// before it panicked, one that leaves a function sync.Once runs, and one in
// a deferred call.
func TestARecoverTheModelDoesNotFollowEndsTheCheck(t *testing.T) {
	for name, r := range map[string]struct {
		run  func(*box)
		want string
	}{
		"a send on a closed channel":    {(*box).sendOnClosed, "this code panics after it changed what the model holds"},
		"a WaitGroup's counter below 0": {(*box).negativeCounter, "this code panics after it changed what the model holds"},
		"a function sync.Once runs":     {(*box).panicInOnce, "a panic here leaves a function sync.Once runs"},
		"a deferred call":               {(*box).panicInADeferredCall, "a panic in a deferred call"},
	} {
		t.Run(name, func(t *testing.T) {
			scenariotest.Run(t, fresh, r.run)
			scenariotest.UnfinishedBecause(t, scenariotest.WithContract(scenariotest.Actor(fresh, r.run), scenariotest.Stored(t, -1)), r.want)
		})
	}
}

// Unlocking a free mutex is a fatal error, which no recover stops.
func TestAFatalErrorIsNotRecovered(t *testing.T) {
	check := scenariotest.Actor(unlockedSetup, func(b *box) { b.out = 42 })
	scenariotest.PanicWithPrefix(t, scenariotest.WithContract(check, scenariotest.Stored(t, 42)), "sync: unlock of unlocked mutex")
}
