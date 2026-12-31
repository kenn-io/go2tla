package counter

import (
	"testing"

	"go.kenn.io/go2tla"
)

func model() go2tla.Model {
	return go2tla.Model{
		File: "counter.go", Function: "counter.add", Actors: []string{"First", "Second"},
		Assigns: map[string][]string{"n": {"Read"}, "c.n": {"Write"}},
		Sync:    map[string]go2tla.Primitive{"c.mu": {Kind: go2tla.Mutex}},
	}
}

// callers gives both actors one counter, as the model's one mutex says.
func callers() map[string]func() {
	c := &counter{}
	return map[string]func(){"First": c.add, "Second": c.add}
}

func TestAddKeepsEveryUpdate(t *testing.T) {
	go2tla.Verify(t, model(), "StaleWrite.tla")
}

// The model must allow what add really does: each caller alone, in both
// orders.
func TestAddConforms(t *testing.T) {
	go2tla.Conform(t, model(), "StaleWrite.tla", callers)
}

// Second gets to its Lock while First holds the mutex, and takes it only
// after First has unlocked.
func TestAddConformsInterleaved(t *testing.T) {
	go2tla.Conform(t, model(), "StaleWrite.tla", callers,
		go2tla.Interleave("First", "First", "Second", "First", "Second", "Second"))
}

// The recording run must find a subtest by its name, whatever is in it.
func TestSubtest(t *testing.T) {
	t.Run("a.b (c)", func(t *testing.T) {
		go2tla.Conform(t, model(), "StaleWrite.tla", callers)
	})
}

var firstFirst, secondFirst = go2tla.OneAtATime("First", "Second"), go2tla.OneAtATime("Second", "First")

// A test may call Conform after one of its subtests did.
func TestAfterASubtest(t *testing.T) {
	t.Run("inner", func(t *testing.T) {
		go2tla.Conform(t, model(), "StaleWrite.tla", callers, secondFirst)
	})
	go2tla.Conform(t, model(), "StaleWrite.tla", callers, firstFirst)
}
