package semaphores

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func counted(s *slots) bool {
	return !modelcheck.Done("a") || !modelcheck.Done("b") || s.n == 2
}

func countedOrBusy(s *slots) bool {
	return !modelcheck.Done("a") || !modelcheck.Done("b") || s.n == 2 && s.busy == 0 || s.n == 1 && s.busy == 1 || s.n == 0 && s.busy == 2
}

func neverBusy(s *slots) bool { return s.busy == 0 }

func anything(s *slots) bool { return true }

// A semaphore of one slot excludes a second caller, as a lock does, and
// one of two slots lets both in, so an update can be lost.
func TestAWeightedSemaphoreHoldsItsSlots(t *testing.T) {
	scenariotest.Pair(one, (*slots).add, "Counted", counted).Verify(t, "")
	scenariotest.Pair(two, (*slots).add, "Counted", counted).ExpectViolation(t, "", "Counted")
}

// TryAcquire takes a free slot at once or reports false: with one slot a
// caller can find it taken, and with two it never does.
func TestTryAcquireTakesAFreeSlot(t *testing.T) {
	scenariotest.Pair(one, (*slots).try, "Counted", countedOrBusy).Verify(t, "")
	scenariotest.Pair(one, (*slots).try, "NeverBusy", neverBusy).ExpectViolation(t, "", "NeverBusy")
	scenariotest.Pair(two, (*slots).try, "NeverBusy", neverBusy).Verify(t, "")
}

// A semaphore made for each key in a map excludes the callers of one key,
// and not those of two keys.
func TestASemaphorePerKey(t *testing.T) {
	scenariotest.Pair(empty, (*slots).keyed, "Counted", counted).Verify(t, "")
	apart := scenariotest.Pair(empty, (*slots).keyed, "Counted", counted)
	apart.Actors = map[string]func(*slots){"a": (*slots).keyed, "b": (*slots).keyedB}
	apart.ExpectViolation(t, "", "Counted")
}

// A slot taken and never given back makes the next caller wait for good,
// and giving back more than is held stops the program with Go's message.
func TestWhatASemaphoreStops(t *testing.T) {
	scenariotest.Pair(one, (*slots).leak, "Any", anything).ExpectViolation(t, "", "")
	scenariotest.PanicWithPrefix(t, scenariotest.One(one, (*slots).overRelease, "Any", anything), "",
		"panic: semaphore: released more than held")
}

// A weight other than 1 is refused: Go serves waiters in order, which the
// model does not follow for weights that differ.
func TestAWeightOtherThanOneIsRefused(t *testing.T) {
	scenariotest.Refused(t, scenariotest.Pair(two, (*slots).heavy, "Any", anything),
		"s.held.TryAcquire takes a weight other than 1")
}

// A deferred Release gives back to the semaphore its defer statement read,
// not to one the field points to by the time it runs.
func TestADeferredReleaseKeepsItsSemaphore(t *testing.T) {
	free := func(s *slots) bool { return !modelcheck.Done("a") || s.ok }
	scenariotest.Verify(t, one, (*slots).swapped, "Free", free)
	scenariotest.Breaks(t, one, (*slots).kept, "Free", free)
}

// Setup runs alone: a slot it takes stays taken for the callers, and an
// Acquire there that would wait ends the check.
func TestASemaphoreInSetup(t *testing.T) {
	scenariotest.Pair(taken, (*slots).try, "NeverBusy", neverBusy).ExpectViolation(t, "", "NeverBusy")
	allBusy := func(s *slots) bool { return !modelcheck.Done("a") || !modelcheck.Done("b") || s.busy == 2 }
	scenariotest.Pair(taken, (*slots).try, "AllBusy", allBusy).Verify(t, "")
	scenariotest.Pair(one, (*slots).try, "AllBusy", allBusy).ExpectViolation(t, "", "AllBusy")
	scenariotest.UnfinishedBecause(t, scenariotest.Pair(stuck, (*slots).try, "Any", anything), "",
		"Setup runs alone, and it would wait here for good")
}
