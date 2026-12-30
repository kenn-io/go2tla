package broken

import (
	"os"
	"runtime"
	"slices"
	"testing"
	"time"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/record"
)

func model() modelcheck.Model {
	return modelcheck.Model{
		File: "broken.go", Function: "counter.add", Actors: []string{"First", "Second"},
		Sync: map[string]modelcheck.Primitive{"c.mu": {Kind: modelcheck.Mutex}},
	}
}

func adders() map[string]func() {
	c := &counter{}
	return map[string]func(){"First": c.add, "Second": c.add}
}

// First holds the mutex when Second is told to take it, which the program
// cannot do.
func TestBlockedTurn(t *testing.T) {
	record.Timeout = 200 * time.Millisecond
	modelcheck.Conform(t, model(), "Nothing.tla", adders, modelcheck.Interleave("First", "Second", "First", "Second"))
}

// First's call never reaches add, so a recording of it checks nothing.
func TestNothingRan(t *testing.T) {
	modelcheck.Conform(t, model(), "Nothing.tla", func() map[string]func() {
		c := &counter{}
		return map[string]func(){"First": func() {}, "Second": c.add}
	})
}

func TestPanics(t *testing.T) {
	modelcheck.Conform(t, model(), "Nothing.tla", func() map[string]func() {
		c := &counter{}
		return map[string]func(){"First": func() { panic("the caller gave up") }, "Second": c.add}
	})
}

// The recording is whole, and the test fails after it: something else went
// wrong in the recording run.
func TestFailsAfterRecording(t *testing.T) {
	t.Cleanup(func() { t.Error("the cleanup found a problem") })
	modelcheck.Conform(t, model(), "Nothing.tla", adders)
}

// The model follows a function the call does not run. Conform refuses it
// before it records anything.
func TestWrongFollow(t *testing.T) {
	wrong := modelcheck.Model{
		File: "broken.go", Function: "counter.bump", Actors: []string{"First", "Second"},
		Follow: map[string]string{"c.touch": "counter.other"},
		Sync:   map[string]modelcheck.Primitive{"c.mu": {Kind: modelcheck.Mutex}},
	}
	modelcheck.Conform(t, wrong, "Nothing.tla", func() map[string]func() {
		c := &counter{}
		return map[string]func(){"First": c.bump, "Second": c.bump}
	})
}

// First's call runs nothing, so the recorder gives the run up. The cleanup
// stands for a test that then fails for a reason of its own.
func TestNothingRanAndFailingCleanup(t *testing.T) {
	t.Cleanup(func() { t.Error("the cleanup found a problem") })
	modelcheck.Conform(t, model(), "Nothing.tla", func() map[string]func() {
		c := &counter{}
		return map[string]func(){"First": func() {}, "Second": c.add}
	})
}

// Only the second run goes wrong: there First's call runs nothing. Each
// run is recorded in a process of its own, which is told which run it is.
func TestSecondRunFails(t *testing.T) {
	modelcheck.Conform(t, model(), "Nothing.tla", func() map[string]func() {
		c := &counter{}
		first := c.add
		if os.Getenv("MODELCHECK_RECORD_RUN") == "1" {
			first = func() {}
		}
		return map[string]func(){"First": first, "Second": c.add}
	})
}

func TestTwice(t *testing.T) {
	modelcheck.Conform(t, model(), "Nothing.tla", adders)
	modelcheck.Conform(t, model(), "Nothing.tla", adders)
}

// load panics inside fill, and the caller recovers. The steps of fill after
// the call never ran.
func TestPanicLeavesTheFunction(t *testing.T) {
	filling := modelcheck.Model{
		File: "broken.go", Function: "counter.fill", Actors: []string{"First", "Second"},
		Sync: map[string]modelcheck.Primitive{"c.mu": {Kind: modelcheck.Mutex}},
	}
	modelcheck.Conform(t, filling, "Nothing.tla", func() map[string]func() {
		c := &counter{}
		fill := func() {
			defer func() { _ = recover() }()
			c.fill()
		}
		return map[string]func(){"First": fill, "Second": fill}
	})
}

func guarding() modelcheck.Model {
	return modelcheck.Model{
		File: "broken.go", Function: "counter.guard", Actors: []string{"First", "Second"},
		Sync: map[string]modelcheck.Primitive{"c.mu": {Kind: modelcheck.Mutex}},
	}
}

// load panics inside guard, and guard's own deferred call recovers. guard
// returns, and nothing but the panic says its last steps were skipped.
func TestPanicIsRecoveredInTheFunction(t *testing.T) {
	modelcheck.Conform(t, guarding(), "Nothing.tla", func() map[string]func() {
		c := &counter{}
		return map[string]func(){"First": c.guard, "Second": c.guard}
	})
}

// The control: with something to load nothing panics, and guard conforms.
func TestGuardConforms(t *testing.T) {
	modelcheck.Conform(t, guarding(), "Nothing.tla", func() map[string]func() {
		c := &counter{n: 1}
		return map[string]func(){"First": c.guard, "Second": c.guard}
	})
}

// A callback the model does not read recovers its own panic, which is no
// panic in a function the model reads.
func TestCallbackRecoversItsOwnPanic(t *testing.T) {
	shielded := guarding()
	shielded.Function = "counter.shielded"
	modelcheck.Conform(t, shielded, "Nothing.tla", func() map[string]func() {
		c := &counter{}
		return map[string]func(){"First": c.shielded, "Second": c.shielded}
	})
}

// The process that records the second run builds the runs in another
// order, as a test that ranges over a map of them may.
func TestRunsBuiltInAnotherOrder(t *testing.T) {
	runs := []modelcheck.Run{modelcheck.OneAtATime("First", "Second"), modelcheck.OneAtATime("Second", "First")}
	if os.Getenv("MODELCHECK_RECORD_RUN") == "1" {
		slices.Reverse(runs)
	}
	modelcheck.Conform(t, model(), "Nothing.tla", adders, runs...)
}

// The first order depends on -short. The second process must still
// have the deadline go test gave the first.
func TestRunDependsOnTheFlags(t *testing.T) {
	if deadline, ok := t.Deadline(); !ok || time.Until(deadline) > 2*time.Minute {
		t.Fatal("the recording lost the two-minute timeout from GOFLAGS")
	}
	order := []string{"First", "Second"}
	if testing.Short() {
		slices.Reverse(order)
	}
	modelcheck.Conform(t, model(), "Nothing.tla", adders,
		modelcheck.OneAtATime(order...), modelcheck.OneAtATime(order[1], order[0]))
}

// First's caller checks what add left and ends itself with t.Fatalf, which
// a test must not call on a goroutine that is not its own.
func TestCallerFailsNow(t *testing.T) {
	modelcheck.Conform(t, model(), "Nothing.tla", func() map[string]func() {
		c := &counter{}
		return map[string]func(){"First": func() {
			c.add()
			t.Fatalf("want 2, got %d", c.n)
		}, "Second": c.add}
	})
}

// First's caller skips the test, which ends its goroutine too.
func TestCallerSkips(t *testing.T) {
	modelcheck.Conform(t, model(), "Nothing.tla", func() map[string]func() {
		c := &counter{}
		return map[string]func(){"First": func() {
			c.add()
			t.Skip("nothing to check today")
		}, "Second": c.add}
	})
}

// held ends its goroutine with the mutex held, as a stub that calls t.Fatal
// inside the function would.
func TestGoexitInsideTheFunction(t *testing.T) {
	holding := model()
	holding.Function = "counter.held"
	modelcheck.Conform(t, holding, "Nothing.tla", func() map[string]func() {
		c := &counter{}
		return map[string]func(){"First": func() { c.held(runtime.Goexit) }, "Second": func() { c.held(func() {}) }}
	})
}

// The outer call comes before a subtest that calls Conform too. The
// recording run of the subtest ends at the outer call.
func TestBeforeASubtest(t *testing.T) {
	modelcheck.Conform(t, model(), "Nothing.tla", adders)
	t.Run("inner", func(t *testing.T) {
		modelcheck.Conform(t, model(), "Nothing.tla", adders)
	})
}
