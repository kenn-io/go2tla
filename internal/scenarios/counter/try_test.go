package counter

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

// TryLock is read wherever its result is used: on the right of &&, as the
// value of a switch, and dropped. Go's own run counts 1: the first attempt
// took the lock, so the second did not. The model has that run. It has no
// run in which both attempts took the lock, and none that counts 10 with
// the lock free.
func TestTryLockIsReadWhereverItIsWritten(t *testing.T) {
	rule := func(name, body string) string {
		return scenariotest.Contract(t, name, "EXTENDS GoData\nCount == goHeap[goRoot][\"n\"]\nHeld == goHeap[goRoot][\"mu\"] # \"\"\n"+
			name+" == GoDone(\"Only\") => "+body+"\n", "INVARIANT "+name)
	}
	const gos = `~(Count = 1 /\ Held)`
	for name, run := range map[string]func(*counter){
		"on the right of &&":       (*counter).tryInACondition,
		"as the value of a switch": (*counter).tryInASwitch,
		"with its result dropped":  (*counter).tryDropped,
		"on the right of &&, kept": (*counter).tryAsAValue,
	} {
		t.Run(name, func(t *testing.T) {
			c := fresh()
			run(c)
			if c.n != 1 {
				t.Fatalf("Go counts %d, and the fixture is written to count 1", c.n)
			}
			scenariotest.WithContract(alone(run), rule("NotGos", gos)).ExpectViolation(t, "NotGos")
			scenariotest.WithContract(alone(run), rule("Once", `Count # 11 /\ (Count = 10 => Held)`)).Verify(t)
		})
	}
	// Control: without the first attempt, a count of 1 is a second attempt
	// that failed, with the lock free.
	scenariotest.WithContract(alone((*counter).tryNotMade), rule("NotGos", gos)).Verify(t)
}

// Three calls that lock, in one statement, have one order: no call can
// change the variable each is called on. Two callers of such a statement
// finish in a few hundred states. When each read of that variable was placed
// among the calls, the same check took tens of thousands.
func TestCallsThatLockInOneStatementHaveOneOrder(t *testing.T) {
	contract := scenariotest.Contract(t, "Six",
		"EXTENDS GoData\nSix == GoDone(\"First\") /\\ GoDone(\"Second\") => goHeap[goRoot][\"n\"] = 6\n", "INVARIANT Six")
	check := scenariotest.TwoActors(func() *tally { return &tally{} }, (*tally).threeLocked, (*tally).threeLocked)
	scenariotest.WithContract(check, contract).Verify(t, go2tla.MaxStates(1000))
	// Control: the limit is one this search can pass, so it stops one that
	// is much larger.
	scenariotest.Unfinished(t, scenariotest.WithContract(check, contract), go2tla.MaxStates(100))
}
