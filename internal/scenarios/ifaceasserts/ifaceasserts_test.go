package ifaceasserts

import (
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func checkStored(t *testing.T, rows []scenariotest.StoreCase[*box]) {
	t.Helper()
	for _, r := range rows {
		t.Run(r.Name, func(t *testing.T) {
			want := scenariotest.Run(t, fresh, r.Run).out
			if scenariotest.Run(t, fresh, r.Control).out == want {
				t.Fatalf("the control stores %d in Go, as the run does", want)
			}
			contract := scenariotest.Stored(t, want)
			scenariotest.WithContract(scenariotest.Actor(fresh, r.Run), contract).Verify(t)
			scenariotest.WithContract(scenariotest.Actor(fresh, r.Control), contract).ExpectViolation(t, "Stored")
		})
	}
}

// A type assertion to an interface type holds where the type the
// interface holds has the interface's methods, as in Go: a pointer to a
// type of the package, errors.Join's error, fmt.Errorf's with %w and
// errors.New's each by the methods Go gives them. Each control holds a
// type that Go answers the other way for, and stores another number, in
// Go and in the model.
func TestAnAssertionToAnInterfaceAsksForItsMethods(t *testing.T) {
	checkStored(t, []scenariotest.StoreCase[*box]{
		{"a pointer that implements it", (*box).pointer, (*box).pointerControl},
		{"a value whose method set lacks it", (*box).byValue, (*box).byValueControl},
		{"a nil interface", (*box).none, (*box).noneControl},
		{"the value it gives", (*box).closed, (*box).closedOnce},
		{"errors.Join", (*box).join, (*box).wrap},
		{"a wrapped error", (*box).wrap, (*box).bare},
		{"errors.New", (*box).bare, (*box).join},
		{"an error of the package", (*box).own, (*box).join},
		{"Unwrap of a wrap", (*box).unwrapWrapped, (*box).unwrapOther},
		{"what a failed assertion gives", (*box).failed, (*box).failedControl},
		{"a context is an any", (*box).anyContext, (*box).anyNil},
		{"Error through an interface of the package", (*box).texted, (*box).textedControl},
	})
}

// A type switch takes a case of an interface type where the value has its
// methods, in the order the cases are written, and the case's variable
// holds the value as that interface.
func TestATypeSwitchCaseOfAnInterfaceType(t *testing.T) {
	checkStored(t, []scenariotest.StoreCase[*box]{
		{"an error", (*box).switchError, (*box).switchCloser},
		{"a closer", (*box).switchCloser, (*box).switchError},
		{"a list with an interface", (*box).switchPlain, (*box).switchDefault},
		{"nil", (*box).switchNil, (*box).switchPlain},
		{"default", (*box).switchDefault, (*box).switchNil},
		{"the variable keeps the value", (*box).switchKeeps, (*box).switchError},
	})
}

// An error a call outside the package returned holds a type the check does
// not know, so asking it for a method ends the check, as asking it for a
// type does. Every error is an error, so asking for that does not.
func TestAnOutsideValueEndsTheCheckUnlessEveryValueAnswers(t *testing.T) {
	scenariotest.UnfinishedBecause(t, scenariotest.WithContract(scenariotest.Actor(fresh, (*box).outside), scenariotest.Stored(t, 0)),
		"this type assertion asks whether a value of another package has the methods of interface{Unwrap() error}, and the check does not know its type")
	scenariotest.WithContract(scenariotest.Actor(fresh, (*box).outsideError), scenariotest.Stored(t, 13)).Verify(t)
	scenariotest.WithContract(scenariotest.Actor(fresh, (*box).outsideError), scenariotest.Stored(t, 0)).ExpectViolation(t, "Stored")
}

// fmt.Errorf's error with no %w has no Unwrap method in Go, and one with a
// nil %w has one. The model does not tell the two apart, so asking ends
// the check where they would answer differently.
func TestAnErrorfWithNothingWrappedEndsTheCheck(t *testing.T) {
	if got := scenariotest.Run(t, fresh, (*box).printed).out; got != 5 {
		t.Fatalf("Go stores %d", got)
	}
	scenariotest.UnfinishedBecause(t, scenariotest.WithContract(scenariotest.Actor(fresh, (*box).printed), scenariotest.Stored(t, 5)),
		"whether an error fmt.Errorf made with no %w, or with a nil one, has the methods of interface{Unwrap() error}")
}

// Unwrap on errors.Join's error gives a slice the model does not make, so
// the check ends there rather than guess its length.
func TestUnwrapOfAJoinEndsTheCheck(t *testing.T) {
	if got := scenariotest.Run(t, fresh, (*box).unwrapJoined).out; got != 2 {
		t.Fatalf("Go stores %d", got)
	}
	scenariotest.UnfinishedBecause(t, scenariotest.WithContract(scenariotest.Actor(fresh, (*box).unwrapJoined), scenariotest.Stored(t, 2)),
		"is called on an error errors.New, fmt.Errorf or errors.Join made, which the check does not run")
}

// A stub for a method of an interface stands in for it on an error the
// library made, as it does on any value of another package.
func TestAStubStandsInForUnwrapOfAJoin(t *testing.T) {
	if got := scenariotest.Run(t, fresh, (*box).stubbedJoin).out; got != 2 {
		t.Fatalf("Go stores %d", got)
	}
	stubbed := scenariotest.Actor(fresh, (*box).stubbedJoin)
	stubbed.Stubs = map[string]any{"causes.Unwrap": func(c causes) []error { return []error{nil, nil} }}
	scenariotest.WithContract(stubbed, scenariotest.Stored(t, 2)).Verify(t)
	scenariotest.WithContract(stubbed, scenariotest.Stored(t, 3)).ExpectViolation(t, "Stored")
}
