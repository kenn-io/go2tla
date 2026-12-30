package rwmutex

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func noTwoReaders(s *store) bool {
	for _, a := range modelcheck.All[*user]() {
		for _, b := range modelcheck.All[*user]() {
			if a != b && a.reading && b.reading {
				return false
			}
		}
	}
	return true
}

func noReaderBesideAWriter(s *store) bool {
	for _, a := range modelcheck.All[*user]() {
		for _, b := range modelcheck.All[*user]() {
			if a.writing && (b.reading || (a != b && b.writing)) {
				return false
			}
		}
	}
	return true
}

func bothWrote(s *store) bool {
	return !modelcheck.Done("a") || !modelcheck.Done("b") || s.n == 2
}

func tookIt(s *store) bool {
	if !modelcheck.Done("a") {
		return true
	}
	for _, u := range modelcheck.All[*user]() {
		if u.took {
			return true
		}
	}
	return false
}

// always holds in every state, for a check that looks for a deadlock or a
// stop.
func always(s *store) bool { return true }

var anything = map[string]func(*store) bool{"Any": always}

func check(a, b func(*store), rules map[string]func(*store) bool) modelcheck.Scenario[*store] {
	return modelcheck.Scenario[*store]{Setup: fresh, Actors: map[string]func(*store){"a": a, "b": b}, Rules: rules}
}

// Two readers hold the lock at once; a writer holds it alone.
func TestReadersShareAndAWriterHoldsAlone(t *testing.T) {
	exclusive := map[string]func(*store) bool{"NoReaderBesideAWriter": noReaderBesideAWriter}
	check((*store).reader, (*store).writer, exclusive).Verify(t, "")
	check((*store).writer, (*store).writer, exclusive).Verify(t, "")
	// Controls: a writer without the lock has a reader beside it, and two
	// readers are in at once, each found by its rule.
	check((*store).reader, (*store).unlockedWriter, exclusive).ExpectViolation(t, "", "NoReaderBesideAWriter")
	check((*store).reader, (*store).reader, map[string]func(*store) bool{"NoTwoReaders": noTwoReaders}).ExpectViolation(t, "", "NoTwoReaders")
}

// Two writers lose no update. Reading under the read lock and writing what
// was read under the write lock loses one.
func TestAnUpgradeFromTheReadLockLosesAnUpdate(t *testing.T) {
	rule := map[string]func(*store) bool{"BothWrote": bothWrote}
	check((*store).writer, (*store).writer, rule).Verify(t, "")
	check((*store).upgrader, (*store).upgrader, rule).ExpectViolation(t, "", "BothWrote")
}

// A reader that takes the read lock again while a writer waits deadlocks,
// as in Go: the waiting writer keeps the second read out, and waits for
// the first.
func TestAReadLockTakenTwiceBesideAWriterDeadlocks(t *testing.T) {
	check((*store).twiceReader, (*store).writer, anything).ExpectViolation(t, "", "")
	// Control: with no writer, reading twice is fine.
	check((*store).twiceReader, (*store).twiceReader, anything).Verify(t, "")
}

// TryRLock may fail though nobody writes, as TryLock may.
func TestTryRLockMayFail(t *testing.T) {
	check((*store).tryReader, (*store).idle, map[string]func(*store) bool{"TookIt": tookIt}).ExpectViolation(t, "", "TookIt")
}

// Letting go of a lock nobody holds stops the program, with Go's message.
func TestUnlockingAnRWMutexNobodyHoldsStops(t *testing.T) {
	for _, test := range []struct {
		run  func(*store)
		want string
	}{
		{(*store).unlocker, "sync: Unlock of unlocked RWMutex"},
		{(*store).runlocker, "sync: RUnlock of unlocked RWMutex"},
	} {
		scenariotest.PanicWithPrefix(t, check(test.run, (*store).idle, anything), "", test.want)
	}
}

// neverTookIt is the rule that no caller took the lock with a Try call.
func neverTookIt(s *store) bool {
	for _, u := range modelcheck.All[*user]() {
		if u.took {
			return false
		}
	}
	return true
}

// TryLock and TryRLock take the lock when they can, and hold it as Lock
// and RLock do: a writer that took it has no one beside it, and readers
// that took it share it.
func TestTryLockAndTryRLockTakeTheLock(t *testing.T) {
	exclusive := map[string]func(*store) bool{"NoReaderBesideAWriter": noReaderBesideAWriter}
	check((*store).tryWriter, (*store).reader, exclusive).Verify(t, "")
	check((*store).tryWriter, (*store).tryWriter, exclusive).Verify(t, "")
	check((*store).tryHeldReader, (*store).writer, exclusive).Verify(t, "")
	// Controls: each can succeed, and two readers that tried are in at once.
	check((*store).tryWriter, (*store).idle, map[string]func(*store) bool{"NeverTook": neverTookIt}).ExpectViolation(t, "", "NeverTook")
	check((*store).tryHeldReader, (*store).idle, map[string]func(*store) bool{"NeverTook": neverTookIt}).ExpectViolation(t, "", "NeverTook")
	check((*store).tryHeldReader, (*store).tryHeldReader, map[string]func(*store) bool{"NoTwoReaders": noTwoReaders}).ExpectViolation(t, "", "NoTwoReaders")
}

// A message about an RWMutex names it.
func TestAnRWMutexIsNamedInItsRefusals(t *testing.T) {
	scenariotest.Refused(t, scenariotest.One(freshPointer, (*pointerToLock).lock, "Any", func(p *pointerToLock) bool { return true }),
		"a pointer to a sync.RWMutex")
}
