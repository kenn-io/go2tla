package engine

import (
	"cmp"
	"context"
	"fmt"
	"go/ast"
	"go/build"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"

	"go.opentelemetry.io/otel/attribute"
	"golang.org/x/tools/go/packages"

	"go.kenn.io/go2tla/internal/extract"
	"go.kenn.io/go2tla/internal/process"
	"go.kenn.io/go2tla/internal/telemetry"
)

// checked is one parse of a Go file, type-checked with the other files of its
// package. info answers what each name of that parse refers to, which the
// syntax alone cannot: a name declared in another file, the method a selector
// selects, a promoted method's embedded field, a parameter's type. The walk
// renames identifiers of its parse, which keeps each one's pointer, so info
// still answers for them.
type checked struct {
	fset *token.FileSet
	file *ast.File
	info *types.Info
	pkg  *types.Package
	// peers is the search path for bare Follow selectors.
	peers map[string]*ast.File
	// files are the package's files the check read, file among them: those
	// the build includes. For an external test package, beside are the
	// files of the package under test.
	files, beside []*ast.File
	// packages counts the packages whose export data the check could read
	// the imports from.
	packages int
	// facts holds what lowering finds by walking the package, which the
	// scenarios that read this check share.
	facts *extract.Facts
	// graph holds the packages of a Scenario's build by their types, and
	// build what the types came from.
	graph map[*types.Package]*packages.Package
	build *scenarioBuild
}

// A directory and build select the export data and the package it is for.
type directoryImports struct {
	files map[string]string
	path  string
}

// importing remembers where the compiler's export data is for the packages a
// checked package imports. go list -export finds it or builds it in the build
// cache. It runs once per process for each directory, in that directory, so
// an import path means what that directory's go.mod says.
//
// Each check reads the export data into types of its own. Shared types would
// be a data race: a check reads some without a lock while the user of an
// earlier check completes them (go.dev/issue/81122).
var importing struct {
	sync.Mutex
	dirs map[string]directoryImports
	// fset holds the positions of what the importers read.
	fset *token.FileSet
}

// testTags, when set, stands for the build tags of the running binary.
var testTags *string

// Keep only the executable settings used below. GOFLAGS and the build
// context can change, so building reads them afresh.
var buildSettings = sync.OnceValues(func() (map[string]string, bool) {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return nil, false
	}
	settings := make(map[string]string)
	for _, s := range info.Settings {
		switch s.Key {
		case "-tags", "GOOS", "GOARCH", "CGO_ENABLED", "-race", "-msan", "-asan":
			settings[s.Key] = s.Value
		}
	}
	return settings, strings.HasSuffix(info.Path, ".test")
})

// built is the build the code under check runs in. ctx selects its files,
// and list holds the flags and environment that make go list -export see
// the same build. key tells two builds apart.
type built struct {
	ctx        build.Context
	flags, env []string
	key        string
}

// building is the build of the running binary, as Go records it: its build
// tags, the tags -race, -msan or -asan add, its target and its cgo setting.
// A test binary records the build it runs in, GOFLAGS at build time
// included, so go test -tags=feature reads the files that build includes and
// no others. The go2tla command, built for itself, takes -tags from
// GOFLAGS instead.
func building() built {
	b := built{ctx: build.Default}
	settings, test := buildSettings()
	tags := settings["-tags"]
	if !test {
		for _, flag := range strings.Fields(os.Getenv("GOFLAGS")) {
			if v, ok := strings.CutPrefix(flag, "-tags="); ok {
				tags = v
			}
		}
	}
	if testTags != nil {
		tags = *testTags
	}
	b.flags = []string{"-tags=" + tags}
	b.ctx.BuildTags = slices.Clip(b.ctx.BuildTags)
	// A test binary's record says which instrumentation it has and which it
	// has not, so a GOFLAGS that go list would inherit cannot add one.
	for _, flag := range []string{"-race", "-msan", "-asan"} {
		on := settings[flag] == "true"
		if on {
			b.ctx.BuildTags = append(b.ctx.BuildTags, flag[1:])
		}
		if test || on {
			b.flags = append(b.flags, flag+"="+strconv.FormatBool(on))
		}
	}
	if tags != "" {
		b.ctx.BuildTags = append(b.ctx.BuildTags, strings.Split(tags, ",")...)
	}
	// A coverage build compiles a rewritten copy of each file, so go list
	// names files of the build cache and an overlay does not reach the
	// build. Nothing here reads code for its coverage, so no list and no
	// recording run is built for it, whatever GOFLAGS says. go test -cover
	// still covers the test's own run.
	b.flags = append(b.flags, "-cover=false")
	if test {
		b.ctx.GOOS = cmp.Or(settings["GOOS"], b.ctx.GOOS)
		b.ctx.GOARCH = cmp.Or(settings["GOARCH"], b.ctx.GOARCH)
		b.env = []string{"GOOS=" + b.ctx.GOOS, "GOARCH=" + b.ctx.GOARCH}
		if cgo := settings["CGO_ENABLED"]; cgo != "" {
			b.ctx.CgoEnabled = cgo == "1"
			b.env = append(b.env, "CGO_ENABLED="+cgo)
		}
	}
	b.key = strings.Join(append(b.flags, b.env...), " ")
	for _, name := range []string{"GOOS", "GOARCH", "GOFLAGS", "GOEXPERIMENT", "CGO_ENABLED", "GODEBUG", "GOWORK", "GOTOOLCHAIN", "GOROOT", "GO111MODULE", "GOENV", "GOPATH", "GOMODCACHE"} {
		b.key += "\x00" + name + "=" + os.Getenv(name)
	}
	return b
}

// includes reports whether the build includes the file name of dir.
func (b *built) includes(dir, name string) bool {
	ok, err := b.ctx.MatchFile(dir, name)
	return err == nil && ok
}

// exports returns the import path of the package in dir and export
// data files for it and its tests' dependencies, by import path.
// Imports of packages that cannot be listed or built fail, which the
// check tolerates.
// A module whose go.mod or go.sum is out of date lists nothing, and every
// type would be unresolved, so that is an error that says what to do.
func (b *built) exports(dir string) (map[string]string, string, error) {
	// list runs go list and gives the export data files it found, and what
	// go said about the packages it could not list. A package go cannot
	// list says why in its Error, on a line of its own after a mark no
	// import path has.
	list := func(env ...string) (map[string]string, string, string) {
		// The reader follows positions in export data back to source, even
		// when GOFLAGS trims paths in the test binary.
		args := append([]string{"list", "-e", "-export", "-deps", "-test", "-trimpath=false"}, b.flags...)
		// Only the package matching "." outside its test variant names
		// the package being checked. Mark it with a NUL, which cannot
		// occur in a path.
		const format = `{{if and .Match (not .ForTest)}}{{printf "\x00\t%s\n" .ImportPath}}{{end}}` +
			"{{if .Export}}{{.ImportPath}}\t{{.Export}}{{end}}{{with .Error}}\n!\t{{.Err}}{{end}}"
		cmd := exec.Command("go", append(args, "-f", format, ".")...)
		cmd.Dir, cmd.Env = dir, append(append(os.Environ(), b.env...), env...)
		var stderr strings.Builder
		cmd.Stderr = &stderr
		out, _ := cmd.Output()
		said := stderr.String()
		var root string
		found := map[string]string{}
		for line := range strings.Lines(string(out)) {
			path, file, ok := strings.Cut(strings.TrimSpace(line), "\t")
			if !ok {
				continue
			}
			switch path {
			case "\x00":
				root = file
				continue
			case "!":
				said += file + "\n"
				continue
			}
			// A package recompiled for a test, "p [p.test]", stands for p:
			// it is what the test imports, with what the package's own
			// test files add, such as an export_test.go.
			plain, variant := strings.CutSuffix(path, "]")
			if variant {
				plain, _, _ = strings.Cut(plain, " [")
			}
			if _, listed := found[plain]; !listed || variant {
				found[plain] = file
			}
		}
		return found, root, said
	}
	// A package that reads also lists the standard library it imports, so
	// go asking for go mod tidy is the error whatever else it listed.
	found, root, said := list()
	if untidy(said) {
		return nil, "", fmt.Errorf("go2tla: go list in %s says its module's go.mod or go.sum is out of date, so the check cannot read the package's types: run go mod tidy in that module, then run the test again (go said: %s)", dir, strings.TrimSpace(said))
	}
	// Outside any module, go list in module mode lists nothing. GOPATH mode
	// still reads the directory as a package and finds the standard library.
	if len(found) == 0 {
		found, _, _ = list("GO111MODULE=off")
	}
	// An incomplete listing may still have a package name without
	// building any of its dependencies.
	if root == "" {
		root = b.importPath(dir)
	}
	return found, root, nil
}

// untidy reports what go says when a module's go.mod or go.sum lacks what
// a build needs, which go mod tidy adds.
func untidy(said string) bool {
	return strings.Contains(said, "missing go.sum entry") || strings.Contains(said, "updates to go.mod needed")
}

// importPath gives the import path of the package in dir, or "" when the
// go command does not say.
func (b *built) importPath(dir string) string {
	cmd := exec.Command("go", append(append([]string{"list", "-e"}, b.flags...), "-f", "{{.ImportPath}}", ".")...)
	cmd.Dir, cmd.Env = dir, append(os.Environ(), b.env...)
	out, _ := cmd.Output()
	return strings.TrimSpace(string(out))
}

// parse parses path afresh and type-checks it with the other files of its
// package: the files of its directory that the build would include and that
// declare the same package, and for a test file the test files of that
// package too. The check is lenient. A package that does not type-check, such
// as one whose imports cannot be found, still answers for every name it can
// resolve; a name it cannot resolve has no object, and the generator treats it
// as unknown.
//
// The contract generator renames and replaces nodes of the syntax it reads,
// so each projection uses private parses, separate from parseIn.
func parse(path string) (*checked, error) {
	return parseFresh(context.Background(), path, &sources{})
}

// parseFresh checks a private copy of path with the files in its build.
// A nil project is a Scenario, which needs all bodies and generic instances.
func parseFresh(ctx context.Context, path string, project *sources) (*checked, error) {
	_, load := telemetry.StartChild(ctx, "go2tla.load", attribute.String("go2tla.file", path))
	defer load.End()
	fset := token.NewFileSet()
	// The parser also resolves local names, which the linter and the
	// supported-construct check read.
	file, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	files, beside := []*ast.File{file}, []*ast.File(nil)
	dir, test := filepath.Dir(path), strings.HasSuffix(path, "_test.go")
	b := building()
	// A bare Follow selector searches this file and the non-test files of
	// the build. Only a normal source file can share its type check with a
	// sibling. An excluded file or a test changes which declarations exist.
	search := project != nil && (project.mode == forInspection || project.follow)
	var peers map[string]*ast.File
	share := false
	if search {
		peers = map[string]*ast.File{filepath.Clean(path): file}
		share = project.follow && !test && path == filepath.Clean(path) && b.includes(dir, filepath.Base(path))
	}
	type omitted struct {
		fn   *ast.FuncDecl
		body *ast.BlockStmt
	}
	var skipped []omitted
	var shared []*ast.File
	entries, dirErr := os.ReadDir(dir)
	if search && dirErr != nil {
		return nil, dirErr
	}
	for _, entry := range entries {
		name := entry.Name()
		other := filepath.Join(dir, name)
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || other == filepath.Clean(path) {
			continue
		}
		isTest := strings.HasSuffix(name, "_test.go")
		if isTest && !test {
			continue
		}
		if !b.includes(dir, name) {
			continue
		}
		mode := parser.SkipObjectResolution | parser.ParseComments
		if search && !isTest {
			mode = parser.ParseComments
		}
		parsed, err := parser.ParseFile(fset, other, nil, mode)
		if err != nil {
			continue
		}
		if search && !isTest {
			peers[other] = parsed
		}
		if parsed.Name.Name != file.Name.Name {
			if parsed.Name.Name+"_test" == file.Name.Name {
				beside = append(beside, parsed)
			}
			continue
		}
		files = append(files, parsed)
	}
	// Every declaration contributes to the package. Only bodies that can
	// run as an actor or a followed call need types. Keep the syntax for
	// inspection and for resolving bare selectors, including ambiguities.
	if project != nil {
		for _, unit := range files {
			if unit == file && project.targets == nil {
				continue
			}
			selected := false
			for _, d := range unit.Decls {
				fn, ok := d.(*ast.FuncDecl)
				if !ok || fn.Body == nil {
					continue
				}
				if (unit == file || share) && (project.targets[fn.Name.Name] || project.targets[""] && process.Marked(fn)) {
					selected = true
					continue
				}
				if search || unit == file {
					skipped = append(skipped, omitted{fn, fn.Body})
				}
				fn.Body = nil
			}
			if selected && unit != file {
				shared = append(shared, unit)
			}
		}
	}
	// The requested file comes first in files. Give go/types the build's
	// order instead, since it breaks ties between independent variable
	// initializers in Info.InitOrder. Test files follow the package files.
	ordered := slices.Clone(files)
	slices.SortFunc(ordered, func(a, b *ast.File) int {
		x := filepath.Base(fset.PositionFor(a.Pos(), false).Filename)
		y := filepath.Base(fset.PositionFor(b.Pos(), false).Filename)
		if xt, yt := strings.HasSuffix(x, "_test.go"), strings.HasSuffix(y, "_test.go"); xt != yt {
			if xt {
				return 1
			}
			return -1
		}
		return strings.Compare(x, y)
	})
	info := &types.Info{
		Types:      map[ast.Expr]types.TypeAndValue{},
		Defs:       map[*ast.Ident]types.Object{},
		Uses:       map[*ast.Ident]types.Object{},
		Selections: map[*ast.SelectorExpr]*types.Selection{},
	}
	if project == nil {
		info.Implicits = map[ast.Node]types.Object{}
		info.Instances = map[*ast.Ident]types.Instance{}
	}
	importing.Lock()
	defer importing.Unlock()
	if importing.dirs == nil {
		importing.fset = token.NewFileSet()
		importing.dirs = map[string]directoryImports{}
	}
	at, _ := filepath.Abs(dir)
	key := at + "\x00" + b.key
	imports, ok := importing.dirs[key]
	if !ok {
		files, path, err := b.exports(at)
		if err != nil {
			return nil, err
		}
		imports = directoryImports{files, path}
		importing.dirs[key] = imports
	}
	// The package is checked under its import path, so a package named like
	// one of the standard library's is not taken for it.
	as := imports.path
	if as == "" {
		as = file.Name.Name
	}
	if strings.HasSuffix(file.Name.Name, "_test") {
		as += "_test"
	}
	packages := len(imports.files) + 1
	load.SetAttributes(attribute.Int("go2tla.packages", packages), attribute.Int("go2tla.files", len(files)))
	load.End()
	_, check := telemetry.StartChild(ctx, "go2tla.typecheck", attribute.String("go2tla.package", as))
	from := importer.ForCompiler(importing.fset, "gc", func(path string) (io.ReadCloser, error) {
		file, ok := imports.files[path]
		if !ok {
			return nil, fmt.Errorf("no export data for %s", path)
		}
		return os.Open(file)
	})
	conf := types.Config{Importer: from, FakeImportC: true, Error: func(error) {}}
	pkg, _ := conf.Check(as, fset, ordered, info)
	check.End()
	src := &checked{fset: fset, file: file, info: info, pkg: pkg, files: files, beside: beside, packages: packages, facts: &extract.Facts{}, peers: peers}
	for _, s := range skipped {
		s.fn.Body = s.body
	}
	for _, sibling := range shared {
		other := fset.PositionFor(sibling.Pos(), false).Filename
		if project.byPath[other] == nil {
			view := *src
			view.file = sibling
			project.byPath[other] = &view
		}
	}
	return src, nil
}

// object is what a name refers to, or nil when the type check could not say.
func (s *checked) object(id *ast.Ident) types.Object {
	if s == nil || s.info == nil || id == nil {
		return nil
	}
	if obj := s.info.Uses[id]; obj != nil {
		return obj
	}
	return s.info.Defs[id]
}

// here gives the file that declares obj, as an absolute path, when it is code of this package: the
// checked package, or for an external test package, the package under test,
// which the same directory declares. ok is false for anything else.
func (s *checked) here(obj types.Object) (file string, ok bool) {
	if s == nil || obj == nil || obj.Pkg() == nil {
		return "", false
	}
	if obj.Pkg() == s.pkg {
		file, _ = filepath.Abs(s.fset.Position(obj.Pos()).Filename)
		return file, true
	}
	imported := importedFiles()
	if imported == nil {
		return "", false
	}
	file, _ = filepath.Abs(imported.Position(obj.Pos()).Filename)
	dir, _ := filepath.Abs(filepath.Dir(s.fset.Position(s.file.Pos()).Filename))
	if file == "" || filepath.Dir(file) != dir {
		return "", false
	}
	return file, true
}

// typeOf is the type of e, or nil when the check could not say.
func (s *checked) typeOf(e ast.Expr) types.Type {
	if s == nil || s.info == nil {
		return nil
	}
	t := s.info.TypeOf(e)
	if t == nil || t == types.Typ[types.Invalid] {
		return nil
	}
	return t
}

// builtin reports whether id is Go's predeclared name, such as close or
// false, and not a declaration of the package or the function that reuses the
// name.
func (s *checked) builtin(id *ast.Ident) bool {
	obj := s.object(id)
	return obj != nil && obj.Parent() == types.Universe
}

// declaresFunc reports whether a file of the package declares a function,
// or with method set a method, of the name. It reads the declarations as
// written, so it answers for a callee the type check could not resolve, such
// as a method of a type the package does not declare in full.
func (s *checked) declaresFunc(name string, method bool) bool {
	if s == nil {
		return false
	}
	declared := func(f *ast.File) bool {
		for _, decl := range f.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && fn.Name.Name == name && (fn.Recv != nil) == method {
				return true
			}
		}
		return false
	}
	// An external test can also dispatch to methods of the package under test.
	return slices.ContainsFunc(s.files, declared) || method && slices.ContainsFunc(s.beside, declared)
}

// dispatched reports whether f is a method of an interface, which runs
// whatever the dynamic type has. A method promoted from an embedded
// interface is one too, though the type it is selected on is a struct.
func dispatched(f *types.Func) bool {
	recv := f.Signature().Recv()
	return recv != nil && types.IsInterface(recv.Type())
}

// syntax reads path for its declarations alone, as the search for a
// function to follow reads it. For files outside the walk, parsing
// alone resolves the locals the supported-construct check needs.
func (files sources) syntax(path string) (*ast.File, error) {
	if src := files.byPath[path]; src != nil {
		return src.file, nil
	}
	return parser.ParseFile(token.NewFileSet(), path, nil, 0)
}

// callee resolves the name of a call through parentheses and type
// arguments. A selection is a field or method, a qualified name is
// not. A nil name means the call has no name to resolve.
func (s *checked) callee(fun ast.Expr) (name ast.Expr, obj types.Object, selected bool) {
	for {
		switch x := ast.Unparen(fun).(type) {
		case *ast.IndexExpr:
			fun = x.X
		case *ast.IndexListExpr:
			fun = x.X
		case *ast.Ident:
			return x, s.object(x), false
		case *ast.SelectorExpr:
			if sel := s.info.Selections[x]; sel != nil {
				return x, sel.Obj(), true
			}
			return x, s.object(x.Sel), false
		default:
			return nil, nil, false
		}
	}
}

// runs resolves a call to a local function or method. A known empty
// target means a function value, import or other non-local call. Unknown
// targets, including interface dispatch, need a search by name.
func (n naming) runs(fun ast.Expr) (target Process, known bool) {
	name, obj, selected := n.src.callee(fun)
	if obj == nil {
		// A literal or a call of what another call returns needs no lookup.
		return Process{}, name == nil
	}
	f, ok := obj.(*types.Func)
	if !ok {
		return Process{}, true
	}
	if selected && dispatched(f) {
		return Process{}, false
	}
	f = f.Origin()
	file, mine := n.src.here(f)
	if !mine {
		return Process{}, true
	}
	selector := f.Name()
	if recv := f.Signature().Recv(); recv != nil {
		t := recv.Type()
		if p, ok := t.(*types.Pointer); ok {
			t = p.Elem()
		}
		named, ok := types.Unalias(t).(*types.Named)
		if !ok {
			return Process{}, true
		}
		selector = named.Obj().Name() + "." + selector
	}
	return Process{File: file, Function: selector}, true
}

// importedFiles is the file set that holds the positions of what the
// packages a scenario imports declare.
func importedFiles() *token.FileSet {
	importing.Lock()
	defer importing.Unlock()
	return importing.fset
}
