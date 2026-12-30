package structs

import (
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func heldOne(h *holder) bool   { return !h.done || h.n == 1 }
func heldTwo(h *holder) bool   { return !h.done || h.n == 2 }
func heldThree(h *holder) bool { return !h.done || h.n == 3 }
func anyHolder(h *holder) bool { return true }

// *p reads the struct a pointer points to whole: a copy keeps its value
// when the struct changes after, where a second pointer sees the change;
// *p = v replaces it; a function given *p gets a copy.
func TestAStructIsCopiedThroughItsPointer(t *testing.T) {
	scenariotest.Results(t, withRequest, func(b *holder) int { return b.n }, "Holds", "Fails", []scenariotest.ResultCase[*holder, int]{
		{"snapshot", (*holder).snapshot, 1, heldOne, heldTwo},
		{"replace", (*holder).replace, 2, heldTwo, heldOne},
		{"passed", (*holder).passed, 3, heldThree, heldTwo},
	})

	// Control: a second pointer sees the change the copy does not.
	scenariotest.Breaks(t, withRequest, (*holder).alias, "One", heldOne)
}

// *p of a nil pointer stops the program.
func TestACopyThroughANilPointerStops(t *testing.T) {
	scenariotest.PanicWithPrefix(t, scenariotest.One(withRequest, (*holder).nilCopy, "Any", anyHolder), "",
		"panic: runtime error: invalid memory address or nil pointer dereference")
}
