package counter

import (
	"testing"
	"time"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

// A check refuses the code it does not read. Reading on without it would
// leave what that code does out of the model, and the check could pass
// where the program fails. The layer above pins every refusal to its line.
// These are the kinds a silent skip would cost most.
func TestCodeTheCheckDoesNotReadIsRefused(t *testing.T) {
	outside := 3
	for name, test := range map[string]struct {
		run  func(*counter)
		want string
	}{
		"defer in a loop": {func(c *counter) {
			for range 2 {
				defer c.mu.Unlock()
			}
		}, "does not read defer inside a loop"},
		"a call outside the package": {func(c *counter) { c.n = len(time.After(0)) }, "time.After is outside the package the check reads, and returns a <-chan time.Time, which the check cannot make up"},
		"such a call on a path no run reaches": {func(c *counter) {
			if c.n < 0 {
				c.n = len(time.After(0))
			}
		}, "time.After is outside the package the check reads, and returns a <-chan time.Time, which the check cannot make up"},
		"a variable of the function around it": {func(c *counter) { c.n = outside }, "outside is a variable of the function around this one"},
		"a function literal called in place":   {func(c *counter) { func() { c.n = 1 }() }, "does not read a function literal called in place yet"},
	} {
		t.Run(name, func(t *testing.T) {
			scenariotest.Refused(t, scenariotest.Actor(fresh, test.run), test.want)
		})
	}
	// Control: a caller with none of these is read.
	if _, err := scenariotest.Actor(fresh, (*counter).add).Generate("Rule"); err != nil {
		t.Errorf("want the caller read, got: %v", err)
	}
}

// A sync.Mutex is the lock itself. A copy of one is another lock: Go leaves
// a caller that waits on the first one waiting for ever, and a model that
// took the copy for the lock would let it go on. So every copy is refused:
// one assigned over a mutex, one given to a field, one passed and one
// returned.
func TestACopyOfAMutexIsRefused(t *testing.T) {
	const file = "testdata/locks/locks.go"
	for name, check := range map[string]modelcheck.SourceScenario{
		"assigned over a mutex": {File: file, Setup: "fresh", Actors: map[string]string{"A": "overwrite"}},
		"given to a field":      {File: file, Setup: "fresh", Actors: map[string]string{"A": "given"}},
		"what Setup returns":    {File: file, Setup: "alone", Actors: map[string]string{"A": "locks"}},
	} {
		t.Run(name, func(t *testing.T) {
			scenariotest.Refused(t, check, "copies a sync.Mutex")
		})
	}
}
