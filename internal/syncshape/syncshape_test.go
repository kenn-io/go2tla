package syncshape

import (
	"go/ast"
	"go/build"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"weak"
)

func testImporter(t *testing.T) types.Importer {
	t.Helper()
	// importer.Default needs the toolchain directory even under -trimpath.
	if build.Default.GOROOT == "" {
		out, err := exec.CommandContext(t.Context(), "go", "env", "GOROOT").Output()
		if err != nil {
			t.Fatal(err)
		}
		build.Default.GOROOT = strings.TrimSpace(string(out))
	}
	return importer.Default()
}

// check type-checks a package with an optional test file.
func check(t testing.TB, imp types.Importer, source, test string) Package {
	t.Helper()
	fset := token.NewFileSet()
	var files []*ast.File
	for _, file := range []struct{ name, text string }{{"p.go", source}, {"p_test.go", test}} {
		if file.text == "" {
			continue
		}
		f, err := parser.ParseFile(fset, file.name, file.text, 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	info := &types.Info{
		Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{},
		Uses: map[*ast.Ident]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{},
	}
	pkg, err := (&types.Config{Importer: imp}).Check("p", fset, files, info)
	if err != nil {
		t.Fatal(err)
	}
	return NewPackage(fset, files, info, pkg)
}

func (p Package) callee(t testing.TB, name string) *ast.Ident {
	t.Helper()
	for node := range ast.Preorder(p.Files[0]) {
		if call, ok := node.(*ast.CallExpr); ok {
			if id, ok := call.Fun.(*ast.Ident); ok && id.Name == name {
				return id
			}
		}
	}
	t.Fatalf("missing call to %s", name)
	return nil
}

// What the rules read once for a package lives as long as the package, so
// a process that checks many packages, one load each, keeps none of them.
func TestRulesKeepNoPackageAfterItIsDone(t *testing.T) {
	const source = "package p\n\nimport \"sync\"\n\nfunc work() {}\n\nvar loadOnce = sync.OnceFunc(work)\n\nfunc global() { loadOnce() }\n"
	read := func() weak.Pointer[types.Info] {
		p := check(t, testImporter(t), source, "")
		h, why, _ := OnceHolder(p, p.callee(t, "loadOnce"), Scope{})
		if h == nil || why != "" {
			t.Fatalf("want loadOnce read as a holder, got %v, %q", h, why)
		}
		Hazards(Package{Fset: p.Fset, Files: p.Files, Info: p.Info, Types: p.Types})
		return weak.Make(p.Info)
	}
	info := read()
	for range 5 {
		runtime.GC()
	}
	if info.Value() != nil {
		t.Error("the rules still hold a package's type information after they are done with it")
	}
}
