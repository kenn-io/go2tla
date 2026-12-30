package conds

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func neverNegative(q *queue) bool { return q.items >= 0 }

func always(q *queue) bool { return true }

func scenario(actors map[string]func(*queue), name string, rule func(*queue) bool) modelcheck.Scenario[*queue] {
	return modelcheck.Scenario[*queue]{Setup: fresh, Actors: actors, Rules: map[string]func(*queue) bool{name: rule}}
}

// A consumer that waits in a loop takes the item a producer signals, and
// two consumers never take more than there is.
func TestAWaitInALoopTakesWhatIsSignalled(t *testing.T) {
	scenario(map[string]func(*queue){"take": (*queue).take, "put": (*queue).put}, "NeverNegative", neverNegative).Verify(t, "")
	scenario(map[string]func(*queue){"take1": (*queue).take, "take2": (*queue).take, "put1": (*queue).put, "put2": (*queue).put}, "NeverNegative", neverNegative).Verify(t, "")
	// Control: a consumer that checks once is woken for an item another
	// consumer took first.
	scenario(map[string]func(*queue){"take1": (*queue).takeOnce, "take2": (*queue).takeOnce, "put1": (*queue).put, "put2": (*queue).put}, "NeverNegative", neverNegative).ExpectViolation(t, "", "NeverNegative")
}

// Broadcast wakes every waiter. One Signal for two waiters leaves one
// waiting for good.
func TestBroadcastWakesEveryWaiter(t *testing.T) {
	scenario(map[string]func(*queue){"take1": (*queue).take, "take2": (*queue).take, "put": (*queue).putTwo}, "Any", always).Verify(t, "")
	scenario(map[string]func(*queue){"take1": (*queue).take, "take2": (*queue).take, "put": (*queue).putTwoSignal}, "Any", always).ExpectViolation(t, "", "")
}

// A check made before the lock misses the signal, and the consumer waits
// for good: a deadlock.
func TestACheckBeforeTheLockMissesTheSignal(t *testing.T) {
	scenario(map[string]func(*queue){"take": (*queue).takeUnlocked, "put": (*queue).put}, "Any", always).ExpectViolation(t, "", "")
	// Control: the check under the lock never misses it.
	scenario(map[string]func(*queue){"take": (*queue).take, "put": (*queue).put}, "Any", always).Verify(t, "")
}

// Waiting without the lock stops the program, as in Go: Wait lets go of a
// mutex nobody holds.
func TestWaitWithoutTheLockStops(t *testing.T) {
	scenariotest.PanicWithPrefix(t, scenario(map[string]func(*queue){"w": (*queue).waitUnlocked}, "Any", always), "",
		"sync: unlock of unlocked mutex")
}

// A deferred Broadcast wakes on the cond it was deferred on, though the
// variable that held it changed after the defer.
func TestADeferredWakeUpUsesTheCondOfItsDefer(t *testing.T) {
	scenario(map[string]func(*queue){"take": (*queue).take, "put": (*queue).putDeferred}, "Any", always).Verify(t, "")
}

// A sync.Cond made without sync.NewCond is refused.
func TestACondMadeWithoutNewCondIsRefused(t *testing.T) {
	scenariotest.Refused(t, modelcheck.Scenario[*queue]{Setup: literalCond, Actors: map[string]func(*queue){"take": (*queue).take}, Rules: map[string]func(*queue) bool{"Any": always}},
		"reads a sync.Cond made by sync.NewCond(&x.mu)")
}
