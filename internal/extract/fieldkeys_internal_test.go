package extract

import (
	"go/token"
	"go/types"
	"testing"
)

// The importer numbers its files separately. Both positions here are
// outside the scenario's file set, where they would print as "-".
func TestImportedFieldCellsKeepTheirDeclaration(t *testing.T) {
	CheckImportedFields(t, 10, 60)
}

func CheckImportedFields(t testing.TB, a, b int) {
	t.Helper()
	imported := token.NewFileSet()
	file := imported.AddFile("sql.go", -1, 100)
	file.AddLine(50)
	sql := types.NewPackage("database/sql", "sql")
	record := func(offset int) *types.Struct {
		valid := types.NewField(file.Pos(offset), sql, "Valid", types.Typ[types.Bool], false)
		return types.NewStruct([]*types.Var{valid}, nil)
	}
	first, second := record(a), record(b)
	local := types.NewPackage("example.org/p", "p")
	local.Scope().Insert(types.NewTypeName(token.NoPos, local, "Row", first))
	l := newLowerer(Package{Pkg: local, Fset: token.NewFileSet(), Imported: imported}, &Program{})
	ForceFieldCells(t, func(f *types.Var) bool { return f == first.Field(0) })
	l.findFieldCells(nil)
	want := 0
	if a == b {
		want = 1
	}
	if len(l.cellsOf(first)) != 1 || len(l.cellsOf(second)) != want {
		t.Fatalf("cell identity disagrees with imported declaration offsets %d and %d", a, b)
	}
}
