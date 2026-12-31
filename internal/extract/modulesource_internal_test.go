package extract

import (
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/tools/go/gcexportdata"
	"golang.org/x/tools/go/packages"
)

// A build with -trimpath names a file by its import path and module version.
// The reader has to find the file on disk again, or it refuses the library
// calls whose source it needs.
func TestATrimmedPositionLeadsToItsFile(t *testing.T) {
	for path, name := range map[string]string{
		"errors":                         "New",
		"golang.org/x/sync/errgroup":     "WithContext",
		"go.kenn.io/go2tla/internal/tla": "Closing",
	} {
		t.Run(path, func(t *testing.T) {
			listed, err := packages.Load(&packages.Config{
				Mode:       packages.NeedName | packages.NeedFiles | packages.NeedModule | packages.NeedExportFile,
				BuildFlags: []string{"-trimpath"},
			}, path)
			if err != nil || len(listed) != 1 {
				t.Fatalf("list %s: %v, %d packages", path, err, len(listed))
			}
			data, err := os.Open(listed[0].ExportFile)
			if err != nil {
				t.Fatal(err)
			}
			defer data.Close()
			in, err := gcexportdata.NewReader(data)
			if err != nil {
				t.Fatal(err)
			}
			pkg := Package{Fset: token.NewFileSet()}
			read, err := gcexportdata.Read(in, pkg.Fset, map[string]*types.Package{}, path)
			if err != nil {
				t.Fatal(err)
			}
			pos := read.Scope().Lookup(name).Pos()
			// Without the listing the position keeps its trimmed name.
			if at := pkg.importedPosition(pos); filepath.IsAbs(at.Filename) {
				t.Fatalf("the position is not trimmed: %s", at)
			}
			pkg = Package{Fset: pkg.Fset, Source: map[*types.Package]*packages.Package{read: listed[0]}}
			at := pkg.importedPosition(pos)
			source, err := os.ReadFile(at.Filename)
			if err != nil {
				t.Fatal(err)
			}
			if line := strings.Split(string(source), "\n")[at.Line-1]; !strings.Contains(line, "func "+name+"(") {
				t.Errorf("%s leads to %q", at, line)
			}
		})
	}
}
