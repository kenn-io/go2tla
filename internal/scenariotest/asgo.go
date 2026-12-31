package scenariotest

import (
	"strconv"
	"testing"
)

// AsGo takes one named deterministic actor per row. ends describes its final Go state in TLA+ with Box as goHeap[goRoot].
func AsGo[T any](t *testing.T, setup func() T, rows map[string]func(T), ends func(T) string) {
	t.Helper()
	for name, run := range rows {
		t.Run(name, func(t *testing.T) {
			state := setup()
			run(state)
			want := ends(state)
			t.Logf("Go left %s", want)

			check := Actor(setup, run)
			rule := func(name, predicate string) string {
				return Contract(t, name, "EXTENDS GoData, Integers\nBox == goHeap[goRoot]\n"+
					name+" == GoDone(\"A\") => "+predicate+"\n", "INVARIANT "+name)
			}
			WithContract(check, rule("AsGo", "("+want+")")).Verify(t)
			WithContract(check, rule("NotGo", "~("+want+")")).ExpectViolation(t, "NotGo")
		})
	}
}

// GoPanic returns the panic message from running the actor in Go.
// Construct the state first so a setup panic cannot pass the check.
func GoPanic[T any](t *testing.T, state T, run func(T)) (message string) {
	t.Helper()
	defer func() {
		err, ok := recover().(error)
		if !ok {
			t.Fatal("Go runs this function without a panic, and the fixture is written to stop there")
		}
		message = "panic: " + err.Error()
	}()
	run(state)
	return ""
}

// Run requires the Go actor to return normally, including when it recovers a panic.
func Run[T any](t *testing.T, setup func() T, run func(T)) T {
	t.Helper()
	b := setup()
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("Go does not run this function to its return: %v", r)
		}
	}()
	run(b)
	return b
}

// Bool and Int render Go results in TLA+ predicates.
func Bool(b bool) string {
	if b {
		return "TRUE"
	}
	return "FALSE"
}

func Int(n int) string {
	value := strconv.Itoa(n)
	if n < 0 {
		return "(0 - " + value[1:] + ")"
	}
	return value
}
