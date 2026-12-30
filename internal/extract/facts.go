package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strings"
	"sync"

	"go.kenn.io/go2tla/internal/process"
)

// Facts indexes one type check. Each scenario selects different actors,
// stubs and initializers, but all of them see the same declarations and
// uses. Independent scans run once on demand, even for concurrent callers.
type Facts struct {
	bind sync.Once
	// baseInfo identifies the type check these facts belong to.
	baseInfo *types.Info

	// Declarations and Go's initialization order do not depend on
	// which actors and stubs a scenario selects.
	decls        map[*types.Func]*ast.FuncDecl
	initDecls    []*ast.FuncDecl
	initializers map[*types.Var]*types.Initializer
	structNames  map[string]string

	escapes *escapeFacts
	foreign foreignFacts

	writers   func() map[*types.Var]initSources
	assigned  func() map[*types.Var]token.Pos
	other     func() (uses, boxed map[*types.Var]token.Pos)
	dropped   func() map[*ast.CallExpr]*ast.AssignStmt
	sets      func() *setIndex
	afterFunc func() bool
	// memory is what the package reads and writes, without and with library
	// source followed (see observed.go), and addressTaken the types it takes
	// the address of a value of (see effects.go).
	memory       [2]func() *memoryUse
	addressTaken func() map[*types.TypeName]bool
	carries      func() bool
}

// Never reuse facts from a different type check.
func (pkg Package) indexed() Package {
	if pkg.Facts == nil {
		pkg.Facts = &Facts{}
	}
	pkg.bind.Do(pkg.index)
	if pkg.baseInfo != pkg.Info {
		pkg.Facts = nil
		return pkg.indexed()
	}
	return pkg
}

func (pkg Package) index() {
	f := pkg.Facts
	f.escapes = escapes(pkg)
	f.memory = [2]func() *memoryUse{
		sync.OnceValue(func() *memoryUse { return pkg.memoryUse(false) }),
		sync.OnceValue(func() *memoryUse { return pkg.memoryUse(true) }),
	}
	f.addressTaken = sync.OnceValue(pkg.addressTypes)
	f.carries = sync.OnceValue(pkg.carriesValues)
	f.decls = make(map[*types.Func]*ast.FuncDecl)
	f.structNames = make(map[string]string)
	// A contract can use an alias of a defined struct, but an alias
	// of an anonymous struct names no object type.
	if pkg.Pkg != nil {
		scope := pkg.Pkg.Scope()
		for _, name := range scope.Names() {
			tn, ok := scope.Lookup(name).(*types.TypeName)
			if !ok {
				continue
			}
			t, ok := types.Unalias(tn.Type()).(*types.Named)
			if ok && t.TypeParams().Len() == 0 && t.TypeArgs().Len() == 0 && structValue(t) {
				f.structNames[name] = typeName(pkg.Pkg, t)
			}
		}
	}
	if len(pkg.Info.InitOrder) != 0 {
		f.initializers = make(map[*types.Var]*types.Initializer, len(pkg.Info.InitOrder))
		for _, in := range pkg.Info.InitOrder {
			for _, v := range in.Lhs {
				f.initializers[v] = in
			}
		}
	}
	// init functions run in file name order, then declaration order.
	files := pkg.Files
	byName := func(a, b *ast.File) int {
		return strings.Compare(pkg.Fset.Position(a.Pos()).Filename, pkg.Fset.Position(b.Pos()).Filename)
	}
	if !slices.IsSortedFunc(files, byName) {
		files = slices.Clone(files)
		slices.SortStableFunc(files, byName)
	}
	for _, file := range files {
		for _, d := range file.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok {
				continue
			}
			if obj, ok := pkg.Info.Defs[fn.Name].(*types.Func); ok {
				f.decls[obj] = fn
			}
			if fn.Recv == nil && fn.Name.Name == "init" && fn.Body != nil && !pkg.testFile(file) {
				f.initDecls = append(f.initDecls, fn)
			}
		}
	}
	f.writers = sync.OnceValue(pkg.indexWriters)
	f.assigned = sync.OnceValue(pkg.assignments)
	f.other = sync.OnceValues(pkg.otherUses)
	f.dropped = sync.OnceValue(pkg.drops)
	f.sets = sync.OnceValue(pkg.buildSetIndex)
	f.afterFunc = sync.OnceValue(pkg.makesAfterFunc)
	f.baseInfo = pkg.Info
}

// assignedAt gives where the package assigns to a package variable, or
// takes its address, or token.NoPos where it does neither.
func (l *lowerer) assignedAt(v *types.Var) token.Pos {
	return l.pkg.assigned()[v]
}

// mutationTargets includes taking an address and excludes new variables.
// Info.Uses distinguishes existing names on the left of a short declaration.
func mutationTargets(n ast.Node) []ast.Expr {
	switch x := n.(type) {
	case *ast.AssignStmt, *ast.IncDecStmt:
		return process.Targets(x)
	case *ast.RangeStmt:
		if x.Tok == token.ASSIGN {
			return process.Targets(x)
		}
	case *ast.UnaryExpr:
		if x.Op == token.AND {
			return []ast.Expr{x.X}
		}
	}
	return nil
}

// modified reports a direct assignment or an escape of the variable's
// address. Writing through a pointer does not replace the pointer itself.
func (info typeView) modified(body ast.Node, v *types.Var) bool {
	for n := range ast.Preorder(body) {
		for _, target := range mutationTargets(n) {
			if id, ok := ast.Unparen(target).(*ast.Ident); ok && info.use(id) == v {
				return true
			}
		}
	}
	return false
}

// assignments finds, for each variable the package assigns to or takes
// the address of, the first place it does, in the order of the files. A
// test that replaces a seam does not change the package's code; a scenario
// gives the seam another function with a stub.
func (pkg Package) assignments() map[*types.Var]token.Pos {
	at := map[*types.Var]token.Pos{}
	for _, f := range pkg.Files {
		if pkg.testFile(f) {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			// A repeated target keeps the value of its last store.
			for _, t := range slices.Backward(mutationTargets(n)) {
				if id := root(t); id != nil {
					if v, ok := pkg.Info.Uses[id].(*types.Var); ok && !at[v].IsValid() {
						at[v] = id.Pos()
					}
				}
			}
			return true
		})
	}
	return at
}

// usedOtherwise gives where the package uses v other than by range, an
// index read or len, or NoPos.
func (l *lowerer) usedOtherwise(v *types.Var) token.Pos {
	uses, boxed := l.pkg.other()
	// A literal table shares its array during the scenario, but it must
	// not hide writes before Setup. Test this outside the package cache:
	// which helpers initialization reaches depends on the scenario's stubs.
	if at := boxed[v]; at.IsValid() {
		if len(l.initsWriting(v)) > 0 {
			return at
		}
		for range l.valuesWriting(v, nil) {
			return at
		}
	}
	return uses[v]
}

type argumentSite struct {
	arg   *ast.Ident
	param *types.Var
}

// forwarded records arguments we can follow into another function of the package.
func (pkg Package) forwarded(sites []argumentSite, call *ast.CallExpr) []argumentSite {
	obj, _ := callTarget(pkg.Info, call.Fun)
	callee, _ := obj.(*types.Func)
	if callee == nil || callee.Pkg() != pkg.Pkg || !pkg.hasBody(callee) {
		return sites
	}
	sig := callee.Origin().Signature()
	params := sig.Params()
	for i, arg := range call.Args {
		if i >= params.Len() || i == params.Len()-1 && sig.Variadic() && !call.Ellipsis.IsValid() {
			break
		}
		if id, ok := ast.Unparen(arg).(*ast.Ident); ok {
			sites = append(sites, argumentSite{id, params.At(i)})
		}
	}
	return sites
}

// otherUses finds, for each variable, the first place outside the tests
// that the package uses it other than by range, an index read, len, or a
// library call that only reads it. It records package slices passed as
// one ...any argument separately for the initialization check.
func (pkg Package) otherUses() (map[*types.Var]token.Pos, map[*types.Var]token.Pos) {
	boxed := map[*types.Var]token.Pos{}
	allowed := map[*ast.Ident]bool{}
	var sites []argumentSite
	for _, f := range pkg.Files {
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.RangeStmt:
				over := x.X
				if s, ok := backwardOf(typeView{base: pkg.Info}, over); ok {
					// A range over slices.Backward(s) is a range over s.
					over = s
				}
				if id, ok := ast.Unparen(over).(*ast.Ident); ok {
					allowed[id] = true
				}
			case *ast.SelectorExpr:
				// A method called on an element may change it in place.
				if sel := pkg.Info.Selections[x]; sel != nil && sel.Kind() == types.MethodVal {
					if ix, ok := ast.Unparen(x.X).(*ast.IndexExpr); ok {
						if id, ok := ast.Unparen(ix.X).(*ast.Ident); ok {
							allowed[id] = false
							// Only forwarded arguments can still qualify inside this index.
							for n := range ast.Preorder(ix.Index) {
								if c, ok := n.(*ast.CallExpr); ok {
									sites = pkg.forwarded(sites, c)
								}
							}
							return false
						}
					}
				}
			case *ast.IndexExpr:
				if id, ok := ast.Unparen(x.X).(*ast.Ident); ok {
					if _, set := allowed[id]; !set {
						allowed[id] = true
					}
				}
			case *ast.CallExpr:
				sites = pkg.forwarded(sites, x)
				if fun, ok := ast.Unparen(x.Fun).(*ast.Ident); ok && fun.Name == "len" && len(x.Args) == 1 {
					if id, ok := ast.Unparen(x.Args[0]).(*ast.Ident); ok {
						allowed[id] = true
					}
				}
				// Passing a package slice as one variadic interface
				// argument boxes the slice header. Its array stays in the
				// heap, so a write by the called method reaches the table.
				// A local may be a map entry, whose uses are stricter.
				if sig := callableSig(pkg.Info.TypeOf(x.Fun)); sig != nil && sig.Variadic() && !x.Ellipsis.IsValid() && !pkg.testFile(f) {
					for i, arg := range x.Args {
						id, _ := ast.Unparen(arg).(*ast.Ident)
						v, _ := pkg.Info.Uses[id].(*types.Var)
						if v == nil || v.Parent() != pkg.Pkg.Scope() || i < sig.Params().Len()-1 {
							continue
						}
						if _, slice := v.Type().Underlying().(*types.Slice); slice && types.Identical(paramType(sig, i), types.Universe.Lookup("any").Type()) {
							if !boxed[v].IsValid() {
								boxed[v] = id.Pos()
							}
							allowed[id] = true
						}
					}
				}
				// slices.Contains(table, x) and the like only read it.
				if readsOnly(pkg.Info, x) && !x.Ellipsis.IsValid() {
					for _, arg := range x.Args {
						if id, ok := ast.Unparen(arg).(*ast.Ident); ok {
							allowed[id] = true
						}
					}
				}
			}
			return true
		})
	}
	passedReadOnly(pkg, sites, allowed, pkg.assigned())
	at := map[*types.Var]token.Pos{}
	for id, obj := range pkg.Info.Uses {
		v, ok := obj.(*types.Var)
		if !ok || allowed[id] {
			continue
		}
		if first, ok := at[v]; ok && first < id.Pos() {
			continue
		}
		if strings.HasSuffix(pkg.Fset.Position(id.Pos()).Filename, "_test.go") {
			continue
		}
		at[v] = id.Pos()
	}
	return at, boxed
}

// passedReadOnly allows a name passed to a function of the package whose
// parameter is only ranged over, indexed or given to len, there and in the
// functions of the package it passes the parameter to, and that the
// function never assigns: validateEnum(name, value, validLogLevels).
func passedReadOnly(pkg Package, sites []argumentSite, allowed map[*ast.Ident]bool, assigned map[*types.Var]token.Pos) {
	if len(sites) == 0 {
		return
	}
	// Count the uses still to be proved read-only. Each newly allowed
	// argument can make the parameter it names safe to pass in turn.
	pending := map[*types.Var]int{}
	for id, obj := range pkg.Info.Uses {
		if v, ok := obj.(*types.Var); ok && !allowed[id] {
			pending[v]++
		}
	}
	for changed := true; changed; {
		changed = false
		for _, s := range sites {
			if _, set := allowed[s.arg]; !set && !assigned[s.param].IsValid() && pending[s.param] == 0 {
				allowed[s.arg] = true
				if v, ok := pkg.Info.Uses[s.arg].(*types.Var); ok {
					pending[v]--
				}
				changed = true
			}
		}
	}
}

// testFile reports a _test.go file of the package.
func (pkg Package) testFile(f *ast.File) bool {
	return strings.HasSuffix(pkg.Fset.Position(f.Pos()).Filename, "_test.go")
}

// discards reports whether Go drops the nth result of a call: the call is
// a statement of its own, deferred or started with go, or the result is
// assigned to _.
func (l *lowerer) discards(call *ast.CallExpr, n int) bool {
	assign, ok := l.pkg.dropped()[call]
	return ok && (assign == nil || n < len(assign.Lhs) && isBlank(assign.Lhs[n]))
}

// drops indexes only calls with discarded results. A nil assignment
// means all results are discarded, otherwise the blanks say which ones.
func (pkg Package) drops() map[*ast.CallExpr]*ast.AssignStmt {
	dropped := map[*ast.CallExpr]*ast.AssignStmt{}
	for _, f := range pkg.Files {
		ast.Inspect(f, func(node ast.Node) bool {
			switch s := node.(type) {
			case *ast.ExprStmt:
				if c, ok := ast.Unparen(s.X).(*ast.CallExpr); ok {
					dropped[c] = nil
				}
			case *ast.DeferStmt:
				dropped[s.Call] = nil
			case *ast.GoStmt:
				dropped[s.Call] = nil
			case *ast.AssignStmt:
				if c, ok := singleCall(s.Rhs); ok && slices.ContainsFunc(s.Lhs, isBlank) {
					dropped[c] = s
				}
			}
			return true
		})
	}
	return dropped
}
