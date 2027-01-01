package syscall

import (
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func is1(d *Desk) bool { return d.Got == 0 || d.Got == 1 }
func is2(d *Desk) bool { return d.Got == 0 || d.Got == 2 }

// Each function finds in the check what it finds in Go.
func TestTypesThatPrintAlike(t *testing.T) {
	scenariotest.Results(t, New, func(d *Desk) int { return d.Got }, "AsGo", "Otherwise", []scenariotest.ResultCase[*Desk, int]{
		{"the same number", (*Desk).Same, 1, is1, is2},
		{"two numbers of the library", (*Desk).Library, 2, is2, is1},
	})
}

// The check does not run an Is of the package's own, and says so.
func TestAnIsOfItsOwnIsNotTheLibrarys(t *testing.T) {
	if got := scenariotest.Run(t, New, (*Desk).Matches).Got; got != 1 {
		t.Fatalf("Go gives %d", got)
	}
	scenariotest.UnfinishedBecause(t, scenariotest.One(New, (*Desk).Matches, "Any", is1), "an Is or Unwrap method of its own")
}
