package counter

import (
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func fresh() *counter { return &counter{} }

// A caller's assignment to a field changes that field in the model.
func TestAssignmentChangesTheField(t *testing.T) {
	contract := scenariotest.Contract(t, "Set",
		"EXTENDS GoData\nIsOne == GoDone(\"A\") => goHeap[goRoot][\"n\"] = 1\n", "INVARIANT IsOne")
	scenariotest.WithContract(scenariotest.Actor(fresh, func(c *counter) { c.n = 1 }), contract).Verify(t)

	// Control: a caller that stores 2 breaks the rule, so the pass above
	// read the assignment.
	failure := scenariotest.WithContract(scenariotest.Actor(fresh, func(c *counter) { c.n = 2 }), contract).ExpectViolation(t, "IsOne")
	if got := failure.Steps[len(failure.Steps)-1]; !strings.HasPrefix(got, "A  counter_test.go:") || !strings.Contains(got, "  starts") {
		t.Errorf("want the caller's start as the last step, got %q", got)
	}
}

// both runs one function as two callers.
func both(run func(*counter)) go2tla.Scenario[*counter] {
	return scenariotest.TwoActors(fresh, run, run)
}

// The count each caller's turn must leave, once both have returned.
func counted(t *testing.T, n string) string {
	return scenariotest.Contract(t, "Count",
		"EXTENDS GoData\nCounted == GoDone(\"First\") /\\ GoDone(\"Second\") => goHeap[goRoot][\"n\"] = "+n+"\n", "INVARIANT Counted")
}

// The checker switches callers at a call on the mutex and nowhere else. With
// the read and the write under one hold of the lock, no update is lost.
func TestLostUpdateNeedsTheLock(t *testing.T) {
	contract := counted(t, "2")
	scenariotest.WithContract(both((*counter).add), contract).Verify(t)

	// Control: the lock is let go between the read and the write, so the
	// second caller reads the count the first is about to replace.
	failure := scenariotest.WithContract(both((*counter).addRelocked), contract).ExpectViolation(t, "Counted")
	steps := failure.Steps
	// Both callers read under their first hold of the lock, at line 24,
	// before either writes under its second, at line 27.
	read := scenariotest.StepWith(t, steps, 0, "counter.go:24:2  c.mu.Lock")
	other := scenariotest.StepWith(t, steps, read+1, "counter.go:24:2  c.mu.Lock")
	if strings.Fields(steps[read])[0] == strings.Fields(steps[other])[0] {
		t.Errorf("want one read by each caller, got two by one:\n%v", failure)
	}
	scenariotest.StepWith(t, steps, other+1, "counter.go:27:2  c.mu.Lock")
}

// told is a rule for a counter whose callers count only under a lock they
// got from TryLock and keep: the count says how often TryLock returned true,
// and the mutex is held just when it did. The rule holds where when is true.
func told(when string) string {
	return "EXTENDS GoData, Integers\n" +
		"Count == goHeap[goRoot][\"n\"]\nFree == goHeap[goRoot][\"mu\"] = \"\"\n" +
		"Told == " + when + " => ((Count = 0) = Free)\n"
}

func alone(run func(*counter)) go2tla.Scenario[*counter] {
	return go2tla.Scenario[*counter]{Setup: fresh, Actors: map[string]func(*counter){"Only": run}}
}

// TryLock returns whether it took the lock, and a caller that did not get it
// goes another way.
func TestTryLockReturnsWhetherItTookTheLock(t *testing.T) {
	contract := scenariotest.Contract(t, "Told", told("TRUE")+"Once == Count <= 1\n", "INVARIANT Told", "INVARIANT Once")
	scenariotest.WithContract(both((*counter).tryAdd), contract).Verify(t)
	scenariotest.WithContract(both((*counter).tryAddStored), contract).Verify(t)

	// Control: a caller that ignores the result counts without the lock.
	scenariotest.WithContract(both((*counter).tryAddAnyway), contract).ExpectViolation(t, "Told")
	// And both callers count.
	once := scenariotest.Contract(t, "Once", told("TRUE")+"Once == Count <= 1\n", "INVARIANT Once")
	scenariotest.WithContract(both((*counter).tryAddAnyway), once).ExpectViolation(t, "Once")
}

// A mutex that is held makes TryLock fail, so of two attempts with no
// unlock between them at most one returns true: the count is never 11.
func TestTryLockFailsOnAMutexThatIsHeld(t *testing.T) {
	contract := scenariotest.Contract(t, "Tried", told(`GoDone("Only")`)+"Tried == Count # 11\n", "INVARIANT Told", "INVARIANT Tried")
	scenariotest.WithContract(alone((*counter).tryTwice), contract).Verify(t)
	scenariotest.WithContract(alone((*counter).tryTwiceStored), contract).Verify(t)

	// Control: with the lock let go in between, both attempts can get it.
	tried := scenariotest.Contract(t, "Tried", told("TRUE")+"Tried == Count # 11\n", "INVARIANT Tried")
	scenariotest.WithContract(alone((*counter).tryTwiceUnlocked), tried).ExpectViolation(t, "Tried")
}

// TryLock may return false though the mutex is free. Go's memory model
// says so ("may be considered to be able to return false even when the
// mutex l is unlocked"), and the sync package's TryLock gives up when
// another goroutine changes the mutex's state under it. So a rule that
// needs TryLock to get a free mutex fails, and the counterexample ends at
// the call that did not take it.
func TestTryLockMayFailOnAFreeMutex(t *testing.T) {
	never := func(count string) string {
		return scenariotest.Contract(t, "Never", told("TRUE")+"Never == GoDone(\"Only\") => Count # "+count+"\n", "INVARIANT Never")
	}
	failure := scenariotest.WithContract(alone((*counter).tryAdd), never("0")).ExpectViolation(t, "Never")
	if last := failure.Steps[len(failure.Steps)-1]; !strings.Contains(last, "counter.go:34:5  c.mu.TryLock") || !strings.Contains(failure.State["goHeap"], `mu |-> ""`) {
		t.Errorf("want the run to end at a TryLock that left the mutex free, got:\n%v", failure)
	}
	// Every result Go allows is reached: the first attempt gets the lock,
	// the second does after the first failed, or neither does.
	for _, count := range []string{"0", "1", "10"} {
		scenariotest.WithContract(alone((*counter).tryTwice), never(count)).ExpectViolation(t, "Never")
	}
	// Control: a caller that waits for the lock always counts.
	scenariotest.WithContract(alone((*counter).add), never("0")).Verify(t)
}

// Go stops a program that unlocks a mutex nobody holds, and so does the
// model: the run ends there with Go's message.
func TestUnlockOfAnUnlockedMutexStopsTheProgram(t *testing.T) {
	contract := counted(t, "0")
	failure := scenariotest.Panic(t, go2tla.Scenario[*counter]{
		Setup:    fresh,
		Actors:   map[string]func(*counter){"First": (*counter).unlockTwice},
		Contract: contract,
	})
	if got := failure.State["fatal error"]; got != "sync: unlock of unlocked mutex at counter.go:93:2" {
		t.Errorf("fatal error %q in:\n%v", got, failure)
	}
	if last := failure.Steps[len(failure.Steps)-1]; !strings.Contains(last, "counter.go:93:2  c.mu.Unlock") {
		t.Errorf("want the second unlock as the last step, got %s", last)
	}
}

// A rule over one step compares the state before a step with the state
// after it. Its subscript is goData, every variable, so it is tested on
// every step that changes anything.
func TestARuleOverOneStep(t *testing.T) {
	contract := scenariotest.Contract(t, "Up",
		"EXTENDS GoData, Integers\nNeverDown == [][goHeap'[goRoot][\"n\"] >= goHeap[goRoot][\"n\"]]_goData\n", "PROPERTY NeverDown")
	scenariotest.WithContract(both((*counter).add), contract).Verify(t)

	// Control: one caller counts down, and the step that does it breaks
	// the rule.
	failure := scenariotest.WithContract(scenariotest.TwoActors(fresh, (*counter).add, (*counter).down), contract).ExpectViolation(t, "NeverDown")
	if last := failure.Steps[len(failure.Steps)-1]; !strings.HasPrefix(last, "Second  counter.go:") || !strings.Contains(last, "c.mu.Lock") {
		t.Errorf("want the step that counts down as the last one, got %s", last)
	}
}

// A lock taken inside a function the caller calls is a synchronization
// point of the caller, so the callers interleave there.
func TestALockTakenInACalledFunction(t *testing.T) {
	contract := counted(t, "2")
	scenariotest.WithContract(both(func(c *counter) { c.add() }), contract).Verify(t)

	// Control: the called function lets go of the lock between its read and
	// its write.
	scenariotest.WithContract(both(func(c *counter) { c.addRelocked() }), contract).ExpectViolation(t, "Counted")
}
