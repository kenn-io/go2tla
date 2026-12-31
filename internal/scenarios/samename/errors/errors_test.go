package errors

import (
	"strings"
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
		{"a type wrapError", (*Desk).Wrapped, 1, is1, is2},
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

// The model's own name for an error of the library counts as a type that prints
// alike, also where the program makes no such error.
func TestALibrarysErrorCountsAsAlike(t *testing.T) {
	check := go2tla.Scenario[*Desk]{Setup: New, Actors: map[string]func(*Desk){"a": (*Desk).Plain}}
	path := scenariotest.Contract(t, "Differs", "EXTENDS GoData\nDiffers == goHeap[goRoot][\"Got\"] # <<\"*errors.errorString\", 1>>\n", "INVARIANT Differs")
	if err := scenariotest.WithContract(check, path).Check(t.Context()); err == nil || !strings.Contains(err.Error(), "GoTypeOf") {
		t.Errorf("want the contract refused, got: %v", err)
	}
}
