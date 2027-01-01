package fmt

import (
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func is1(d *Desk) bool { return d.Got == 0 || d.Got == 1 }
func is2(d *Desk) bool { return d.Got == 0 || d.Got == 2 }

// Each function finds in the check what it finds in Go.
func TestTypesThatPrintAlike(t *testing.T) {
	scenariotest.Results(t, New, func(d *Desk) int { return d.Got }, "AsGo", "Otherwise", []scenariotest.ResultCase[*Desk, int]{
		{"a type wrapError", (*Desk).Own, 1, is1, is2},
		{"an error of the library", (*Desk).Library, 2, is2, is1},
	})
}
