package structs

import (
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

// An array of structs of booleans, integers and strings is a value: its
// elements are written whole and by field, a copy of it is its own, and
// == compares it element by element.
func TestAnArrayOfStructsIsAValue(t *testing.T) {
	shelf34 := func(s *shelf) bool { return !s.done || s.n == 34 && s.ok }
	scenariotest.Verify(t, newShelf, (*shelf).fill, "Copied", shelf34)
	scenariotest.Breaks(t, newShelf, (*shelf).fillControl, "Copied", shelf34)

	shelf3 := func(s *shelf) bool { return !s.done || s.n == 3 && s.ok }
	scenariotest.Verify(t, newShelf, (*shelf).each, "Ranged", shelf3)
	shelf4 := func(s *shelf) bool { return !s.done || s.n == 4 }
	scenariotest.Breaks(t, newShelf, (*shelf).each, "Ranged", shelf4)

	shelf6 := func(s *shelf) bool { return !s.done || s.n == 6 && s.ok }
	scenariotest.Verify(t, newShelf, (*shelf).localArray, "Local", shelf6)
	shelf7 := func(s *shelf) bool { return !s.done || s.n == 7 }
	scenariotest.Breaks(t, newShelf, (*shelf).localArray, "Local", shelf7)
}

// An index past the end stops as Go stops.
func TestAnArrayOfStructsStopsPastItsEnd(t *testing.T) {
	scenariotest.Panic(t, scenariotest.One(newShelf, (*shelf).pastEnd, "Any", func(s *shelf) bool { return true }), "",
		"panic: runtime error: index out of range [2] with length 2")
}

// An element's address, as & takes it and a method with a pointer receiver
// does, is refused: the array is a value the model holds whole. So is an
// array of structs that hold a pointer, or of an instance of another
// package's generic struct, and a field's address taken through an index
// that may change.
func TestAnArrayOfStructsElementsAddressIsRefused(t *testing.T) {
	scenariotest.Refusals(t, newShelf, "Any", func(*shelf) bool { return true }, []scenariotest.Refusal[*shelf]{
		{(*shelf).addressed, "&s.index.artifacts[0] takes the address of a variable or a field"},
		{(*shelf).grown, "s.index.artifacts[0].grow calls a method with a pointer receiver on a value"},
		{(*shelf).fieldAddressed, "takes the address of s.index.artifacts[i].size only where s.index.artifacts[i] indexes its array with a constant"},
		{(*shelf).genericRows, "variable rows: a scenario check does not read generic types"},
		{(*shelf).labelsDiffer, "parameter a: a scenario check reads an array only of booleans, integers or strings, or of structs whose fields are those, and this is a [1]labeled: its field label is a kept.Label[int] (a scenario check does not read generic types)"},
		{(*shelf).loops, "and this is a [1]looped: its field next is a *[1]looped"},
		{(*shelf).pointered, "an array only of booleans, integers or strings, or of structs whose fields are those, and this is a [1]struct{next *shelf}"},
	})
}

// An index of a slice read from an array is read once, at the &, as any
// index of a slice is.
func TestASliceIndexReadFromAnArrayIsKeptAtTheAddress(t *testing.T) {
	scenariotest.Verify(t, freshTable, (*table).viaArray, "Kept", func(t *table) bool { return !t.done || t.n == 71 })
	scenariotest.Breaks(t, freshTable, (*table).viaArray, "Kept", func(t *table) bool { return !t.done || t.n == 70 })
}
