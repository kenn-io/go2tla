package errors

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func is1(d *Desk) bool { return d.Got == 0 || d.Got == 1 }
func is2(d *Desk) bool { return d.Got == 0 || d.Got == 2 }

// Each function finds in the check what it finds in Go.
func TestTypesThatPrintAlike(t *testing.T) {
	scenariotest.Results(t, New, func(d *Desk) int { return d.Got }, "AsGo", "Otherwise", []scenariotest.ResultCase[*Desk, int]{
		{"a type errorString", (*Desk).Plain, 1, is1, is2},
		{"a type joinError", (*Desk).Joined, 1, is1, is2},
		{"an error of the library", (*Desk).Library, 2, is2, is1},
		{"an assertion alone", (*Desk).Asserted, 2, is2, is1},
		{"what fmt prints", (*Desk).Printed, 1, is1, is2},
	})
}

func tells1(d *Desk) bool { return d.Got == 0 || d.Got == 1 }
func tells2(d *Desk) bool { return d.Got == 0 || d.Got == 2 }

// A type switch tells an error of the library from one of the package.
func TestASwitchTellsThemApart(t *testing.T) {
	if got := scenariotest.Run(t, New, (*Desk).Tells).Got; got != 1 {
		t.Fatalf("Go gives %d", got)
	}
	scenariotest.Verify(t, New, (*Desk).Tells, "Tells", tells1)
	scenariotest.Breaks(t, New, (*Desk).Tells, "Swapped", tells2)
}

// A contract asks for the name Go prints, which the model has for the library's
// error. So one is refused where an error of the package's own is in an interface.
func TestAContractOfAnOwnErrorStringIsRefused(t *testing.T) {
	check := go2tla.Scenario[*Desk]{Setup: New, Actors: map[string]func(*Desk){"a": (*Desk).Keep}}
	scenariotest.Refused(t, check, "another type that prints as *errors.errorString, which a contract cannot tell apart: state the rules in Go")
}

// It may ask about one, which no state then holds.
func TestAContractReadsTheLibrarysErrorString(t *testing.T) {
	check := go2tla.Scenario[*Desk]{Setup: New, Actors: map[string]func(*Desk){"a": (*Desk).Ask}}
	pair := func(op string) string {
		return scenariotest.Contract(t, "Pair", "EXTENDS GoData\nPair == LET e == goHeap[goRoot][\"Err\"] IN GoDone(\"a\") => e "+op+" <<\"*errors.errorString\", GoValueOf(e)>>\n", "INVARIANT Pair")
	}
	scenariotest.WithContract(check, pair("=")).Verify(t)
	scenariotest.WithContract(check, pair("#")).ExpectViolation(t, "Pair")
}
