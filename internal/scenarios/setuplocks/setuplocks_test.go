package setuplocks

import (
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func one(setup func() *store, name string, rule func(*store) bool) modelcheck.Scenario[*store] {
	return scenariotest.One(setup, (*store).add, name, rule)
}

func two(s *store) bool    { return !modelcheck.Done("a") || s.n == 2 }
func one1(s *store) bool   { return !modelcheck.Done("a") || s.n == 1 }
func always(s *store) bool { return true }

// A lock Setup takes and releases leaves the store as it set it, and the
// caller takes the lock after it.
func TestSetupTakesAndReleasesLocks(t *testing.T) {
	one(fresh, "Two", two).Verify(t, "")
	one(fresh, "One", one1).ExpectViolation(t, "", "One")
	one(read, "Two", two).Verify(t, "")
}

// A lock Setup leaves held stays held, so the caller waits for good; one
// Setup takes twice ends the check; one it releases unheld stops the
// program, as in Go.
func TestALockSetupMisuses(t *testing.T) {
	one(leaky, "Two", two).ExpectViolation(t, "", "")
	scenariotest.UnfinishedBecause(t, one(twice, "Any", always), "", "Setup runs alone, and it would wait here for good")
	failure := scenariotest.Panic(t, one(badUnlock, "Any", always), "")
	if got := failure.Error(); !strings.Contains(got, "sync: unlock of unlocked mutex") {
		t.Errorf("want the unlock panic, got: %s", got)
	}
}

func writer(setup func() *store, name string, rule func(*store) bool) modelcheck.Scenario[*store] {
	return scenariotest.One(setup, (*store).write, name, rule)
}

// Setup's RWMutex calls change the lock the callers take: balanced, the
// writer goes on; a reader lock left held makes it wait for good; an
// RUnlock of an unheld lock stops the program.
func TestSetupTakesAndReleasesAnRWMutex(t *testing.T) {
	writer(read, "Two", two).Verify(t, "")
	writer(read, "One", one1).ExpectViolation(t, "", "One")
	writer(readHeld, "Two", two).ExpectViolation(t, "", "")
	failure := scenariotest.Panic(t, writer(badRUnlock, "Any", always), "")
	if got := failure.Error(); !strings.Contains(got, "sync: RUnlock of unlocked RWMutex") {
		t.Errorf("want the RUnlock panic, got: %s", got)
	}
}
