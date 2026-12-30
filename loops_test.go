package modelcheck_test

import (
	"strings"
	"testing"

	"go.kenn.io/go2tla"
)

// contract writes a contract and its config, and returns the contract's path.
func contract(t *testing.T, module, body string, invariants ...string) string {
	t.Helper()
	return modelcheck.ContractForTest(t, module, body, invariants...)
}

// A for loop repeats while its condition holds. Bound to the contract, the
// condition stops the loop; left unbound, the loop may go around any number
// of times.
func TestForLoopRepeatsWhileItsConditionHolds(t *testing.T) {
	// The count stops at 4 so the unbounded loop still has finitely many states.
	const retries = `EXTENDS Naturals
VARIABLES tries, gaveUp
vars == <<tries, gaveUp>>
Init == tries = 0 /\ gaveUp = FALSE
Try(self) == tries' = (IF tries < 4 THEN tries + 1 ELSE tries) /\ UNCHANGED gaveUp
GiveUp(self) == gaveUp' = TRUE /\ UNCHANGED tries
AtMostThreeTries == tries <= 3
GivesUpOnlyAfterThreeTries == gaveUp => tries = 3
`
	path := contract(t, "Retries", retries, "AtMostThreeTries", "GivesUpOnlyAfterThreeTries")
	model := modelcheck.Model{
		File: "testdata/loops/loops.go", Function: "client.send", Actors: []string{"Sender"},
		Calls: map[string][]string{"c.try": {"Try"}, "c.giveUp": {"GiveUp"}},
		Conditions: map[string]string{
			"i < attempts": "tries < 3",
			"c.try()":      "FALSE", // every try fails
		},
	}
	modelcheck.Verify(t, model, path)

	// Unbound, the loop can exit before three tries and can go on past them.
	delete(model.Conditions, "i < attempts")
	early := modelcheck.ExpectViolation(t, model, contract(t, "Retries", retries, "GivesUpOnlyAfterThreeTries"), "GivesUpOnlyAfterThreeTries")
	wantLastStep(t, early, "giving up early", "c.giveUp / GiveUp")
	late := modelcheck.ExpectViolation(t, model, contract(t, "Retries", retries, "AtMostThreeTries"), "AtMostThreeTries")
	if tries := strings.Count(strings.Join(late.Steps, "\n"), "c.try / Try"); tries != 4 {
		t.Errorf("want four trips around the loop, got %d:\n%v", tries, late)
	}
}

const closingSteps = `EXTENDS Naturals
VARIABLES closed, finished
vars == <<closed, finished>>
Init == closed = 0 /\ finished = FALSE
Close(self) == closed' = (IF closed < 2 THEN closed + 1 ELSE closed) /\ UNCHANGED finished
Done(self) == finished' = TRUE /\ UNCHANGED closed
`

func closingModel() modelcheck.Model {
	return modelcheck.Model{
		File: "testdata/loops/loops.go", Function: "pool.closeAll", Actors: []string{"Closer"},
		Calls: map[string][]string{"c.close": {"Close"}, "p.done": {"Done"}},
	}
}

// A range loop runs its body once per element. The checker does not know how
// many there are, so it explores none, one, and more, including the trips
// that continue past the rest of the body.
func TestRangeLoopRunsAnyNumberOfTimes(t *testing.T) {
	const closing = closingSteps + `ClosesSomething == finished => closed > 0
ClosesAtMostOne == closed <= 1
`
	model := closingModel()
	modelcheck.ExpectViolation(t, model, contract(t, "Closing", closing, "ClosesSomething"), "ClosesSomething")
	twice := modelcheck.ExpectViolation(t, model, contract(t, "Closing", closing, "ClosesAtMostOne"), "ClosesAtMostOne")
	if closes := strings.Count(strings.Join(twice.Steps, "\n"), "c.close / Close"); closes != 2 {
		t.Errorf("want two elements closed, got %d:\n%v", closes, twice)
	}

	// One idle connection: the loop runs while nothing is closed yet.
	model.Conditions = map[string]string{"range conns": "closed < 1", "c.busy()": "FALSE"}
	modelcheck.Verify(t, model, contract(t, "Closing", closing, "ClosesSomething", "ClosesAtMostOne"))
}

// A switch on a value takes the first case that equals it. Each case binds as
// the comparison it stands for.
func TestSwitchOnAValueTakesTheMatchingCase(t *testing.T) {
	const commands = `VARIABLES stopped, started, logged
vars == <<stopped, started, logged>>
Init == stopped = {} /\ started = {} /\ logged = {}
Stop(self) == stopped' = stopped \cup {self} /\ UNCHANGED <<started, logged>>
Start(self) == started' = started \cup {self} /\ UNCHANGED <<stopped, logged>>
Log(self) == logged' = logged \cup {self} /\ UNCHANGED <<stopped, started>>
EachCommandDoesItsOwnWork == /\ stopped \subseteq {"Stopper"}
                             /\ started \subseteq {"Restarter"}
                             /\ logged \subseteq {"Other"}
`
	path := contract(t, "Commands", commands, "EachCommandDoesItsOwnWork")
	model := modelcheck.Model{
		File: "testdata/loops/loops.go", Function: "worker.handle",
		Actors: []string{"Stopper", "Restarter", "Other"},
		Calls:  map[string][]string{"w.stop": {"Stop"}, "w.start": {"Start"}, "w.log": {"Log"}},
		Conditions: map[string]string{
			`kind == "stop"`:    `self = "Stopper"`,
			`kind == "start"`:   "FALSE",
			`kind == "restart"`: `self = "Restarter"`,
		},
	}
	modelcheck.Verify(t, model, path)

	// Control: with a case unbound, a caller may take it or pass it by.
	delete(model.Conditions, `kind == "restart"`)
	modelcheck.ExpectViolation(t, model, path, "EachCommandDoesItsOwnWork")
}

// A defer statement in a loop defers its call again on each trip. Bound, it
// needs a loop that ends: one that can run any number of times would give the
// checker a search without end. Left unbound, the call changes nothing.
func TestDeferInALoopNeedsALoopThatEnds(t *testing.T) {
	model := modelcheck.Model{
		File: "testdata/loops/loops.go", Function: "lockEach", Actors: []string{"First"},
		Calls: map[string][]string{"l.Lock": {"Acquire"}, "l.Unlock": {"Release"}},
	}
	rejectedBy(t, model, "Locks", "loops.go:66:3: defer l.Unlock is in the loop at testdata/loops/loops.go:64:2, which can run any number of times", `bind the condition "range locks"`)
	model.Conditions = map[string]string{"range locks": "more"}
	generated := mustGenerate(t, model, "Locks")
	if !strings.Contains(generated, "loops.go:66:3 deferred l.Unlock / Release") {
		t.Fatalf("the deferred unlock in the loop has no step:\n%s", generated)
	}
	// A for loop is limited by its condition, and one without a condition
	// cannot be.
	const code = "package each\n\nfunc count(n int) {\n\tfor i := 0; i < n; i++ {\n\t\tdefer note()\n\t}\n\tfor {\n\t\tdefer note()\n\t\tbreak\n\t}\n}\n\nfunc note() {}\n"
	source := writeSource(t, "each.go", code)
	counted := modelcheck.Model{File: source, Function: "count", Actors: []string{"First"}, Calls: map[string][]string{"note": {"Note"}}}
	rejectedBy(t, counted, "Notes", `each.go:5:3: defer note is in the loop at`, `bind the condition "i < n"`)
	counted.Conditions = map[string]string{"i < n": "more"}
	rejectedBy(t, counted, "Notes", "each.go:8:3: defer note is in the loop at", "which has no condition to bind")

	model.Conditions = nil
	delete(model.Calls, "l.Unlock")
	generated = mustGenerate(t, model, "Locks")
	if strings.Contains(generated, "l.Unlock") {
		t.Fatalf("an unbound deferred call has a step:\n%s", generated)
	}
}
