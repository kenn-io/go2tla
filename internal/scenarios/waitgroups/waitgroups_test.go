package waitgroups

import (
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

type actors = map[string]func(*crew)

func one(setup func() *crew, a actors, name string, rule func(*crew) bool) modelcheck.Scenario[*crew] {
	return modelcheck.Scenario[*crew]{Setup: setup, Actors: a, Rules: map[string]func(*crew) bool{name: rule}}
}

func sawSix(c *crew) bool   { return !modelcheck.Done("a") || c.seen == 6 }
func sawThree(c *crew) bool { return !modelcheck.Done("a") || c.seen == 3 }

// The shape most Go code waits for its goroutines in: a local WaitGroup,
// Add before each go statement, a deferred Done in the goroutine, and Wait.
// Wait sees every job added. Without it, the jobs may not be added yet.
func TestALoopWaitsForEveryGoroutine(t *testing.T) {
	one(fresh, actors{"a": (*crew).loop}, "Six", sawSix).Verify(t, "")
	one(fresh, actors{"a": (*crew).loopWithoutWaiting}, "Six", sawSix).ExpectViolation(t, "", "Six")
}

// The same with the WaitGroup passed to each worker by pointer, one made
// by &sync.WaitGroup{}, and with WaitGroup.Go.
func TestAWaitGroupByPointerAndByGo(t *testing.T) {
	one(fresh, actors{"a": (*crew).withPointer}, "Six", sawSix).Verify(t, "")
	one(fresh, actors{"a": (*crew).withPointer}, "Three", sawThree).ExpectViolation(t, "", "Three")
	one(fresh, actors{"a": (*crew).madeGroup}, "Six", sawSix).Verify(t, "")
	one(fresh, actors{"a": (*crew).madeGroup}, "Three", sawThree).ExpectViolation(t, "", "Three")
	one(fresh, actors{"a": (*crew).viaGo}, "Six", sawSix).Verify(t, "")
	one(fresh, actors{"a": (*crew).viaGo}, "Three", sawThree).ExpectViolation(t, "", "Three")
}

// A WaitGroup held in a struct waits for the workers that count it down.
func TestWaitWaitsForEveryWorker(t *testing.T) {
	one(fresh, actors{"a": (*crew).run}, "Three", sawThree).Verify(t, "")
	one(fresh, actors{"a": (*crew).runWithoutWaiting}, "Three", sawThree).ExpectViolation(t, "", "Three")
}

// A count Setup added is brought down by the callers, and a caller that
// waits sees both done.
func TestSetupAdds(t *testing.T) {
	two := func(c *crew) bool { return !modelcheck.Done("c") || c.seen == 2 }
	a := actors{"a": (*crew).work, "b": (*crew).work, "c": (*crew).waitAll}
	one(expecting, a, "Two", two).Verify(t, "")
	one(expecting, a, "One", func(c *crew) bool { return !modelcheck.Done("c") || c.seen == 1 }).ExpectViolation(t, "", "One")
}

// A count below zero and a nil *sync.WaitGroup stop the program, as in
// Go, and a Wait in Setup that nothing can end ends the check.
func TestWhatStops(t *testing.T) {
	any := func(c *crew) bool { return true }
	stopped := scenariotest.Panic(t, one(fresh, actors{"a": (*crew).doneTooOften}, "Any", any), "")
	if want := "sync: negative WaitGroup counter"; !strings.Contains(stopped.Error(), want) {
		t.Errorf("want %q, got: %v", want, stopped)
	}
	stopped = scenariotest.Panic(t, one(fresh, actors{"a": (*crew).nilGroup}, "Any", any), "")
	if want := "nil pointer dereference"; !strings.Contains(stopped.Error(), want) {
		t.Errorf("want %q, got: %v", want, stopped)
	}
	scenariotest.UnfinishedBecause(t, one(waitsInSetup, actors{"a": (*crew).work}, "Any", any), "",
		"Setup runs alone, and it would wait here for good")
}

// A copy of a sync.WaitGroup is refused. go vet reports the copy, so the
// fixture is under testdata, where it is read and never built.
func TestACopyOfAWaitGroupIsRefused(t *testing.T) {
	for actor, want := range map[string]string{
		"copyIt":     "copies a sync.WaitGroup, which Go says not to copy",
		"copyHolder": "its field wg is a sync.WaitGroup, which Go says not to copy",
	} {
		check := modelcheck.SourceScenario{File: "testdata/copy/copy.go", Setup: "fresh", Actors: map[string]string{"A": actor}}
		if _, err := check.Generate("X"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: want %q, got: %v", actor, want, err)
		}
	}
}

// A *sync.WaitGroup embedded in a struct is refused.
func TestAnEmbeddedWaitGroupPointerIsRefused(t *testing.T) {
	scenariotest.Refused(t, one(fresh, actors{"a": (*crew).embeddedPointer}, "Any", func(c *crew) bool { return true }),
		"is a method of a *sync.WaitGroup embedded in a struct")
}
