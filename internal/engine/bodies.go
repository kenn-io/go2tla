package engine

import (
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"go.kenn.io/go2tla/internal/effects"
	"go.kenn.io/go2tla/internal/extract"
	"go.kenn.io/go2tla/internal/telemetry"
	"go.opentelemetry.io/otel/attribute"
	"golang.org/x/tools/go/gcexportdata"
	"golang.org/x/tools/go/packages"
)

type fileStamp struct {
	path      string
	size, mod int64
}

// scenarioBuild is what one run of the go command listed for a scenario's
// directory, and the types read from it so far.
type scenarioBuild struct {
	key  string
	test bool
	// dir is absolute. Its files are named with prefix, as the caller
	// wrote the path.
	dir, prefix string
	fset        *token.FileSet
	// root and the packages it imports are as listed, without types.
	root     *packages.Package
	dirs     map[string][]fileStamp
	metadata map[string]fileStamp

	sync.Mutex
	// bodies holds the library packages a scenario read a body of, by path.
	bodies map[string]bool
	src    *checked
	// effects reads what library functions change, for every check of the
	// build.
	effects *effects.Analysis
	views   map[*ast.File]*checked

	// syntax holds the files whose bodies a check may read.
	syntaxLock sync.Mutex
	syntax     map[*packages.Package]parsed

	// typesLock lets one type check run at a time. Two packages that import a
	// third share its types, and go/types reads some of those without a lock
	// while another check completes them (go.dev/issue/81122).
	typesLock sync.Mutex
}

type parsed struct {
	files []*ast.File
	errs  []error
}

// buildCache keeps the build of the latest directory alive across calls,
// without retaining every build a scan has visited.
type buildCache struct {
	sync.Mutex
	dir     string
	current *checkedDirectory
}

// checkedDirectory holds one directory's build. Its lock is held while the
// build is listed, so callers of one directory wait for one listing, and
// callers of another do not.
type checkedDirectory struct {
	sync.Mutex
	build *scenarioBuild
}

var checkedCache buildCache

func parseIn(ctx context.Context, path string) (*checked, error) {
	return checkedCache.parseIn(ctx, path)
}

func (c *buildCache) parseIn(ctx context.Context, path string) (*checked, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	dir := filepath.Dir(abs)
	return c.in(dir).parseIn(ctx, dir, path)
}

func (c *buildCache) in(dir string) *checkedDirectory {
	c.Lock()
	defer c.Unlock()
	if c.dir != dir {
		c.dir, c.current = dir, &checkedDirectory{}
	}
	return c.current
}

func (cache *checkedDirectory) parseIn(ctx context.Context, dir, path string) (*checked, error) {
	cache.Lock()
	defer cache.Unlock()
	key := building().key
	if b := cache.build; b != nil && b.key == key && b.test == strings.HasSuffix(path, "_test.go") && b.current() {
		if view := b.view(path); view != nil {
			tellKept(ctx)
			return view, nil
		}
	}
	cache.build = nil
	b, err := listScenario(ctx, dir, path)
	if err != nil {
		return nil, err
	}
	b.key = key
	b.check(ctx)
	view := b.view(path)
	if view == nil {
		return nil, fmt.Errorf("no package in the build contains %s", path)
	}
	if b.resolved() {
		cache.build = b
	}
	return view, nil
}

// tellKept says in the trace that a check found its build in the cache.
func tellKept(ctx context.Context) {
	_, span := telemetry.StartChild(ctx, "go2tla.load", attribute.Bool("go2tla.cached", true))
	span.End()
}

func (b *scenarioBuild) view(path string) *checked {
	b.Lock()
	defer b.Unlock()
	for _, f := range b.src.files {
		if b.fset.PositionFor(f.Pos(), false).Filename == path {
			return b.scenarioView(f)
		}
	}
	return nil
}

// scenarioView gives the one view each entry file has of the latest check.
// The caller holds b's lock.
func (b *scenarioBuild) scenarioView(entry *ast.File) *checked {
	view := b.views[entry]
	if view == nil {
		view = b.src.enteredBy(entry)
		b.views[entry] = view
	}
	return view
}

// The assignment index numbers callback candidates in source order.
// Preserve the entry file first, then directory order. The views share
// the Go build but each order needs its own index.
func (src *checked) enteredBy(entry *ast.File) *checked {
	view := *src
	view.file = entry
	view.facts = &extract.Facts{}
	view.files = []*ast.File{entry}
	for _, f := range src.files {
		if f != entry {
			view.files = append(view.files, f)
		}
	}
	return &view
}

// withBodies gives the view of src with the bodies of the library package
// at path. It checks the whole build again, since types read from export
// data and types checked from source are never the same objects. The
// scenario's own syntax stays, so the functions found in it do too.
func (src *checked) withBodies(ctx context.Context, path string) *checked {
	b := src.build
	b.Lock()
	defer b.Unlock()
	if !b.bodies[path] {
		b.bodies[path] = true
		b.check(ctx)
	}
	return b.scenarioView(src.file)
}

// listScenario asks the go command which packages the build of path's
// package has, and where their source and export data are.
func listScenario(ctx context.Context, dir, path string) (*scenarioBuild, error) {
	ctx, span := telemetry.StartChild(ctx, "go2tla.load", attribute.String("go2tla.file", path))
	defer span.End()
	test := strings.HasSuffix(path, "_test.go")
	cfg := config(dir, test)
	cfg.Context = ctx
	cfg.Mode = packages.NeedName | packages.NeedFiles | packages.NeedCompiledGoFiles | packages.NeedImports |
		packages.NeedDeps | packages.NeedModule | packages.NeedTypesSizes | packages.NeedExportFile
	// The reader follows positions in export data back to source, even
	// when GOFLAGS trims paths in the test binary.
	cfg.BuildFlags = append(cfg.BuildFlags, "-trimpath=false")
	b := &scenarioBuild{
		test: test, dir: dir, fset: token.NewFileSet(),
		dirs: make(map[string][]fileStamp), metadata: make(map[string]fileStamp),
		bodies: make(map[string]bool), syntax: make(map[*packages.Package]parsed),
	}
	b.prefix, _ = filepath.Split(path)
	// Track missing metadata too: creating a workspace or vendor directory
	// can change the build without changing any selected source.
	module := false
	for at := dir; ; at = filepath.Dir(at) {
		for _, name := range []string{"go.mod", "go.sum", "go.work", "go.work.sum", "vendor/modules.txt"} {
			file := filepath.Join(at, name)
			stamp := metadataStamp(file)
			b.metadata[file] = stamp
			if name == "go.mod" && stamp.size >= 0 {
				module = true
			}
		}
		if at == filepath.Dir(at) {
			break
		}
	}
	if work := os.Getenv("GOWORK"); filepath.IsAbs(work) {
		b.metadata[work] = metadataStamp(work)
		vendor := filepath.Join(filepath.Dir(work), "vendor/modules.txt")
		b.metadata[vendor] = metadataStamp(vendor)
	}
	if !module && os.Getenv("GO111MODULE") == "" {
		cfg.Env = append(cfg.Env, "GO111MODULE=off")
	}
	roots, err := packages.Load(cfg, ".")
	if err != nil {
		return nil, err
	}
	var problem string
	packages.Visit(roots, func(p *packages.Package) bool {
		for _, e := range p.Errors {
			if untidy(e.Msg) {
				problem = e.Msg
			}
		}
		return true
	}, nil)
	if problem != "" {
		return nil, fmt.Errorf("run go mod tidy in that module: %s", problem)
	}
	for _, p := range roots {
		if slices.ContainsFunc(p.CompiledGoFiles, func(name string) bool { return b.filename(name) == path }) {
			if b.root != nil {
				return nil, fmt.Errorf("multiple builds of %s", path)
			}
			b.root = p
		}
	}
	if b.root == nil {
		return nil, fmt.Errorf("no package in the build contains %s", path)
	}
	count := 0
	packages.Visit([]*packages.Package{b.root}, func(p *packages.Package) bool {
		count++
		if !b.fixed(p) {
			b.stamp(p)
		}
		return true
	}, nil)
	span.SetAttributes(attribute.Int("go2tla.packages", count), attribute.Int("go2tla.files", len(b.root.CompiledGoFiles)))
	return b, nil
}

// fixed reports a package of the standard library or the module cache,
// whose files no edit changes while a test runs.
func (b *scenarioBuild) fixed(p *packages.Package) bool {
	m := p.Module
	if m == nil {
		return b.root.Module != nil
	}
	if m.Replace != nil {
		m = m.Replace
	}
	return m.Version != ""
}

func (b *scenarioBuild) stamp(p *packages.Package) {
	for _, file := range p.GoFiles {
		at := filepath.Dir(file)
		if _, ok := b.dirs[at]; !ok {
			b.dirs[at] = stamps(at)
		}
	}
	for _, file := range p.CompiledGoFiles {
		if !strings.HasSuffix(file, ".go") || b.dirs[filepath.Dir(file)] == nil {
			b.metadata[file] = metadataStamp(file)
		}
	}
	if p.Module != nil && p.Module.GoMod != "" {
		b.metadata[p.Module.GoMod] = metadataStamp(p.Module.GoMod)
	}
}

// resolved reports that the build found every package it imports. No
// file of a missing package tells when it appears, so a build that lacks
// one is not kept.
func (b *scenarioBuild) resolved() bool {
	ok := true
	packages.Visit([]*packages.Package{b.root}, func(p *packages.Package) bool {
		ok = ok && (len(p.Errors) == 0 || len(p.CompiledGoFiles) != 0)
		return ok
	}, nil)
	return ok
}

func (b *scenarioBuild) filename(name string) string {
	if filepath.Dir(name) == b.dir {
		return b.prefix + filepath.Base(name)
	}
	return name
}

// check gives every package of the build its types, dependencies first, in
// one graph. The scenario's module comes from source, since a check reads
// its bodies and unexported names, and so does a library package in
// b.bodies. Export data serves the rest at a small part of the cost.
//
// A package that imports one checked from source is checked from source
// too. Export data therefore only ever refers to packages read from export
// data, all through one map, and no declaration gets two objects.
func (b *scenarioBuild) check(ctx context.Context) {
	_, span := telemetry.StartChild(ctx, "go2tla.typecheck", attribute.String("go2tla.package", b.root.PkgPath))
	defer span.End()
	graph := make(map[*types.Package]*packages.Package)
	done := make(map[*packages.Package]*packages.Package)
	exported := make(map[string]*types.Package)
	// pending holds a channel for each package from source, closed once it
	// has its types. The files are read at the same time. Each check waits
	// for the packages it imports, and for typesLock.
	pending := make(map[*packages.Package]chan struct{})
	var starts []func()
	packages.Visit([]*packages.Package{b.root}, nil, func(listed *packages.Package) {
		p := *listed
		p.Fset, p.Errors = b.fset, slices.Clip(p.Errors)
		p.Imports = make(map[string]*packages.Package, len(listed.Imports))
		bodies := listed == b.root || b.inModule(p.PkgPath) || b.bodies[p.PkgPath]
		var waits []chan struct{}
		for path, dep := range listed.Imports {
			p.Imports[path] = done[dep]
			if from := pending[dep]; from != nil {
				waits = append(waits, from)
			}
		}
		fromSource := bodies || p.ExportFile == "" || len(waits) != 0
		if p.PkgPath == "unsafe" {
			p.Types, fromSource = types.Unsafe, false
		} else if !fromSource {
			// A file the reader cannot decode leaves the source to read.
			fromSource = readExports(&p, exported) != nil
		}
		if fromSource {
			p.Types = types.NewPackage(p.PkgPath, p.Name)
			ready := make(chan struct{})
			pending[listed] = ready
			starts = append(starts, func() {
				defer close(ready)
				for _, from := range waits {
					<-from
				}
				b.checkSource(listed, &p, bodies)
			})
		}
		done[listed], graph[p.Types] = &p, &p
	})
	// Reading export data may add names to a package read before, so no
	// check starts until all of it is read. None of it needs a check first.
	var group sync.WaitGroup
	for _, start := range starts {
		group.Go(start)
	}
	group.Wait()
	root := done[b.root]
	files := slices.Clone(root.Syntax)
	name := func(f *ast.File) string { return filepath.Base(b.fset.PositionFor(f.Pos(), false).Filename) }
	slices.SortFunc(files, func(a, b *ast.File) int { return strings.Compare(name(a), name(b)) })
	b.src = &checked{
		fset: b.fset, files: files, pkg: root.Types, info: root.TypesInfo,
		packages: len(graph), graph: graph, build: b,
	}
	b.views = make(map[*ast.File]*checked)
	if b.effects == nil {
		b.effects = effects.New(b.root)
		b.effects.Reads, b.effects.Fixed = extract.KnownReader, b.fixed
		b.effects.Expect(root.TypesInfo)
	}
}

// inModule reports an import path of the scenario's module, by the rule
// extract follows bodies by.
func (b *scenarioBuild) inModule(path string) bool {
	m := b.root.Module
	return m != nil && (path == m.Path || strings.HasPrefix(path, m.Path+"/"))
}

func readExports(p *packages.Package, exported map[string]*types.Package) error {
	file, err := os.Open(p.ExportFile)
	if err != nil {
		return err
	}
	defer file.Close()
	in, err := gcexportdata.NewReader(file)
	if err != nil {
		return err
	}
	pkg, err := gcexportdata.Read(in, p.Fset, exported, p.PkgPath)
	if err != nil {
		return err
	}
	// The reader lists every package the data mentions. A lookup by import
	// follows what the files import, as it does for a package from source.
	imports := make([]*types.Package, 0, len(p.Imports))
	for _, path := range slices.Sorted(maps.Keys(p.Imports)) {
		imports = append(imports, p.Imports[path].Types)
	}
	pkg.SetImports(imports)
	p.Types = pkg
	return nil
}

// checkSource type-checks a package from its files, and keeps the syntax
// and what each name refers to only where a check may read the bodies.
func (b *scenarioBuild) checkSource(listed, p *packages.Package, bodies bool) {
	b.syntaxLock.Lock()
	read, ok := b.syntax[listed]
	b.syntaxLock.Unlock()
	if !ok {
		mode := parser.SkipObjectResolution
		if bodies {
			mode |= parser.ParseComments
		}
		read = b.parse(listed.CompiledGoFiles, mode)
		if bodies {
			b.syntaxLock.Lock()
			b.syntax[listed] = read
			b.syntaxLock.Unlock()
		}
	}
	report := func(err error) {
		p.Errors = append(p.Errors, packages.Error{Msg: err.Error(), Kind: packages.TypeError})
	}
	for _, err := range read.errs {
		report(err)
	}
	conf := types.Config{IgnoreFuncBodies: !bodies, Sizes: p.TypesSizes, Error: report, Importer: importerFunc(func(path string) (*types.Package, error) {
		if dep := p.Imports[path]; dep != nil {
			return dep.Types, nil
		}
		return nil, fmt.Errorf("no package %s in the build", path)
	})}
	if p.Module != nil && p.Module.GoVersion != "" {
		conf.GoVersion = "go" + p.Module.GoVersion
	}
	if bodies {
		p.Syntax = read.files
		p.TypesInfo = &types.Info{
			Types:      make(map[ast.Expr]types.TypeAndValue),
			Defs:       make(map[*ast.Ident]types.Object),
			Uses:       make(map[*ast.Ident]types.Object),
			Implicits:  make(map[ast.Node]types.Object),
			Instances:  make(map[*ast.Ident]types.Instance),
			Selections: make(map[*ast.SelectorExpr]*types.Selection),
		}
	}
	b.typesLock.Lock()
	defer b.typesLock.Unlock()
	// report has every error Files gives.
	_ = types.NewChecker(&conf, b.fset, p.Types, p.TypesInfo).Files(read.files)
}

type importerFunc func(path string) (*types.Package, error)

func (f importerFunc) Import(path string) (*types.Package, error) { return f(path) }

func (b *scenarioBuild) parse(names []string, mode parser.Mode) parsed {
	files, errs := make([]*ast.File, len(names)), make([]error, len(names))
	var group sync.WaitGroup
	for i, name := range names {
		group.Go(func() {
			data, err := os.ReadFile(name)
			if err == nil {
				files[i], err = parser.ParseFile(b.fset, b.filename(name), data, mode)
			}
			errs[i] = err
		})
	}
	group.Wait()
	return parsed{
		slices.DeleteFunc(files, func(f *ast.File) bool { return f == nil }),
		slices.DeleteFunc(errs, func(err error) bool { return err == nil }),
	}
}

func metadataStamp(path string) fileStamp {
	info, err := os.Stat(path)
	if os.IsNotExist(err) {
		return fileStamp{path, -1, 0}
	}
	if err != nil {
		return fileStamp{path, -2, 0}
	}
	return fileStamp{path, info.Size(), info.ModTime().UnixNano()}
}

func (b *scenarioBuild) current() bool {
	for path, old := range b.metadata {
		if old.size == -2 || metadataStamp(path) != old {
			return false
		}
	}
	for dir, old := range b.dirs {
		if old == nil || !slices.Equal(old, stamps(dir)) {
			return false
		}
	}
	return true
}

// stamps follows symlinks to the files the build reads. A directory
// or file we cannot stat is never a cache hit.
func stamps(dir string) []fileStamp {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	entries = slices.DeleteFunc(entries, func(e os.DirEntry) bool { return e.IsDir() || !strings.HasSuffix(e.Name(), ".go") })
	files := make([]fileStamp, len(entries))
	for i, e := range entries {
		info, err := os.Stat(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil
		}
		files[i] = fileStamp{e.Name(), info.Size(), info.ModTime().UnixNano()}
	}
	return files
}
