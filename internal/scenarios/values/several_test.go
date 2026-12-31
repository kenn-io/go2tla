package values

import (
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

// A value that nothing keeps is still read, and what stops the program
// there stops the model.
func TestAValueOfSeveralThatIsDroppedIsStillRead(t *testing.T) {
	want := scenariotest.GoPanic(t, fresh(), (*box).severalWithOneDropped)
	scenariotest.PanicWithPrefix(t, scenariotest.WithContract(scenariotest.Actor(fresh, (*box).severalWithOneDropped), scenariotest.Stored(t, 42)), want+" at several.go:71:")
}

// Go assigns left to right. A store through a nil pointer stops the
// program with the stores before it done: out holds 41 when it stops.
func TestAStoreOfSeveralThatStopsLeavesTheOnesBeforeItDone(t *testing.T) {
	scenariotest.GoPanic(t, fresh(), (*box).severalThenStop)
	done := scenariotest.Contract(t, "Done",
		"EXTENDS GoData, Integers\nDone == goFatal # \"\" => goHeap[goRoot][\"out\"] = 41\n", "INVARIANT Done")
	if failure := scenariotest.Panic(t, scenariotest.WithContract(scenariotest.Actor(fresh, (*box).severalThenStop), done)); failure.Broke != "" {
		t.Errorf("want the first store done when the program stops, got %v", failure)
	}
	// Control: the rule that the first store did not happen is broken.
	undone := scenariotest.Contract(t, "Undone",
		"EXTENDS GoData, Integers\nUndone == goFatal # \"\" => goHeap[goRoot][\"out\"] = 0\n", "INVARIANT Undone")
	scenariotest.StopBreaks(t, scenariotest.WithContract(scenariotest.Actor(fresh, (*box).severalThenStop), undone), "Undone")
}
