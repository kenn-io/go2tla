package samename

import (
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func is1(d *desk) bool { return d.got == 0 || d.got == 1 }
func is2(d *desk) bool { return d.got == 0 || d.got == 2 }

// Each function finds in the check what it finds in Go.
func TestTypesThatPrintAlike(t *testing.T) {
	scenariotest.Results(t, fresh, func(d *desk) int { return d.got }, "AsGo", "Otherwise", []scenariotest.ResultCase[*desk, int]{
		{"one UUID twice", (*desk).sameUUID, 1, is1, is2},
		{"the UUIDs of two packages", (*desk).otherUUID, 2, is2, is1},
		{"a switch on one UUID", (*desk).switchGoogles, 1, is1, is2},
		{"a switch on the other", (*desk).switchOwn, 2, is2, is1},
		{"a key of a context", (*desk).sameKey, 1, is1, is2},
		{"a key of the other type", (*desk).otherKey, 2, is2, is1},
		{"one type of two packages of one name", (*desk).sameBox, 1, is1, is2},
		{"both types", (*desk).otherBox, 2, is2, is1},
		{"a slice of the type", (*desk).sameSlice, 1, is1, is2},
		{"a slice of the other", (*desk).otherSlice, 2, is2, is1},
		{"a map of the type", (*desk).sameMap, 1, is1, is2},
		{"a map of the other", (*desk).otherMap, 2, is2, is1},
		{"a pointer to the type", (*desk).samePointer, 1, is1, is2},
		{"a pointer to the other", (*desk).otherPointer, 2, is2, is1},
		{"a struct with the type", (*desk).sameStruct, 1, is1, is2},
		{"a struct with the other", (*desk).otherStruct, 2, is2, is1},
		{"one local type", (*desk).sameLocal, 1, is1, is2},
		{"the local types of two functions", (*desk).otherLocal, 2, is2, is1},
	})
}
