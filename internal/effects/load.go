package effects

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"slices"
	"strings"
	"sync"

	"golang.org/x/tools/go/gcexportdata"
	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"
)

// Analysis reads the packages of one build. The packages are as go list
// gives them, with the files and the export data of each.
type Analysis struct {
	list map[string]*packages.Package
	fset *token.FileSet
	// exported holds the types read from export data. A package read from
	// source gets objects of its own, so functions are known by name.
	exported map[string]*types.Package
	// prog has a place for every package read, and each it imports.
	prog   *ssa.Program
	source map[string]*source
	done   map[string]*Summary
	// overlapping remembers which types share memory, by key.
	overlapping map[[2]string]bool
	codes       map[*ssa.Function]*code
	// inside remembers what within found, by the key of the type.
	inside map[string][]types.Type
	// found remembers what finds found, by the method and the key of the type.
	found map[string]finding
	// wanted holds the functions of a package that code read before calls,
	// by name, so that one reading of the package serves them all.
	wanted map[string]map[string]bool
	// settled holds the summaries of functions in SSA form, and walk those of
	// the package being read that are not settled.
	settled map[*ssa.Function]*Summary
	walk    *settling

	// Fixed reports a package of the standard library or a released module,
	// whose source no edit changes, or is nil. Set it before the first question.
	Fixed func(*packages.Package) bool
	keys  map[string]string
	// Reads reports a method known to leave its receiver as it was, however
	// it does so, or nil. Set it before the first question.
	Reads func(*types.Func) bool

	// failures says where the analysis itself failed (see attempt).
	failures []string

	lock sync.Mutex
}

type source struct {
	files []*ast.File
	// named lists the functions and methods of a name, and bodies those whose
	// bodies the SSA form has.
	named  map[string][]*ast.FuncDecl
	bodies map[*ast.FuncDecl]bool
	funcs  map[string]*ssa.Function
	err    error
}

// want adds the functions called name, and every function of the package
// their bodies name, and reports whether that added any. A generated client
// can have tens of thousands of functions, of which a call reaches a few.
func (s *source) want(name string) bool {
	grew := false
	todo := []string{name}
	seen := map[string]bool{}
	for len(todo) > 0 {
		name := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if seen[name] {
			continue
		}
		seen[name] = true
		for _, d := range s.named[name] {
			if s.bodies[d] {
				continue
			}
			s.bodies[d], grew = true, true
			ast.Inspect(d.Body, func(n ast.Node) bool {
				if id, ok := n.(*ast.Ident); ok && !seen[id.Name] && s.named[id.Name] != nil {
					todo = append(todo, id.Name)
				}
				return true
			})
		}
	}
	return grew
}

// New gives an analysis of the packages root imports, itself included.
func New(roots ...*packages.Package) *Analysis {
	a := &Analysis{
		list: map[string]*packages.Package{}, fset: token.NewFileSet(), exported: map[string]*types.Package{},
		source: map[string]*source{}, done: map[string]*Summary{}, wanted: map[string]map[string]bool{}, overlapping: map[[2]string]bool{}, codes: map[*ssa.Function]*code{},
		settled: map[*ssa.Function]*Summary{}, keys: map[string]string{}, walk: newSettling(),
	}
	a.prog = ssa.NewProgram(a.fset, 0)
	packages.Visit(roots, func(p *packages.Package) bool {
		a.list[p.PkgPath] = p
		return true
	}, nil)
	return a
}

func (a *Analysis) export(path string) (*types.Package, error) {
	if path == "unsafe" {
		return types.Unsafe, nil
	}
	if p := a.exported[path]; p != nil && p.Complete() {
		return p, nil
	}
	p := a.list[path]
	if p == nil {
		return nil, fmt.Errorf("the build does not list %s", path)
	}
	if p.ExportFile == "" {
		return a.declarations(p)
	}
	file, err := os.Open(p.ExportFile)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	in, err := gcexportdata.NewReader(file)
	if err != nil {
		return nil, err
	}
	return gcexportdata.Read(in, a.fset, a.exported, path)
}

// declarations type-checks what a package declares, where Go could not build
// it and so has no export data for it.
func (a *Analysis) declarations(p *packages.Package) (*types.Package, error) {
	s := a.source[p.PkgPath]
	if s == nil {
		s = a.parse(p.PkgPath)
		a.source[p.PkgPath] = s
	}
	if s.err != nil {
		return nil, s.err
	}
	conf := types.Config{Sizes: p.TypesSizes, IgnoreFuncBodies: true, Error: func(error) {}, Importer: importerFunc(func(ip string) (*types.Package, error) {
		if dep := p.Imports[ip]; dep != nil {
			ip = dep.PkgPath
		}
		return a.export(ip)
	})}
	pkg, _ := conf.Check(p.PkgPath, a.fset, s.files, nil)
	a.exported[p.PkgPath] = pkg
	return pkg, nil
}

type importerFunc func(string) (*types.Package, error)

func (f importerFunc) Import(path string) (*types.Package, error) { return f(path) }

// read builds the SSA form of the functions of a package called name, and of
// those they reach in it, from the source.
func (a *Analysis) read(path, name string) *source {
	s := a.source[path]
	if s == nil {
		s = a.parse(path)
		a.source[path] = s
	}
	if s.err != nil || len(s.bodies) > 0 && !s.want(name) {
		return s
	}
	s.want(name)
	for name := range a.wanted[path] {
		s.want(name)
	}
	p := a.list[path]
	files := make([]*ast.File, len(s.files))
	for i, f := range s.files {
		stripped := *f
		stripped.Decls = make([]ast.Decl, len(f.Decls))
		for j, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Body != nil && !s.bodies[fd] {
				bare := *fd
				bare.Body = nil
				d = &bare
			}
			stripped.Decls[j] = d
		}
		files[i] = &stripped
	}
	info := &types.Info{
		Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{},
		Implicits: map[ast.Node]types.Object{}, Instances: map[*ast.Ident]types.Instance{}, Scopes: map[ast.Node]*types.Scope{},
		Selections: map[*ast.SelectorExpr]*types.Selection{}, FileVersions: map[*ast.File]string{},
	}
	// A body left out leaves imports unused and functions without a body,
	// which are errors to the type checker and nothing here.
	var problem error
	conf := types.Config{
		Sizes: p.TypesSizes, FakeImportC: true, DisableUnusedImportCheck: true,
		Error: func(err error) {
			var te types.Error
			if errors.As(err, &te) && !te.Soft && !strings.Contains(te.Msg, "missing function body") && !strings.Contains(te.Msg, "must have a body") && problem == nil {
				problem = err
			}
		},
		Importer: importerFunc(func(ip string) (*types.Package, error) {
			if dep := p.Imports[ip]; dep != nil {
				ip = dep.PkgPath
			}
			return a.export(ip)
		}),
	}
	if p.Module != nil && p.Module.GoVersion != "" {
		conf.GoVersion = "go" + p.Module.GoVersion
	}
	pkg := types.NewPackage(path, p.Name)
	_ = types.NewChecker(&conf, a.fset, pkg, info).Files(files)
	if problem != nil {
		s.err = problem
		return s
	}
	a.want(info)
	for _, dep := range pkg.Imports() {
		if a.prog.Package(dep) == nil {
			a.prog.CreatePackage(dep, nil, nil, true)
		}
	}
	a.prog.CreatePackage(pkg, files, info, false).Build()
	s.funcs = map[string]*ssa.Function{}
	for _, f := range files {
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok {
				if obj, ok := info.Defs[fd.Name].(*types.Func); ok {
					if fn := a.prog.FuncValue(obj); fn != nil {
						s.funcs[obj.FullName()] = fn
					}
				}
			}
		}
	}
	return s
}

// Expect tells the analysis what the code it is about to be asked about uses.
func (a *Analysis) Expect(info *types.Info) {
	a.lock.Lock()
	defer a.lock.Unlock()
	a.want(info)
}

func (a *Analysis) want(info *types.Info) {
	for _, obj := range info.Uses {
		fn, ok := obj.(*types.Func)
		if !ok || fn.Pkg() == nil {
			continue
		}
		path := fn.Pkg().Path()
		if a.wanted[path] == nil {
			a.wanted[path] = map[string]bool{}
		}
		a.wanted[path][fn.Name()] = true
	}
}

func (a *Analysis) parse(path string) *source {
	s := &source{named: map[string][]*ast.FuncDecl{}, bodies: map[*ast.FuncDecl]bool{}, funcs: map[string]*ssa.Function{}}
	p := a.list[path]
	if p == nil {
		s.err = errors.New("the build does not list its package")
		return s
	}
	s.files = make([]*ast.File, len(p.CompiledGoFiles))
	errs := make([]error, len(s.files))
	var group sync.WaitGroup
	for i, name := range p.CompiledGoFiles {
		group.Go(func() { s.files[i], errs[i] = parser.ParseFile(a.fset, name, nil, parser.SkipObjectResolution) })
	}
	group.Wait()
	if s.err = errors.Join(errs...); s.err != nil {
		return s
	}
	for _, f := range s.files {
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Body != nil && (fd.Recv != nil || fd.Name.Name != "init") {
				s.named[fd.Name.Name] = append(s.named[fd.Name.Name], fd)
			}
		}
	}
	return s
}

// Of gives the summary of a function of any package of the build. Its types
// may come from another reading of the same build.
func (a *Analysis) Of(fn *types.Func) *Summary {
	a.lock.Lock()
	defer a.lock.Unlock()
	defer a.release()
	return a.byFunc(fn)
}

// release drops the syntax and the SSA form of the packages read, once there
// are many. The summaries stay, and a package needed again is read again.
func (a *Analysis) release() {
	if len(a.source) > keptPackages {
		clear(a.settled)
		clear(a.codes)
		clear(a.source)
		a.prog = ssa.NewProgram(a.fset, 0)
	}
}

const keptPackages = 256

// MethodOf gives the method of type t that run names, with its summary, or nil.
func (a *Analysis) MethodOf(t types.Type, run Run) (*types.Func, *Summary) {
	fn, _, _ := a.methodOf(t, run)
	if fn == nil {
		return nil, nil
	}
	a.lock.Lock()
	defer a.lock.Unlock()
	defer a.release()
	return fn, a.ofMethod(fn)
}

func (a *Analysis) byFunc(fn *types.Func) *Summary {
	fn = fn.Origin()
	name := fn.FullName()
	if s := a.done[name]; s != nil {
		return s
	}
	sig := fn.Signature()
	if s := listed(fn); s != nil {
		a.done[name] = s
		return s
	}
	if fn.Pkg() == nil {
		return opaque(sig, Why{What: "its code is not known"})
	}
	if key := a.shared(fn.Pkg().Path()); key != "" {
		if s, ok := sharedSummaries.Load(key + name); ok {
			a.done[name] = s.(*Summary)
			return s.(*Summary)
		}
	}
	src := a.read(fn.Pkg().Path(), fn.Name())
	if src.err != nil {
		return opaque(sig, Why{What: "its source could not be read (" + strings.SplitN(src.err.Error(), "\n", 2)[0] + ")"})
	}
	f := src.funcs[name]
	if f == nil {
		return opaque(sig, Why{What: "its source was not found"})
	}
	return a.summary(f)
}

// opaque is the summary of a function whose body the analysis does not have.
func opaque(sig *types.Signature, why Why) *Summary {
	s := newSummary(sig.Results().Len())
	n := 0
	for v := range taken(sig) {
		if refers(v.Type()) {
			s.unknown[surface(n)] = why
		}
		n++
	}
	for i := range s.Results {
		s.Results[i].Global = refers(sig.Results().At(i).Type())
	}
	s.GlobalWrites[AnyCell] = why
	return s
}

// declared gives the function of the source that fn is, or nil for a closure or
// a wrapper. A method value, and a promoted method, run a wrapper with the
// object of the method and operands of its own.
func declared(fn *ssa.Function) *types.Func {
	obj, _ := fn.Object().(*types.Func)
	if obj == nil || len(fn.FreeVars) > 0 || strings.Contains(fn.Synthetic, "wrapper") || strings.Contains(fn.Synthetic, "thunk") {
		return nil
	}
	return obj
}

// summary gives the summary of a function in SSA form: of the package being
// read, or one another package declares.
func (a *Analysis) summary(fn *ssa.Function) *Summary {
	if o := fn.Origin(); o != nil {
		fn = o
	}
	if obj := declared(fn); obj != nil {
		name := obj.FullName()
		if s := a.done[name]; s != nil {
			return s
		}
		if s := listed(obj); s != nil {
			a.done[name] = s
			return s
		}
		if fn.Blocks == nil {
			if src := a.source[obj.Pkg().Path()]; src != nil && src.funcs[name] == fn && src.bodiless(fn) {
				return a.keep(obj, bodiless(obj.Signature()))
			}
			// The walk below is of another package, whose fixpoint is its own.
			walk := a.walk
			a.walk = newSettling()
			s := a.byFunc(obj)
			a.walk = walk
			return s
		}
	}
	if fn.Blocks == nil {
		return opaque(fn.Signature, Why{What: "it has no Go source"})
	}
	return a.settle(fn)
}

// bodiless reports a function the package declares without a body, not one
// whose body was left out of the SSA form.
func (s *source) bodiless(fn *ssa.Function) bool {
	d, ok := fn.Syntax().(*ast.FuncDecl)
	if !ok {
		return false
	}
	return !slices.ContainsFunc(s.named[d.Name.Name], func(o *ast.FuncDecl) bool { return o.Name == d.Name })
}

// bodiless is the summary of a function written in assembly or in the
// runtime. It may write the plain values it is given the address of, but
// keeps no pointer to them. What it does with any other operand is not known.
func bodiless(sig *types.Signature) *Summary {
	why := Why{What: "it has no Go source"}
	s := opaque(sig, why)
	// Nor does it look for what a package variable leads to.
	clear(s.GlobalWrites)
	o := 0
	for v := range taken(sig) {
		var to types.Type
		switch u := v.Type().Underlying().(type) {
		case *types.Pointer:
			to = u.Elem()
		case *types.Slice:
			to = u.Elem()
		}
		if to != nil && !refers(to) && !parametric(to) {
			delete(s.unknown, surface(o))
			put(s.writes, surface(o), at(to), Why{What: "it has no Go source, and may write it"})
		}
		o++
	}
	return s
}

func (a *Analysis) keep(fn *types.Func, s *Summary) *Summary {
	name := fn.FullName()
	a.done[name] = s
	if key := a.shared(fn.Pkg().Path()); key != "" {
		sharedSummaries.Store(key+name, s)
	}
	return s
}

// sharedSummaries holds the summaries of functions of packages no edit
// changes, for every build in the process. The key is the file of the package's
// export data, which the go command names by its content, and the function.
var sharedSummaries sync.Map

// shared gives the key of a package whose source, and that of all it imports,
// is of the standard library or a released module, or "".
func (a *Analysis) shared(path string) string {
	key, ok := a.keys[path]
	if ok {
		return key
	}
	p := a.list[path]
	fixed := p != nil && p.ExportFile != "" && a.Fixed != nil && a.Fixed(p)
	if fixed {
		for _, dep := range p.Imports {
			fixed = fixed && (dep.PkgPath == "unsafe" || a.shared(dep.PkgPath) != "")
		}
	}
	if fixed {
		key = p.ExportFile + " "
		if a.Reads != nil {
			key += "reads " // which every caller sets to the same rule
		}
	}
	a.keys[path] = key
	return key
}

// settling is the state of one walk over functions that call each other. A
// group of functions that all reach each other settles together, and one that
// calls into no function still being walked is done (Tarjan's algorithm).
type settling struct {
	// found holds what is known of each function so far, and low the lowest
	// place in the stack its calls reach.
	found map[*ssa.Function]*Summary
	low   map[*ssa.Function]int
	stack []*ssa.Function
	place map[*ssa.Function]int
	// open holds the functions walked whose group is not done, in order.
	open []*ssa.Function
	// reached is the lowest place reached by the function being walked, and
	// repeated is set where a call reached one still being walked.
	reached  int
	repeated map[int]bool
	// used holds the callees a function was last analysed with whose summaries
	// may still grow, in order.
	used map[*ssa.Function][]usedCallee
}

// usedCallee is a function and the size its summary had.
type usedCallee struct {
	fn   *ssa.Function
	size int
}

// within lists the types with methods that a value of type t holds or leads to,
// its own first. What an interface in it holds has a region of its own.
func (a *Analysis) within(t types.Type) []types.Type {
	name := typeKey(t)
	if a.inside == nil {
		a.inside = map[string][]types.Type{}
	}
	out, ok := a.inside[name]
	if !ok {
		out = Within(t)
		a.inside[name] = out
	}
	return out
}

func newSettling() *settling {
	return &settling{found: map[*ssa.Function]*Summary{}, low: map[*ssa.Function]int{}, place: map[*ssa.Function]int{}, repeated: map[int]bool{}, used: map[*ssa.Function][]usedCallee{}}
}

// settle finds the summary of a function whose body is at hand. A call back
// into a function being walked takes what is known of it so far, and the first
// of the group repeats until nothing in the group changes.
func (a *Analysis) settle(fn *ssa.Function) *Summary {
	if s := a.settled[fn]; s != nil {
		return s
	}
	w := a.walk
	s := a.settling(fn)
	if n := len(w.stack); n > 0 && a.settled[fn] == nil {
		caller := w.stack[n-1]
		if !slices.ContainsFunc(w.used[caller], func(u usedCallee) bool { return u.fn == fn }) {
			w.used[caller] = append(w.used[caller], usedCallee{fn, s.size()})
		}
	}
	return s
}

func (a *Analysis) settling(fn *ssa.Function) *Summary {
	w := a.walk
	if at, ok := w.place[fn]; ok {
		w.reached = min(w.reached, at)
		w.repeated[at] = true
		if s := w.found[fn]; s != nil {
			return s
		}
		return newSummary(fn.Signature.Results().Len())
	}
	if low, ok := w.low[fn]; ok {
		// Walked already in this round, in a group that is not done.
		w.reached = min(w.reached, low)
		return w.found[fn]
	}
	at, start, outside := len(w.stack), len(w.open), w.reached
	w.stack = append(w.stack, fn)
	w.place[fn] = at
	low, before := at, -1
	for {
		w.reached = at
		delete(w.repeated, at)
		if w.found[fn] == nil || !a.same(fn) {
			w.used[fn] = nil
			w.found[fn] = a.attempt(fn)
		}
		low = min(low, w.reached)
		size := w.size(start) + w.found[fn].size()
		if low < at || !w.repeated[at] || size == before {
			break
		}
		before = size
		// Walk the group again with what this round found.
		for _, f := range w.open[start:] {
			delete(w.low, f)
		}
		w.open = w.open[:start]
	}
	w.stack = w.stack[:at]
	delete(w.place, fn)
	w.open = append(w.open, fn)
	w.low[fn] = low
	w.reached = min(outside, low)
	s := w.found[fn]
	if low == at {
		w.reached = outside
		for _, f := range w.open[start:] {
			a.settled[f] = w.found[f]
			if obj := declared(f); obj != nil {
				a.keep(obj, w.found[f])
			}
			delete(w.low, f)
			delete(w.found, f)
			delete(w.used, f)
		}
		w.open = w.open[:start]
	}
	return s
}

// attempt analyses a body. A failure of the analysis itself says nothing of
// the code, so the body counts as one it does not follow.
func (a *Analysis) attempt(fn *ssa.Function) (s *Summary) {
	w, depth := a.walk, len(a.walk.stack)
	defer func() {
		if r := recover(); r != nil {
			a.failures = append(a.failures, fmt.Sprintf("%s: %v", fn, r))
			for _, f := range w.stack[depth:] {
				delete(w.place, f)
			}
			a.walk, w.stack = w, w.stack[:depth]
			s = givenUp(fn, "the analysis failed on "+fn.String())
		}
	}()
	return a.finish(fn, a.analyze(fn))
}

// same walks what fn calls again, and reports whether all of it is as it was
// when fn was last analysed.
func (a *Analysis) same(fn *ssa.Function) bool {
	for _, u := range slices.Clone(a.walk.used[fn]) {
		if a.settle(u.fn).size() != u.size {
			return false
		}
	}
	return true
}

// size adds up what is known of the functions of a group.
func (w *settling) size(start int) int {
	n := 0
	for _, f := range w.open[start:] {
		n += 1 + w.found[f].size()
	}
	return n
}

// finish applies what is known of a function whatever its body says.
func (a *Analysis) finish(fn *ssa.Function, s *Summary) *Summary {
	obj := declared(fn)
	if obj == nil {
		return s
	}
	if a.Reads != nil && a.Reads(obj) {
		s.spares(0)
		// What it writes to package state counts. An error of one of these
		// methods does not lead to what the method is called on.
		for i, r := range s.Results {
			if t := obj.Signature().Results().At(i).Type(); types.Identical(t, types.Universe.Lookup("error").Type()) {
				parts := setOf(surface(0), deeper(0))
				s.Results[i].is, s.Results[i].in = rest(r.is, parts), rest(r.in, parts)
			}
		}
	}
	if obj.Signature().Recv() != nil && writesOut(obj) {
		s.spares(1)
	}
	return s
}

// methodOf finds the method of a type a run names, and reports one it gets from a
// field it embeds. has is set where the type has one, though it may be that of
// an interface it embeds, which gives no fn.
func (a *Analysis) methodOf(t types.Type, run Run) (fn *types.Func, promoted, has bool) {
	var of *types.Package
	if run.pkg != "" {
		of = types.NewPackage(run.pkg, "")
	}
	obj, path, _ := types.LookupFieldOrMethod(t, true, of, run.Method)
	if fn, has = obj.(*types.Func); !has && parametric(t) {
		return nil, false, true // the type a call gives may have it
	}
	if has && run.takes != "" {
		if takes := signature(fn); takes != "" && takes != run.takes {
			return nil, false, false
		}
	}
	if !has || types.IsInterface(fn.Signature().Recv().Type()) {
		return nil, false, has
	}
	return fn, len(path) > 1, true
}
