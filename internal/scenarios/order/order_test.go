package order

import (
	"strconv"
	"strings"
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func fresh() *box { return &box{cur: &cell{}} }

// one writes a contract with one rule over the box.
func one(t *testing.T, name, rule string) string {
	t.Helper()
	return scenariotest.Contract(t, "Order", "EXTENDS GoData, Integers\nBox == goHeap[goRoot]\nStopped == goFatal # \"\"\n"+name+" == "+rule+"\n", "INVARIANT "+name)
}

const nilPointer = "panic: runtime error: invalid memory address or nil pointer dereference"

// The model reads an operand beside a call after the call, as gc does. Each
// function runs for real, and the model must end where Go ended, and only
// there.
func TestAnOperandIsReadAfterTheCalls(t *testing.T) {
	for _, test := range []struct {
		name string
		run  func(*box)
		ends func(*box) string
	}{
		{"a value returned beside a call", (*box).readBesideACall, func(b *box) string {
			return `Box["first"] = ` + strconv.Itoa(b.first) + ` /\ Box["second"] = ` + strconv.Itoa(b.second)
		}},
		{"a place the call moves", (*box).placeTheCallMoves, func(b *box) string {
			return `goHeap[Box["old"]]["n"] = ` + strconv.Itoa(b.old.n) + ` /\ goHeap[Box["cur"]]["n"] = ` + strconv.Itoa(b.cur.n)
		}},
		{"what an operator assignment reads", (*box).addToWhatACallChanges, func(b *box) string {
			return `Box["n"] = ` + strconv.Itoa(b.n)
		}},
		{"a call in the place before a call in the value", (*box).callInThePlace, func(b *box) string {
			return `Box["first"] = ` + strconv.Itoa(b.first) + ` /\ goHeap[Box["cur"]]["n"] = ` + strconv.Itoa(b.cur.n)
		}},
		{"a closure stored", (*box).storeAClosure, counted},
		{"a constant that names a call", (*box).aConstant, counted},
		{"&& with a false left side", (*box).andStops, counts},
		{"&& with a true left side", (*box).andGoesOn, counts},
		{"|| with a true left side", (*box).orStops, counts},
		{"|| with a false left side", (*box).orGoesOn, counts},
	} {
		t.Run(test.name, func(t *testing.T) {
			b := fresh()
			test.run(b)
			ends := test.ends(b)
			scenariotest.WithContract(scenariotest.Actor(fresh, test.run), one(t, "AsGo", `GoDone("A") => `+ends)).Verify(t)
			scenariotest.WithContract(scenariotest.Actor(fresh, test.run), one(t, "NotGo", `GoDone("A") => ~(`+ends+`)`)).ExpectViolation(t, "NotGo")
		})
	}
}

// counted is what bump and the assignment to first leave.
func counted(b *box) string {
	return `Box["n"] = ` + strconv.Itoa(b.n) + ` /\ Box["first"] = ` + strconv.Itoa(b.first)
}

// counts is what a short circuit leaves: whether the call on the right ran.
func counts(b *box) string {
	return `Box["first"] = ` + strconv.Itoa(b.first) + ` /\ Box["second"] = ` + strconv.Itoa(b.second)
}

// Go runs the calls, then reads the operands, then assigns left to right. A
// read or a store that stops the program leaves the calls, and the stores
// before it, done. The model must stop in the state Go stops in.
func TestAStopLeavesWhatCameBeforeItDone(t *testing.T) {
	for _, test := range []struct {
		name  string
		run   func(*box)
		field string
	}{
		{"the call beside a read that stops", (*box).stopBesideACall, "n"},
		{"the store before it", (*box).storeThenStop, "first"},
		{"the call on its right", (*box).callThenStop, "n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			b := fresh()
			message := scenariotest.GoPanic(t, b, test.run)
			if got := map[string]int{"first": b.first, "n": b.n}[test.field]; got != 1 {
				t.Fatalf("Go leaves %s at %d, and the fixture is written to leave 1", test.field, got)
			}
			failure := scenariotest.Panic(t, scenariotest.WithContract(scenariotest.Actor(fresh, test.run), one(t, "Done", `Stopped => Box["`+test.field+`"] = 1`)))
			if got := failure.State["fatal error"]; !strings.HasPrefix(got, message+" at order.go:") || failure.Broke != "" {
				t.Errorf("fatal error %q and broken rule %q, want Go's %q, where, and no rule", got, failure.Broke, message)
			}
			// Control: the stopped state breaks a rule that says it was
			// not done.
			scenariotest.StopBreaks(t, scenariotest.WithContract(scenariotest.Actor(fresh, test.run), one(t, "Undone", `Stopped => Box["`+test.field+`"] = 0`)), "Undone")
		})
	}
}

// A caller written as a function literal calls the code it checks.
func TestACallerCallsTheCodeItChecks(t *testing.T) {
	contract := one(t, "Bumped", `GoDone("A") => Box["n"] = 1`)
	scenariotest.WithContract(scenariotest.Actor(fresh, func(b *box) { b.bump() }), contract).Verify(t)
	// Control: a caller that calls it twice breaks the rule.
	scenariotest.WithContract(scenariotest.Actor(fresh, func(b *box) {
		b.bump()
		b.bump()
	}), contract).ExpectViolation(t, "Bumped")
}

// Setup has no place in the state, so the message of a stop in it names
// the statement it is in.
func TestAStopInSetupNamesItsStatement(t *testing.T) {
	setUp := scenariotest.Actor(setupTwoStops, (*box).idle)
	failure := scenariotest.Panic(t, scenariotest.WithContract(setUp, one(t, "Holds", "TRUE")))
	if got, want := failure.State["fatal error"], nilPointer+" at order.go:130:2"; got != want {
		t.Errorf("fatal error %q, want the statement's position: %q", got, want)
	}
}
