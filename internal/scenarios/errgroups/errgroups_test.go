package errgroups

import (
	"errors"
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func two(b *batch) bool       { return !b.done || b.n == 2 }
func failed(b *batch) bool    { return !b.done || b.failed }
func atMostOne(b *batch) bool { return b.peak <= 1 }
func noError(b *batch) bool   { return !b.done || !b.failed }

// Wait waits for every function Go started.
func TestWaitWaitsForEveryFunction(t *testing.T) {
	b := fresh()
	b.both()
	if b.n != 2 {
		t.Fatalf("Go counts %d", b.n)
	}
	scenariotest.Verify(t, fresh, (*batch).both, "Two", two)
	scenariotest.Breaks(t, fresh, (*batch).noWait, "Two", two)
}

// Wait gives the error a function returned.
func TestWaitGivesTheFirstError(t *testing.T) {
	b := fresh()
	b.failing()
	if !errors.Is(b.err, errFail) {
		t.Fatalf("Go gives %v", b.err)
	}
	scenariotest.Verify(t, fresh, (*batch).failing, "Failed", failed)
	scenariotest.Breaks(t, fresh, (*batch).both, "Failed", failed)
	scenariotest.Verify(t, fresh, (*batch).both, "NoError", noError)
	// A later error does not replace the first.
	b = fresh()
	b.failTwice()
	if !b.failed {
		t.Fatalf("Go keeps %v", b.err)
	}
	scenariotest.Verify(t, fresh, (*batch).failTwice, "Failed", failed)
}

// A group made with &errgroup.Group{} is one too.
func TestAGroupMadeByPointer(t *testing.T) {
	scenariotest.Verify(t, fresh, (*batch).pointed, "Two", two)
	scenariotest.Breaks(t, fresh, (*batch).pointed, "None", func(b *batch) bool { return !b.done || b.n == 0 })
}

// SetLimit(1) runs one function at a time; with no limit two can run at
// once.
func TestSetLimitRunsSoManyAtOnce(t *testing.T) {
	b := fresh()
	b.limited()
	if b.peak != 1 {
		t.Fatalf("Go peaks at %d", b.peak)
	}
	scenariotest.Verify(t, fresh, (*batch).limited, "AtMostOne", atMostOne)
	scenariotest.Breaks(t, fresh, (*batch).unlimited, "AtMostOne", atMostOne)
}

func anyBatch(b *batch) bool { return true }

// What the check does not read of a group is refused, and SetLimit while
// a function of the group runs stops the program, as in Go.
func TestWhatAGroupRefusesOrStops(t *testing.T) {
	scenariotest.Refusals(t, fresh, "Any", anyBatch, []scenariotest.Refusal[*batch]{
		{(*batch).tried, "a scenario check does not read errgroup.Group.TryGo yet"},
		{(*batch).withContext, "errgroup.WithContext"},
	})
	scenariotest.PanicWithPrefix(t, scenariotest.One(fresh, (*batch).relimited, "Any", anyBatch), "",
		"errgroup: modify limit while goroutines in the group are still active")
}
