package fieldcells

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

// The address of a field, kept in a field, a literal, a result or a
// slice, is the field's cell: a write through it reaches the field, two
// of one field are equal, and a copy of the struct has its own field.
func TestAKeptFieldAddressAgreesWithGo(t *testing.T) {
	scenariotest.AsGo(t, NewKeeper, map[string]func(*Keeper){
		"kept in a field":               (*Keeper).Field,
		"in a table of pointers":        (*Keeper).Table,
		"of a struct field":             (*Keeper).Struct,
		"returned":                      (*Keeper).Returned,
		"of another object":             (*Keeper).Two,
		"of a local":                    (*Keeper).Local,
		"of each turn's range variable": (*Keeper).Ranged,
		"before a copy of the struct":   (*Keeper).Copied,
		"in a typed atomic pointer":     (*Keeper).Atomic,
		"of a typed atomic":             (*Keeper).Flagged,
		"promoted through a pointer":    (*Keeper).Embedded,
	}, func(k *Keeper) string {
		return fmt.Sprintf(`Box["Others"] = %d /\ Box["OK"] = %s`, k.Others, scenariotest.Bool(k.OK))
	})
}

// The address of a field of an element of a slice is refused: an element
// has no object to name a cell after.
func TestAKeptElementFieldAddressIsRefused(t *testing.T) {
	check := scenariotest.One(NewKeeper, (*Keeper).Element, "Any", func(k *Keeper) bool { return true })
	scenariotest.Refused(t, check,
		"&boxes[0].N takes the address of a field of an element of a slice")
}

// A decoder that fills a field whose address is kept writes the field's
// cell, which the pointer reads.
func TestADecoderFillsAFieldWhoseAddressIsKept(t *testing.T) {
	scenariotest.Verify(t, NewKeeper, (*Keeper).Decoded, "Filled", Filled)
	scenariotest.Breaks(t, NewKeeper, (*Keeper).Decoded, "Unfilled", Unfilled)
}

// A struct field's cell is an object of its type: a rule over every Org
// finds the one Struct keeps the address of.
func TestAStructFieldsCellIsAnObjectOfItsType(t *testing.T) {
	scenariotest.Verify(t, NewKeeper, (*Keeper).Struct, "SmallIDs", SmallIDs)
	scenariotest.Breaks(t, NewKeeper, (*Keeper).Struct, "NoneDone", NoneDone)
}

// The address of a field of a row of an array field, whose own cell holds
// the array, is refused: it is no field's own cell.
func TestAKeptFieldOfAnArrayRowIsRefused(t *testing.T) {
	check := scenariotest.One(NewKeeper, (*Keeper).Rowed, "Any", func(k *Keeper) bool { return true })
	scenariotest.Refused(t, check,
		"&k.Rows[0].N takes the address of a field of an element of a slice or an array")
}

// The cells of same-named fields of two structs with no name are objects
// of their own types only; a field cell of a generic instance's type is
// an object of that instance.
func TestFieldCellsAreObjectsOfTheirOwnTypes(t *testing.T) {
	scenariotest.Verify(t, NewKeeper, (*Keeper).Anonymous, "SmallIDs", SmallIDs)
	scenariotest.Breaks(t, NewKeeper, (*Keeper).Anonymous, "NoTwo", NoTwo)
	// Two declared by one statement too: the Other with ID 7 is no Org.
	scenariotest.Verify(t, NewKeeper, (*Keeper).Paired, "NoSeven", NoSeven)
	scenariotest.Breaks(t, NewKeeper, (*Keeper).Paired, "NoOne", NoOne)
	// A local type named as one of the package is not that type.
	scenariotest.Verify(t, NewKeeper, (*Keeper).Shadowed, "NoOtherSeven", NoOtherSeven)
	scenariotest.Breaks(t, NewKeeper, (*Keeper).Shadowed, "NoOne", NoOne)
	scenariotest.Verify(t, NewKeeper, (*Keeper).Generic, "AllFour", AllFour)
	scenariotest.Breaks(t, NewKeeper, (*Keeper).Generic, "NoneFour", NoneFour)
}

// A field whose address is kept is not in its object's record: a contract
// that reads it there fails in the checker, in any spelling. One that reads
// its cell finds what Go wrote, also with .v or through the kept pointer.
// A whole struct that holds such a field is not equal to a record that
// has it.
func TestAContractReadsAKeptFieldFromItsCell(t *testing.T) {
	field := go2tla.Scenario[*Keeper]{Setup: NewKeeper, Actors: map[string]func(*Keeper){"a": (*Keeper).Field}}
	for _, read := range []string{`goHeap[goRoot]["Box"]["N"]`, `goHeap[goRoot].Box.N`, "goHeap[goRoot][ \"Box\" ]\n  [\"N\"]"} {
		stale := scenariotest.Contract(t, "Stale", "EXTENDS GoData, Integers\nStale == GoDone(\"a\") => "+read+" = 0\n", "INVARIANT Stale")
		err := scenariotest.WithContract(field, stale).Check(t.Context())
		if errors.Is(err, go2tla.ErrNoChecker) {
			scenariotest.WithContract(field, stale).Verify(t)
		}
		// The checker says so in its words for a function, or a record.
		if err == nil || !strings.Contains(err.Error(), `to argument "N", which is not in the domain of the function`) && !strings.Contains(err.Error(), "nonexistent field 'N'") {
			t.Errorf("%s: want the checker to find no N, got: %v", read, err)
		}
	}
	for name, read := range map[string]string{
		"Brackets": `goHeap[goRoot \o "/Box.N"]["var"]`,
		"Dot":      `goHeap[goRoot \o "/Box.N"].var`,
		"Pointer":  `goHeap[goHeap[goRoot]["P"]]["var"]`,
	} {
		scenariotest.WithContract(field, scenariotest.Contract(t, name, "EXTENDS GoData, Integers, Sequences\n"+name+" == GoDone(\"a\") => "+read+" = 5\n", "INVARIANT "+name)).Verify(t)
		scenariotest.WithContract(field, scenariotest.Contract(t, name+"Zero", "EXTENDS GoData, Integers, Sequences\n"+name+"Zero == GoDone(\"a\") => "+read+" = 0\n", "INVARIANT "+name+"Zero")).ExpectViolation(t, name+"Zero")
	}
	// Go's A is {B: 22, C: ""}, but its record leaves B out.
	table := go2tla.Scenario[*Keeper]{Setup: NewKeeper, Actors: map[string]func(*Keeper){"a": (*Keeper).Table}}
	scenariotest.WithContract(table, scenariotest.Contract(t, "Whole", "EXTENDS GoData, Integers\nWhole == GoDone(\"a\") => goHeap[goRoot][\"Box\"][\"A\"] = [B |-> 22, C |-> \"\"]\n", "INVARIANT Whole")).ExpectViolation(t, "Whole")
}
