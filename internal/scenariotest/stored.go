package scenariotest

import (
	"testing"

	"go.kenn.io/go2tla"
)

// Actor builds a scenario for a contract that names its only caller A.
func Actor[T any](setup func() T, run func(T)) go2tla.Scenario[T] {
	return go2tla.Scenario[T]{Setup: setup, Actors: map[string]func(T){"A": run}}
}

// TwoActors builds a scenario for a contract naming First and Second.
func TwoActors[T any](setup func() T, first, second func(T)) go2tla.Scenario[T] {
	return go2tla.Scenario[T]{Setup: setup, Actors: map[string]func(T){"First": first, "Second": second}}
}

// Stored requires A to have stored n in out by the time it returns.
func Stored(t *testing.T, n int) string {
	t.Helper()
	return Contract(t, "Stored",
		"EXTENDS GoData, Integers\nStored == GoDone(\"A\") => goHeap[goRoot][\"out\"] = "+Int(n)+"\n", "INVARIANT Stored")
}

type StoreCase[T any] = struct {
	Name         string
	Run, Control func(T)
}

// Stores42 holds both models to what Go stores. The control changes the
// construct under test and must store a different number in both runs.
func Stores42[T any](t *testing.T, setup func() T, out func(T) int, rows []StoreCase[T]) {
	t.Helper()
	for _, r := range rows {
		t.Run(r.Name, func(t *testing.T) {
			if got := out(Run(t, setup, r.Run)); got != 42 {
				t.Fatalf("Go stores %d, and the fixture is written to store 42", got)
			}
			other := out(Run(t, setup, r.Control))
			if other == 42 {
				t.Fatal("the control stores 42 in Go too, so it controls nothing")
			}
			want := Stored(t, 42)
			WithContract(Actor(setup, r.Run), want).Verify(t)
			control := Actor(setup, r.Control)
			WithContract(control, want).ExpectViolation(t, "Stored")
			WithContract(control, Stored(t, other)).Verify(t)
		})
	}
}
