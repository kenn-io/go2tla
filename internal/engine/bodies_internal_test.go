package engine

import (
	"context"
	"fmt"
	"go/types"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"
	"uuid"

	"golang.org/x/tools/go/packages"
)

// A package of the module is loaded once while its files stay as they
// were, and read again after one changes, comes or goes, so a method
// edited between two scenarios of one process is judged as it is now.
func TestAModuleSourceIsReadAgainWhenAFileChanges(t *testing.T) {
	root := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		WriteTestFile(t, filepath.Join(root, name), text, 0o644)
	}
	write("go.mod", "module example.com/m\n\ngo 1.24\n")
	write("lib/lib.go", "package lib\n\nfunc Reads() int { return 1 }\n")
	write("caller.go", "package caller\nimport _ \"example.com/m/lib\"\n")
	read := func() (*packages.Package, error) {
		src, err := parseIn(t.Context(), filepath.Join(root, "caller.go"))
		if err != nil {
			return nil, err
		}
		lib := src.graph[src.pkg.Imports()[0]]
		if len(lib.Errors) != 0 {
			return nil, fmt.Errorf("%v", lib.Errors)
		}
		return lib, nil
	}
	first, err := read()
	if err != nil {
		t.Fatal(err)
	}
	again, err := read()
	if err != nil || again != first {
		t.Fatalf("want the same load while the files stay, got %p and %p (%v)", first, again, err)
	}
	write("lib/lib.go", "package lib\n\nvar n int\n\nfunc Reads() int { n++; return n }\n")
	// A file system may keep times to the second: make the change show.
	later := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(filepath.Join(root, "lib/lib.go"), later, later); err != nil {
		t.Fatal(err)
	}
	edited, err := read()
	if err != nil {
		t.Fatal(err)
	}
	if edited == first || edited.Types.Scope().Lookup("n") == nil {
		t.Fatal("want the edited package read again")
	}
	// A file added to the package, even one that breaks it, is read too,
	// and so is the fix that follows.
	write("lib/more.go", "package lib\n\nfunc Broken() int { return missing }\n")
	if _, err := read(); err == nil {
		t.Fatal("want the added file that does not type-check read")
	}
	write("lib/more.go", "package lib\n\nfunc Broken() int { return 2 }\n")
	later = later.Add(2 * time.Second)
	if err := os.Chtimes(filepath.Join(root, "lib/more.go"), later, later); err != nil {
		t.Fatal(err)
	}
	fixed, err := read()
	if err != nil || fixed.Types.Scope().Lookup("Broken") == nil {
		t.Fatalf("want the fixed package read again, got %v", err)
	}
	// A file the package links to from elsewhere counts as the target.
	write("shared/linked.go.txt", "package lib\n\nfunc Linked() int { return 1 }\n")
	if err := os.Symlink(filepath.Join(root, "shared/linked.go.txt"), filepath.Join(root, "lib/linked.go")); err != nil {
		t.Fatal(err)
	}
	linked, err := read()
	if err != nil || linked.Types.Scope().Lookup("Linked") == nil {
		t.Fatalf("want the linked file read, got %v", err)
	}
	write("shared/linked.go.txt", "package lib\n\nvar m int\n\nfunc Linked() int { m++; return m }\n")
	later = later.Add(2 * time.Second)
	if err := os.Chtimes(filepath.Join(root, "shared/linked.go.txt"), later, later); err != nil {
		t.Fatal(err)
	}
	relinked, err := read()
	if err != nil || relinked == linked || relinked.Types.Scope().Lookup("m") == nil {
		t.Fatalf("want the package read again after the linked file changed, got %v", err)
	}
}

// An internal dependency and a sibling share the declaration, including
// the position of the private field. The test variant adds the second import.
func TestScenarioBuild(t *testing.T) {
	dir := t.TempDir()
	excluded := "plan9"
	if runtime.GOOS == excluded {
		excluded = "linux"
	}
	for name, text := range map[string]string{
		"go.mod":                           "module example.org/m\n\ngo 1.24\n",
		"internal/shared/shared.go":        "package shared\ntype Record struct{ hidden int }",
		"left/left.go":                     "package left\nimport \"example.org/m/internal/shared\"\nvar X shared.Record",
		"right/right.go":                   "package right\nimport \"example.org/m/internal/shared\"\nvar Y shared.Record",
		"caller.go":                        "package caller\nimport \"example.org/m/left\"\nvar X = left.X",
		"caller_test.go":                   "package caller\nimport \"example.org/m/right\"\nvar Y = right.Y",
		"sibling_test.go":                  "package caller",
		"platform_" + runtime.GOOS + ".go": "package caller\nconst Selected=true",
		"platform_" + excluded + ".go":     "package caller\nconst Selected=false",
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		WriteTestFile(t, path, text, 0644)
	}
	src := mustParseIn(t, filepath.Join(dir, "caller_test.go"))
	other := mustParseIn(t, filepath.Join(dir, "sibling_test.go"))
	if src.pkg != other.pkg || len(src.pkg.Imports()) != 2 || len(src.graph) != 4 {
		t.Fatal("expected one build for both test files and both imports")
	}
	scope := src.pkg.Scope()
	if scope.Lookup("Selected").(*types.Const).Val().String() != "true" {
		t.Fatal("wrong platform")
	}
	x, y := scope.Lookup("X").Type(), scope.Lookup("Y").Type()
	if x != y {
		t.Fatal("imported type has two identities")
	}
	field := x.Underlying().(*types.Struct).Field(0)
	for _, dep := range src.pkg.Imports() {
		p := src.graph[dep]
		shared := p.Imports["example.org/m/internal/shared"]
		if p.Fset != src.fset || shared.Fset != src.fset || shared.Types != field.Pkg() || shared.Types.Scope().Lookup("Record").Type() != x {
			t.Fatal("different graph for", dep)
		}
	}
	at := src.fset.Position(field.Pos())
	if filepath.Base(at.Filename) != "shared.go" || at.Line != 2 {
		t.Fatal(at)
	}
}

func TestScenarioBuildInputs(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "caller.go")
	WriteTestFile(t, path, "package caller", 0644)
	// The scenario directory still selects a build without a module root.
	first := mustParseIn(t, path)
	if first.pkg.Name() != "caller" {
		t.Fatal(first.pkg)
	}
	WriteTestFile(t, filepath.Join(dir, "go.mod"), "module example.org/m\n\ngo 1.24\n", 0644)
	if src := mustParseIn(t, path); src.pkg.Path() != "example.org/m" {
		t.Fatal(src.pkg)
	}
	for name, value := range map[string]string{"GODEBUG": "gctrace=0", "GOEXPERIMENT": "none", "CGO_ENABLED": "0", "GOFLAGS": "-mod=vendor"} {
		t.Run(name, func(t *testing.T) {
			before := mustParseIn(t, path)
			t.Setenv(name, value)
			if after := mustParseIn(t, path); after.pkg == before.pkg {
				t.Fatal("stale graph after changing", name)
			}
		})
	}
}

// writeModules writes a module and two others it replaces with directories.
// Neither path is within the module's, so both are libraries to a check.
func writeModules(t *testing.T, caller string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range map[string]string{
		"go.mod":     "module example.org/m\n\ngo 1.24\n\nrequire (\n\texample.org/dep v0.0.0\n\texample.org/top v0.0.0\n)\n\nreplace (\n\texample.org/dep => ./dep\n\texample.org/top => ./top\n)\n",
		"caller.go":  caller,
		"dep/go.mod": "module example.org/dep\n\ngo 1.24\n",
		"dep/dep.go": "package dep\n\nimport \"errors\"\n\ntype Thing struct{ N int }\n\nfunc (t *Thing) Add() { t.N++ }\n\nfunc New() *Thing { return &Thing{} }\n\nvar errGone = errors.New(\"gone\")\n\nvar ErrGone = errGone\n",
		"top/go.mod": "module example.org/top\n\ngo 1.24\n\nrequire example.org/dep v0.0.0\n",
		"top/top.go": "package top\n\nimport \"example.org/dep\"\n\ntype Pair struct{ A, B *dep.Thing }\n\nfunc Make() Pair { return Pair{dep.New(), dep.New()} }\n",
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		WriteTestFile(t, path, text, 0o644)
	}
	return dir
}

// oneGraph fails when anything the scenario can reach is declared by a
// package object other than the build's one for that import path.
func oneGraph(t *testing.T, src *checked) {
	t.Helper()
	paths := map[string]*types.Package{}
	for pkg := range src.graph {
		if paths[pkg.Path()] != nil {
			t.Fatalf("two packages for %s", pkg.Path())
		}
		paths[pkg.Path()] = pkg
	}
	seen := map[types.Type]bool{}
	var walk func(types.Type)
	object := func(obj types.Object) {
		if pkg := obj.Pkg(); pkg != nil && paths[pkg.Path()] != pkg {
			t.Fatalf("%v is not of the build's package %s", obj, pkg.Path())
		}
		walk(obj.Type())
	}
	walk = func(typ types.Type) {
		if typ == nil || seen[typ] {
			return
		}
		seen[typ] = true
		switch x := typ.(type) {
		case *types.Named:
			if pkg := x.Obj().Pkg(); pkg != nil && x.Obj().Parent() == pkg.Scope() && pkg.Scope().Lookup(x.Obj().Name()) != x.Obj() {
				t.Fatalf("%v has two declarations", x)
			}
			object(x.Obj())
			walk(x.Underlying())
			for m := range x.Methods() {
				object(m)
			}
			for arg := range x.TypeArgs().Types() {
				walk(arg)
			}
		case *types.Alias:
			object(x.Obj())
			walk(types.Unalias(x))
		case *types.Struct:
			for f := range x.Fields() {
				object(f)
			}
		case *types.Interface:
			for m := range x.Methods() {
				object(m)
			}
		case *types.Signature:
			for v := range x.Params().Variables() {
				object(v)
			}
			for v := range x.Results().Variables() {
				object(v)
			}
		case *types.Map:
			walk(x.Key())
			walk(x.Elem())
		case interface{ Elem() types.Type }:
			walk(x.Elem())
		}
	}
	for pkg, p := range src.graph {
		// A name lookup walks the imports, so none may be left out.
		for path, dep := range p.Imports {
			if path != "unsafe" && !slices.Contains(pkg.Imports(), dep.Types) {
				t.Fatalf("%s lost its import of %s", pkg.Path(), path)
			}
		}
		for _, dep := range pkg.Imports() {
			if src.graph[dep] == nil {
				t.Fatalf("%s imports a %s outside the build", pkg.Path(), dep.Path())
			}
		}
		for _, name := range pkg.Scope().Names() {
			object(pkg.Scope().Lookup(name))
		}
	}
	for _, p := range src.graph {
		if p.TypesInfo == nil {
			continue
		}
		for _, tv := range p.TypesInfo.Types {
			walk(tv.Type)
		}
		for _, obj := range p.TypesInfo.Uses {
			object(obj)
		}
	}
}

// Libraries come from export data until a check reads a body. Then that
// library and what imports it come from source, still as one graph, and
// the functions found in the scenario's syntax stay valid.
func TestScenarioLibraryBodies(t *testing.T) {
	dir := writeModules(t, "package caller\n\nimport (\n\t\"fmt\"\n\n\t\"example.org/dep\"\n\t\"example.org/top\"\n)\n\nvar Direct = dep.New()\nvar Through = top.Make().A\nvar _ = fmt.Sprint\n")
	path := filepath.Join(dir, "caller.go")
	src := mustParseIn(t, path)
	sources := func(src *checked) (names []string) {
		for pkg, p := range src.graph {
			if p.TypesInfo != nil {
				names = append(names, pkg.Path())
			}
			if len(p.Errors) != 0 {
				t.Errorf("%s: %v", pkg.Path(), p.Errors)
			}
		}
		slices.Sort(names)
		return names
	}
	same := func(src *checked) {
		t.Helper()
		oneGraph(t, src)
		scope := src.pkg.Scope()
		if !types.Identical(scope.Lookup("Direct").Type(), scope.Lookup("Through").Type()) {
			t.Error("dep.Thing has two identities")
		}
	}
	if got := sources(src); !slices.Equal(got, []string{"example.org/m"}) {
		t.Errorf("read the bodies of %v", got)
	}
	same(src)
	followed := src.withBodies(t.Context(), "example.org/dep")
	if got := sources(followed); !slices.Equal(got, []string{"example.org/dep", "example.org/m"}) {
		t.Errorf("read the bodies of %v", got)
	}
	same(followed)
	if followed.file != src.file || followed.pkg == src.pkg {
		t.Error("want the same syntax with new types")
	}
	if again := mustParseIn(t, path); again != followed {
		t.Error("the next scenario did not find the bodies already read")
	}
}

// Callers of one cache load two directories at once, and ask for bodies.
// TestGo2tlaBuildCache tries the orders of the locks. This runs the go
// command and the type check, and is there for the race detector.
func TestBuildCacheAtTheSameTime(t *testing.T) {
	caller := "package caller\n\nimport (\n\t\"example.org/dep\"\n\t\"example.org/top\"\n)\n\nvar Direct = dep.New()\nvar Through = top.Make().A\n"
	dirs := []string{writeModules(t, caller), writeModules(t, caller)}
	var cache buildCache
	var group sync.WaitGroup
	for i := range 6 {
		path := filepath.Join(dirs[i%2], "caller.go")
		library := "example.org/" + []string{"dep", "top", "top"}[i%3]
		group.Go(func() {
			src, err := cache.parseIn(t.Context(), path)
			if err != nil {
				t.Error(err)
				return
			}
			full := src.withBodies(t.Context(), library)
			if name := full.fset.Position(full.file.Pos()).Filename; name != path || full.file != src.file {
				t.Errorf("asked for %s and got %s", path, name)
			}
			for pkg, p := range full.graph {
				if pkg.Path() == library && p.TypesInfo == nil {
					t.Errorf("the view of %s lacks the bodies of %s", path, library)
				}
			}
		})
	}
	group.Wait()
}

// Packages that import one library share its types. go/types completes some of
// them when a check first asks, and reads them elsewhere without a lock
// (go.dev/issue/81122), so two checks at once are a data race. A user sees it
// as one of their own under go test -race.
//
// Each package here ranges over a strings.SplitSeq, whose iter.Seq[string]
// comes incomplete. A race needs types nothing has used yet, so each round
// loads new directories. CI runs this with -race, without which it only tests
// that the packages load.
func TestPackagesThatShareTypesLoadWithoutARace(t *testing.T) {
	const count = 8
	for range 3 {
		files := map[string]string{"go.mod": "module example.org/m\n\ngo 1.24\n"}
		caller := "package caller\n\n"
		for i := range count {
			name := fmt.Sprintf("p%d", i)
			caller += fmt.Sprintf("import _ \"example.org/m/%s\"\n", name)
			files[name+"/p.go"] = "package " + name + "\n\nimport \"strings\"\n\nfunc Count(s string) (n int) {\n\tfor range strings.SplitSeq(s, \",\") {\n\t\tn++\n\t}\n\treturn n\n}\n"
		}
		files["caller.go"] = caller
		dir := t.TempDir()
		for name, text := range files {
			path := filepath.Join(dir, name)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			WriteTestFile(t, path, text, 0o644)
		}
		read := 0
		for pkg, p := range mustParseIn(t, filepath.Join(dir, "caller.go")).graph {
			if len(p.Errors) != 0 {
				t.Errorf("%s: %v", pkg.Path(), p.Errors)
			}
			if p.TypesInfo != nil {
				read++
			}
		}
		if read != count+1 {
			t.Errorf("read the bodies of %d packages, want %d", read, count+1)
		}
	}
}

type stamped struct {
	at time.Time
	id uuid.UUID
}

func stamp(s *stamped) {
	if context.Background().Err() == nil {
		s.at, s.id = time.Now(), uuid.Nil()
	}
}
func unstamped(s *stamped) bool { return s.id == uuid.UUID{} }

// Nearly every package imports time and context, so reading their bodies
// costs almost a whole build from source. The syntax of time.Now and the
// result of context.Background show that neither is a leaf.
func TestScenarioFollowsOnlyLeaves(t *testing.T) {
	s, err := Scenario[*stamped]{
		Setup:               func() *stamped { return &stamped{} },
		Actors:              map[string]func(*stamped){"a": stamp},
		Rules:               map[string]func(*stamped) bool{"Zero": unstamped},
		FollowLibrarySource: true,
	}.read(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	// The followed value beside the sampled time refuses the scenario.
	if _, err := s.compile(t.Context(), true); err == nil {
		t.Error("want the sampled time refused")
	}
	for pkg, p := range s.src.graph {
		switch pkg.Path() {
		case "uuid":
			if p.TypesInfo == nil {
				t.Error("uuid.Nil was not read")
			}
		case "time", "context":
			if p.TypesInfo != nil {
				t.Errorf("read the bodies of %s", pkg.Path())
			}
		}
	}
}

// Export data has no errGone, which dep declares ErrGone as. The model
// still knows its text.
func TestScenarioReadsAnUnexportedSentinel(t *testing.T) {
	dir := writeModules(t, "package caller\n\nimport \"example.org/dep\"\n\ntype box struct{ ok bool }\n\nfunc fresh() *box { return &box{} }\n\nfunc read(b *box) { b.ok = dep.ErrGone.Error() == \"gone\" }\n")
	s := SourceScenario{File: filepath.Join(dir, "caller.go"), Setup: "fresh", Actors: map[string]string{"a": "read"}}
	for name, want := range map[string]string{"Text": "TRUE", "Control": "FALSE"} {
		s.Contract = filepath.Join(dir, name+".tla")
		WriteTestFile(t, s.Contract, "---- MODULE "+name+" ----\nEXTENDS GoData\nSeen == GoDone(\"a\") => goHeap[goRoot][\"ok\"] = "+want+"\n====\n", 0o644)
		WriteTestFile(t, filepath.Join(dir, name+".cfg"), "INIT GoInit\nNEXT GoNext\nINVARIANT Seen\n", 0o644)
		if name == "Text" {
			s.Verify(t)
		} else {
			s.ExpectViolation(t, "Seen")
		}
	}
}

// A missing package leaves no file whose change would show, so a build
// that lacks one is listed again.
func TestScenarioFindsAPackageAddedLater(t *testing.T) {
	dir := writeModules(t, "package caller\n\nimport \"example.org/m/late\"\n\nvar V = late.V\n")
	path := filepath.Join(dir, "caller.go")
	valid := func() bool { return mustParseIn(t, path).pkg.Scope().Lookup("V").Type() == types.Typ[types.Int] }
	if valid() {
		t.Fatal("found a package that is not there")
	}
	if err := os.Mkdir(filepath.Join(dir, "late"), 0o755); err != nil {
		t.Fatal(err)
	}
	WriteTestFile(t, filepath.Join(dir, "late/late.go"), "package late\n\nvar V int\n", 0o644)
	if !valid() {
		t.Fatal("kept the build from before the package was there")
	}
}

func TestScenarioReplacementAndWorkspace(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		WriteTestFile(t, path, text, 0644)
	}
	for _, version := range []string{"one", "second", "third"} {
		write(version+"/go.mod", "module example.org/dep\n\ngo 1.24\n")
		write(version+"/dep.go", "package dep\nconst Version = \""+version+"\"")
	}
	write("caller.go", "package caller\nimport \"example.org/dep\"\nconst V=dep.Version")
	const mod = "module example.org/m\n\ngo 1.24\nrequire example.org/dep v0.0.0\nreplace example.org/dep => ./"
	check := func(version string) {
		t.Helper()
		src := mustParseIn(t, filepath.Join(dir, "caller.go"))
		if got := src.pkg.Scope().Lookup("V").(*types.Const).Val().ExactString(); got != strconv.Quote(version) {
			t.Fatalf("got %s, want %s", got, version)
		}
	}
	t.Setenv("GOWORK", "auto")
	write("go.mod", mod+"one\n")
	check("one")
	write("go.mod", mod+"second\n")
	check("second")
	const work = "go 1.24\nuse .\nreplace example.org/dep => ./"
	write("go.work", work+"third\n")
	check("third")
	write("go.work", work+"one\n")
	check("one")
}

// Callback candidates are numbered in file order. Keep the entry point
// first, then its siblings in filename order, even on a cache hit.
func TestScenarioFileOrder(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a_test.go", "b.go", "c_test.go"} {
		WriteTestFile(t, filepath.Join(dir, name), "package caller\n", 0644)
	}
	for _, want := range [][]string{{"c_test.go", "a_test.go", "b.go"}, {"a_test.go", "b.go", "c_test.go"}} {
		src := mustParseIn(t, filepath.Join(dir, want[0]))
		for i, f := range src.files {
			if got := filepath.Base(src.fset.Position(f.Pos()).Filename); got != want[i] {
				t.Errorf("%s file %d = %s, want %s", want[0], i, got, want[i])
			}
		}
	}
}
