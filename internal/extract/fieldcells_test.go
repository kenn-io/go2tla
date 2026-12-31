package extract_test

import (
	"errors"
	"fmt"
	"go/types"
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/extract"
	"go.kenn.io/go2tla/internal/scenarios/fieldcells"
	"go.kenn.io/go2tla/internal/scenariotest"
)

// forced makes Box.N, Inner.B, Box.Org and Org.ID live in cells of their
// own, as code that keeps their addresses will.
func forced(t *testing.T) {
	extract.ForceFieldCells(t, func(f *types.Var) bool {
		if f.Pkg() == nil || !strings.HasSuffix(f.Pkg().Path(), "/scenarios/fieldcells") {
			return false
		}
		switch f.Name() {
		case "N", "B", "Org", "ID":
			return true
		}
		return false
	})
}

// cells reads each field where it lives: N, A.B and Org.ID in cells named
// after their objects, Org in a cell that holds its record.
func cells(b *fieldcells.Box) string {
	return fmt.Sprintf(`GoField(goRoot, "N") = %d /\ GoField(goRoot, "A.B") = %d /\ goHeap[GoCell(goRoot, "Org")]["Done"] = %s /\ GoField(GoCell(goRoot, "Org"), "ID") = %d /\ Box["A"]["C"] = %q /\ Box["Others"] = %d /\ Box["OK"] = %s`,
		b.N, b.A.B, scenariotest.Bool(b.Org.Done), b.Org.ID, b.A.C, b.Others, scenariotest.Bool(b.OK))
}

// Fields that live in cells read and write as Go's do: where they are,
// read whole and stored whole through a pointer, in a struct held by value
// ("/A.B"), in a struct field that is a cell of its own ("/Org/ID"), in
// new objects, a local that moves to an object, a value receiver's copy
// and a package variable.
func TestFieldsInCellsAgreeWithGo(t *testing.T) {
	forced(t)
	scenariotest.AsGo(t, fieldcells.NewBox, map[string]func(*fieldcells.Box){
		"written and read where they are":    (*fieldcells.Box).Fields,
		"read whole and stored whole":        (*fieldcells.Box).Whole,
		"in new objects, copied":             (*fieldcells.Box).Made,
		"in a local that moves to an object": (*fieldcells.Box).Local,
		"in a package variable":              (*fieldcells.Box).Shared,
		"in a variable of a for loop":        (*fieldcells.Box).Loop,
		"beside a field named _":             (*fieldcells.Box).Blank,
	}, cells)
}

// The record of the object leaves out a field that lives in a cell, so a
// contract that reads it there fails in the checker; without the cell it
// reads the field.
func TestAFieldInACellIsNotInItsRecord(t *testing.T) {
	stale := func(t *testing.T) string {
		return scenariotest.Contract(t, "Stale", "EXTENDS GoData, Integers\nStale == GoDone(\"A\") => goHeap[goRoot][\"N\"] = 3\n", "INVARIANT Stale")
	}
	check := scenariotest.Actor(fieldcells.NewBox, (*fieldcells.Box).Fields)
	t.Run("in a cell", func(t *testing.T) {
		forced(t)
		contract := stale(t)
		err := scenariotest.WithContract(check, contract).Check(t.Context())
		if errors.Is(err, go2tla.ErrNoChecker) {
			scenariotest.WithContract(check, contract).Verify(t)
		}
		if want := `to argument "N", which is not in the domain of the function`; err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got: %v", want, err)
		}
	})
	t.Run("in its record", func(t *testing.T) {
		scenariotest.WithContract(check, stale(t)).Verify(t)
	})
}

// A rule reads a field that lives in a cell from its cell.
func TestARuleReadsAFieldInACell(t *testing.T) {
	forced(t)
	check := scenariotest.Actor(fieldcells.NewBox, (*fieldcells.Box).Fields)
	check.Rules = map[string]func(*fieldcells.Box) bool{"Read": fieldcells.Read}
	check.Verify(t)
	check.Rules = map[string]func(*fieldcells.Box) bool{"Unread": fieldcells.Unread}
	check.ExpectViolation(t, "Unread")
}

// A rule that copies a struct out of an object takes its fields that live
// in cells from their cells.
func TestARuleCopiesAStructWithAFieldInACell(t *testing.T) {
	forced(t)
	check := scenariotest.Actor(fieldcells.NewBox, (*fieldcells.Box).Fields)
	check.Rules = map[string]func(*fieldcells.Box) bool{"Copied": fieldcells.Copied}
	check.Verify(t)
	check.Rules = map[string]func(*fieldcells.Box) bool{"CopiedStale": fieldcells.CopiedStale}
	check.ExpectViolation(t, "CopiedStale")
}

// A store through a nil pointer to a field in a cell stops the program, in
// an assignment of two too.
func TestAStoreThroughNilToAFieldInACellStops(t *testing.T) {
	forced(t)
	check := scenariotest.Actor(fieldcells.NewBox, (*fieldcells.Box).NilPair)
	scenariotest.Panic(t, scenariotest.WithContract(check, scenariotest.Contract(t, "Holds", "EXTENDS GoData\nHolds == TRUE\n", "INVARIANT Holds")),
		"invalid memory address or nil pointer dereference")
}

// &b.N in parentheses, taken as another name for N, leaves N in its
// record, as it does without them.
func TestAnAddressInParenthesesKeepsItsField(t *testing.T) {
	contract := scenariotest.Contract(t, "Kept", "EXTENDS GoData, Integers\nKept == GoDone(\"A\") => goHeap[goRoot][\"N\"] = 3\n", "INVARIANT Kept")
	check := scenariotest.Actor(fieldcells.NewBox, (*fieldcells.Box).Paren)
	scenariotest.WithContract(check, contract).Verify(t)
}

// A function of another package of the module that writes a field that
// lives in a cell writes its cell: the policy's values reach a read of it.
func TestAFillWritesAFieldInACell(t *testing.T) {
	forced(t)
	contract := scenariotest.Contract(t, "Unfilled", "EXTENDS GoData, Integers\nUnfilled == GoDone(\"A\") => goHeap[goRoot][\"Others\"] = 0\n", "INVARIANT Unfilled")
	check := scenariotest.Actor(fieldcells.NewBox, (*fieldcells.Box).Filled)
	scenariotest.WithContract(check, contract).ExpectViolation(t, "Unfilled")
}
