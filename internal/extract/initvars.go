package extract

import (
	"cmp"
	"go/ast"
	"go/token"
	"go/types"
	"iter"
	"maps"
	"slices"
	"strings"
)

// Go initializes a package before any of its code runs: each package
// variable takes the value its initializer gives, in the order the type
// check finds (Info.InitOrder), which puts a variable after the ones its
// initializer reads. A package variable whose initializer calls a function
// of the package, as var defaultLog = New(), holds what that call gave.
//
// The model runs those initializers first in Setup's routine, which runs
// alone before any caller, as a prefix of Setup's own body: each needed
// variable lives in an object of its own (see sharedvars.go), at its zero
// value, until its initializer stores into it. Only the initializers of
// variables the scenario can reach run, and those their initializers
// read, so an initializer elsewhere in the package that the check cannot
// read does not stop a scenario that never reads its variable. The set is
// found before Setup is read, from the functions Setup and the callers can
// reach; a read of such a variable the search did not find is refused
// rather than read before its initializer ran.

// needsInit reports a package variable of the package whose first value is
// what a call of a function of the package gives, which the model reads by
// running its initializer before Setup. A variable of another package's
// type, which libraryValue reads, is not. One an init function names is,
// since init runs before any code too.
func (l *lowerer) needsInit(v *types.Var) bool {
	if !l.holdable(v) {
		return false
	}
	// Already selected, including for the side effects of an initializer.
	if l.inits[v] || len(l.initsWriting(v)) != 0 {
		return true
	}
	rhs := l.initializerOf(v)
	return rhs != nil && l.callsPackage(rhs)
}

// initializerOf gives the expression the package initializes v with, or
// nil for one declared with none.
func (l *lowerer) initializerOf(v *types.Var) ast.Expr {
	if in := l.home.initializers[v]; in != nil {
		return in.Rhs
	}
	return nil
}

// callsPackage reports an expression that calls a function or a method of
// the package.
func (l *lowerer) callsPackage(e ast.Expr) bool {
	for n := range ast.Preorder(e) {
		if call, ok := n.(*ast.CallExpr); ok {
			// An explicit instance, as identity[int](42), calls the function.
			if fn := l.functionOf(unindexed(call.Fun)); fn != nil && fn.Pkg() == l.home.Pkg {
				return true
			}
		}
	}
	return false
}

// A nested generic call may reach a different stub for each instance.
type initBody struct {
	node ast.Node
	sub  *substitution
	// view reads the names in node as its package does.
	view typeView
}

// findInits follows Setup and the actors, then any initializer or init
// function that can change what they read. Each new body may itself
// reach more variables. Field discovery uses the same work list.
func (l *lowerer) findInits(s Scenario) {
	bodies := make([]initBody, 1, 1+len(s.Actors))
	home := typeView{base: l.home.Info}
	bodies[0] = initBody{node: s.Setup, view: home}
	for _, a := range s.Actors {
		bodies = append(bodies, initBody{node: a.Func, view: home})
	}
	l.inits = make(map[*types.Var]bool)
	l.initRuns = make(map[ast.Node]bool)
	seen := map[ast.Node]bool{}
	var instances []functionInstance
	addIn := func(n ast.Node, view typeView) {
		if n != nil && !seen[n] {
			seen[n] = true
			bodies = append(bodies, initBody{node: n, view: view})
		}
	}
	add := func(n ast.Node) { addIn(n, home) }
	// follow adds what a call of fn runs: the stub that stands in for it,
	// where the scenario gives one, or else its body, for a function of
	// the package or a library body that can reach another stub.
	follow := func(fn *types.Func) {
		if stub := l.stubFor(fn); stub != nil {
			add(stub)
		} else if decl := l.home.decls[fn.Origin()]; decl != nil && fn.Pkg() == l.home.Pkg {
			add(decl)
		} else if b := l.discoveredBody(fn, nil); b != nil {
			addIn(b.decl, b.info)
		}
	}
	// reached holds the package variables of the package that code the
	// model runs reads, in the order found. A variable stays unchecked
	// until the model holds it or a selected initializer gives it.
	var reached []*types.Var
	checked := map[*types.Var]bool{}
	reach := func(v *types.Var) bool {
		if _, seen := checked[v]; !seen && v.Pkg() == l.home.Pkg && v.Parent() == l.home.Pkg.Scope() {
			checked[v] = false
			reached = append(reached, v)
			return true
		}
		return false
	}
	// run runs an initializer, and keeps every named result it gives that
	// the model can hold in an object: two results of one call, as in var
	// first, second = pair(), or a variable declared as another, as var
	// alias = owned, may hold one object, so what changes one changes what
	// the other reads.
	run := func(in *types.Initializer) {
		if in == nil || l.initRuns[in.Rhs] {
			return
		}
		l.initRuns[in.Rhs] = true
		add(in.Rhs)
		for _, v := range in.Lhs {
			if v.Name() == "_" {
				continue
			}
			if l.holdable(v) {
				l.inits[v] = true
				reach(v)
			} else {
				// Reconsider an otherwise unmodeled variable now that
				// it may share storage with a selected result.
				reached = append(reached, v)
			}
		}
	}
	// A reached variable may have no initializer of its own. It still
	// needs storage if another initializer or init function changes it.
	need := func(v *types.Var) {
		l.inits[v] = true
		run(l.home.initializers[v])
	}
	next := 0
	for {
		for next < len(bodies) {
			n, sub := bodies[next].node, bodies[next].sub
			restore := l.useTypes(bodies[next].view)
			next++
			ast.Inspect(n, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.Ident:
					switch obj := l.info.use(x).(type) {
					case *types.Var:
						// A stub for a function variable of another
						// package runs where code calls it.
						if fn := l.seamOf(obj); fn != nil {
							follow(fn)
						}
						if !reach(obj) {
							break
						}
						if l.needsInit(obj) {
							need(obj)
						}
						// A package variable that holds a function runs what
						// it is declared with, so what that reads is read.
						if k, _ := l.kindOf(obj.Type()); k == callable {
							add(l.initializerOf(obj))
						}
					case *types.Func:
						if sub != nil {
							obj = sub.method(obj)
						}
						l.noteSealedRead(x, obj)
						if generic(obj) && len(l.stubs) > 0 {
							target := l.functionInstance(x, obj)
							if sub != nil {
								for i, t := range target.args {
									target.args[i] = sub.of(t)
								}
							}
							if stub := l.stubs[l.stubKey(obj, target)]; stub != nil {
								add(stub)
								break
							}
							if unresolved(obj) {
								for _, key := range l.instanceStubs(obj) {
									add(l.stubs[key])
								}
							}
							// A nested call may select a different replacement for
							// each set of type arguments of the enclosing helper,
							// or of the type that declares the enclosing method.
							origin := obj.Origin().Signature()
							params := origin.TypeParams()
							if recv := origin.RecvTypeParams(); recv.Len() > 0 {
								params = recv
							}
							decl, view := l.home.decls[obj.Origin()], home
							if b := l.discoveredBody(obj, target.args); b != nil {
								decl, view = b.decl, b.info
							}
							if decl != nil && len(target.args) == params.Len() {
								if !slices.ContainsFunc(instances, target.same) {
									instances = append(instances, target)
									bodies = append(bodies, initBody{decl, newSubstitution(params, target.args), view})
								}
								break
							}
						}
						follow(obj)
					}
				case *ast.SelectorExpr:
					if sel := l.pkg.Info.Selections[x]; sel != nil {
						if fn, ok := sel.Obj().(*types.Func); ok {
							// The selected name is followed as an *ast.Ident.
							// A call on an interface runs the method of a
							// type of the package that implements it, as
							// dispatch does: its own body, not a stub.
							recv := sel.Recv()
							if sub != nil {
								recv = sub.of(recv)
							}
							if iface, ok := recv.Underlying().(*types.Interface); ok {
								for _, im := range l.implementers(iface, fn.Name()) {
									if im.decl != nil && l.includeReceiver(x.X, im) {
										add(im.decl)
									}
								}
								if parameterIn(recv) {
									for _, m := range l.dynamicMethods(fn) {
										// The check holds no instance of a generic
										// type in an interface.
										if m.Signature().RecvTypeParams().Len() == 0 {
											add(l.home.decls[m])
										}
									}
								}
							}
						}
					}
				}
				return true
			})
			restore()
		}
		// What initialization may change in a variable code reads, it
		// holds when Setup starts: an initializer, also one whose result
		// nothing reads, as var _ = register(), and an init function. One
		// that only reads it does not run for it. The set of initializers
		// left to consider can only shrink, so each variable needs one check.
		for i := 0; i < len(reached); i++ {
			v := reached[i]
			if checked[v] {
				continue
			}
			held := l.holdable(v)
			unmodeled := !held && !l.sharedVar(v)
			if unmodeled {
				if !l.initRuns[l.initializerOf(v)] {
					continue
				}
				// A closure can capture a shared result. A foreign value
				// can alias it too, but we cannot model writes to that value.
				k, _ := l.kindOf(v.Type())
				unmodeled = k != callable
			}
			checked[v] = true
			changed := false
			// A foreign result may share storage with a result the model
			// holds. Refuse each writer we could otherwise leave out.
			selectWriter := func(n ast.Node) bool {
				if unmodeled {
					l.refuse(n.Pos(), "initialization may change %s here, a variable of type %s that an initializer gives with a variable the scenario reads, and may share what it holds, which a scenario check does not follow", v.Name(), types.TypeString(v.Type(), l.qualify))
					return false
				}
				changed = true
				return true
			}
			for in := range l.valuesWriting(v, l.initRuns) {
				if selectWriter(in.Rhs) {
					run(in)
				}
			}
			for _, decl := range l.initsWriting(v) {
				if !l.initRuns[decl] && selectWriter(decl) {
					l.initRuns[decl] = true
					add(decl)
				}
			}
			if changed && held {
				need(v)
			}
		}
		if next == len(bodies) {
			l.findFieldCells(bodies)
			return
		}
	}
}

// inTest reports a position in a test file of the package.
func (l *lowerer) inTest(pos token.Pos) bool {
	return strings.HasSuffix(l.home.Fset.PositionFor(pos, false).Filename, "_test.go")
}

// holdable reports a package variable of the package that the model can
// keep in an object of its own, which initialization then sets: not one of
// another package's type, which libraryValue reads, nor a function, which
// runs what it is declared with.
func (l *lowerer) holdable(v *types.Var) bool {
	if v.Pkg() != l.home.Pkg || v.Parent() != l.home.Pkg.Scope() || l.libraryType(v.Type()) {
		return false
	}
	k, _ := l.kindOf(v.Type())
	return k != callable
}

// initialize writes, at the start of Setup's routine, the initializers of
// the package variables findInits found, in Go's order.
func (l *lowerer) initialize() {
	l.initializing = true
	defer func() { l.initializing = false }()
	for _, in := range l.home.Info.InitOrder {
		if !l.initRuns[in.Rhs] {
			continue
		}
		// Each initializer is read as a statement of its own.
		l.results, l.temps = nil, nil
		if !l.initializeOne(in) {
			return
		}
		l.settle(in.Rhs.End())
	}
	// Then the init functions that name a needed variable, in the order Go
	// runs them: by file, and in each file as written.
	for _, decl := range l.home.initDecls {
		if !l.initRuns[decl] {
			continue
		}
		fn, ok := l.info.def(decl.Name).(*types.Func)
		if !ok {
			continue
		}
		l.results, l.temps = nil, nil
		call := &ast.CallExpr{Fun: decl.Name, Lparen: decl.Body.Lbrace, Rparen: decl.Body.Lbrace}
		l.walk(call, fn, decl, nil, nil)
		l.settle(decl.Body.Rbrace)
	}
}

// Without stubs the same initialization graph serves every scenario
// of the package. Index it by the variables that each source may change.
type initSources struct {
	values    []*types.Initializer
	functions []*ast.FuncDecl
}

func (pkg Package) indexWriters() map[*types.Var]initSources {
	l := newLowerer(pkg, nil)
	l.receivers = &receiverSet{makers: make(map[string]bool), boxed: make(map[string]types.Type)}
	q := initSearch{l: l, index: make(map[*types.Var]initSources)}
	for _, in := range pkg.Info.InitOrder {
		if _, literal := in.Rhs.(*ast.BasicLit); !literal && !l.inTest(in.Rhs.Pos()) {
			clear(q.seen)
			q.value = in
			ast.Walk(&q, in.Rhs)
		}
	}
	q.value = nil
	for _, decl := range pkg.initDecls {
		clear(q.seen)
		q.function = decl
		ast.Walk(&q, decl.Body)
	}
	return q.index
}

// An initializer selected for execution resolves generic stubs at the
// actual call. Searching its unspecialized body can falsely reject them.
func (l *lowerer) valuesWriting(v *types.Var, selected map[ast.Node]bool) iter.Seq[*types.Initializer] {
	return func(yield func(*types.Initializer) bool) {
		sources := l.home.Info.InitOrder
		if len(sources) > 0 && len(l.stubs) == 0 {
			sources = l.home.writers()[v].values
		}
		for _, in := range sources {
			if selected[in.Rhs] {
				continue
			}
			if len(l.stubs) > 0 && (l.inTest(in.Rhs.Pos()) || !l.mayChange(in.Rhs, v)) {
				continue
			}
			if !yield(in) {
				return
			}
		}
	}
}

// initsWriting gives the init functions that may change v. Both needsInit
// and the search for which functions to run ask about the same variable.
func (l *lowerer) initsWriting(v *types.Var) []*ast.FuncDecl {
	if len(l.home.initDecls) == 0 {
		return nil
	}
	if len(l.stubs) == 0 {
		return l.home.writers()[v].functions
	}
	if writers, ok := l.initWriters[v]; ok {
		return writers
	}
	var writers []*ast.FuncDecl
	for _, decl := range l.home.initDecls {
		if l.mayChange(decl.Body, v) {
			writers = append(writers, decl)
		}
	}
	if l.initWriters == nil {
		l.initWriters = make(map[*types.Var][]*ast.FuncDecl)
	}
	l.initWriters[v] = writers
	return writers
}

// A copy of a reference can change what v points to. An ordinary value
// or a fixed error sentinel needs a write to v itself, even from a stub.
func (l *lowerer) mayChange(body ast.Node, v *types.Var) bool {
	q := &initSearch{l: l, v: v}
	if !holdsNoReference(v.Type(), map[types.Type]bool{}) {
		ast.Walk(q, body)
		if !q.found || !isError(v.Type()) || !l.fixedError(v) {
			return q.found
		}
		clear(q.seen)
	}
	q.writesOnly, q.found = true, false
	ast.Walk(q, body)
	return q.found
}

type initSearch struct {
	index             map[*types.Var]initSources
	value             *types.Initializer
	function          *ast.FuncDecl
	l                 *lowerer
	v                 *types.Var
	writesOnly, found bool
	seen              map[*ast.BlockStmt]bool
}

func (q *initSearch) record(obj types.Object, write bool) {
	if q.v != nil {
		if obj == q.v && write == q.writesOnly {
			q.found = true
		}
		return
	}
	v, ok := obj.(*types.Var)
	if !ok || v.Pkg() == nil || v.Parent() != v.Pkg().Scope() {
		return
	}
	if !write && (holdsNoReference(v.Type(), map[types.Type]bool{}) || isError(v.Type()) && q.l.fixedError(v)) {
		return
	}
	w := q.index[v]
	if q.value != nil {
		if n := len(w.values); n == 0 || w.values[n-1] != q.value {
			w.values = append(w.values, q.value)
		}
	} else if n := len(w.functions); n == 0 || w.functions[n-1] != q.function {
		w.functions = append(w.functions, q.function)
	}
	q.index[v] = w
}

// Follow names, including callbacks, even without a direct call. A slice,
// a pointer receiver or an address can expose the storage to a write.
func (q *initSearch) Visit(n ast.Node) ast.Visitor {
	// A reference search still resolves sibling names for stub diagnostics.
	if n == nil || q.found && q.writesOnly {
		return nil
	}
	l := q.l
	switch x := n.(type) {
	case *ast.Ident:
		obj := l.info.use(x)
		q.record(obj, false)
		q.follow(x, obj)
	case *ast.SliceExpr:
		if !isString(l.info.TypeOf(x.X)) {
			q.record(l.info.use(root(x.X)), true)
		}
	case *ast.SelectorExpr:
		if sel := l.pkg.Info.Selections[x]; sel != nil && sel.Kind() == types.MethodVal {
			if _, ptr := receiverOf(sel.Obj().(*types.Func).Signature().Recv()); ptr {
				q.record(l.info.use(root(x.X)), true)
			}
		}
	default:
		for _, target := range mutationTargets(n) {
			q.record(l.info.use(root(target)), true)
		}
	}
	if q.found {
		return nil
	}
	return q
}

// Visit a body once even when recursive calls or several interface
// implementations reach it. Different stubs of one generic function
// have distinct bodies.
func (q *initSearch) walk(body *ast.BlockStmt) {
	if body == nil || q.found || q.seen[body] {
		return
	}
	if q.seen == nil {
		q.seen = make(map[*ast.BlockStmt]bool)
	}
	q.seen[body] = true
	ast.Walk(q, body)
}

// dynamicMethods lists the methods of the package that a call of the
// interface method fn may run: those of the types with a method of each name
// that the interface declaring fn has. The call may be on an interface that
// embeds that one and has more. A library can hold a value of a type of the
// package that does not have the rest, as io.NopCloser does.
//
// It finds more than implementers does. That leaves out generic types, types
// a function declares and structs with no name, finds none for an interface
// that names a type parameter, as in generic code read without the types of a
// call, and does not look behind an interface that a type embeds.
func (l *lowerer) dynamicMethods(fn *types.Func) []*types.Func {
	if found, ok := l.dynamic[fn]; ok {
		return found
	}
	if l.dynamic == nil {
		l.dynamic = map[*types.Func][]*types.Func{}
	}
	found, seen := map[*types.Func]bool{}, map[*types.Func]bool{}
	var follow func(fn *types.Func)
	follow = func(fn *types.Func) {
		iface, ok := fn.Signature().Recv().Type().Underlying().(*types.Interface)
		if !ok || seen[fn] {
			return
		}
		seen[fn] = true
		for _, t := range l.methodTypes() {
			// A pointer to a type has the methods of both.
			method := func(m *types.Func) *types.Func {
				obj, _, _ := types.LookupFieldOrMethod(types.NewPointer(t), false, m.Pkg(), m.Name())
				if own, ok := obj.(*types.Func); ok && fits(own.Signature(), m.Signature()) {
					return own
				}
				return nil
			}
			own := method(fn)
			for m := range iface.Methods() {
				if method(m) == nil {
					own = nil
				}
			}
			if own == nil {
				continue
			}
			if types.IsInterface(own.Signature().Recv().Type()) {
				// The type has the method by embedding an interface.
				follow(own)
			} else if decl := l.home.decls[own.Origin()]; decl != nil && decl.Body != nil {
				found[own.Origin()] = true
			}
		}
	}
	follow(fn)
	l.dynamic[fn] = slices.SortedFunc(maps.Keys(found), func(a, b *types.Func) int { return cmp.Compare(a.Pos(), b.Pos()) })
	return l.dynamic[fn]
}

// fits reports whether a may be b, for signatures that may name type
// parameters.
func fits(a, b *types.Signature) bool {
	same := func(a, b *types.Tuple) bool {
		if a.Len() != b.Len() {
			return false
		}
		for i := range a.Len() {
			x, y := a.At(i).Type(), b.At(i).Type()
			if !types.Identical(x, y) && !parameterIn(x) && !parameterIn(y) {
				return false
			}
		}
		return true
	}
	return a.Variadic() == b.Variadic() && same(a.Params(), b.Params()) && same(a.Results(), b.Results())
}

// methodTypes lists the types the package writes that can have methods: the
// defined ones, also in a function, and structs with no name, which have
// those of what they embed.
func (l *lowerer) methodTypes() []types.Type {
	if l.withMethods != nil {
		return l.withMethods
	}
	for _, obj := range l.home.Info.Defs {
		if tn, ok := obj.(*types.TypeName); ok && !tn.IsAlias() && !types.IsInterface(tn.Type()) {
			l.withMethods = append(l.withMethods, tn.Type())
		}
	}
	for e, tv := range l.home.Info.Types {
		if _, ok := e.(*ast.StructType); ok && types.NewMethodSet(types.NewPointer(tv.Type)).Len() > 0 {
			l.withMethods = append(l.withMethods, tv.Type)
		}
	}
	return l.withMethods
}

// Each target runs its stub or its body. An interface method can also
// reach any implementation in this package.
func (q *initSearch) follow(id *ast.Ident, obj types.Object) {
	l := q.l
	f, _ := obj.(*types.Func)
	if v, isVar := obj.(*types.Var); isVar {
		// A function variable of another package that a stub stands in for.
		f = l.seamOf(v)
	}
	if f == nil {
		return
	}
	var stub ast.Node
	if unresolved(f) {
		// This reads generic code without the types of a call, so the stub
		// of any instance may run here, and the method itself too.
		for _, name := range l.instanceStubs(f) {
			_, _, body := l.signature(l.stubs[name])
			q.walk(body)
		}
	} else if len(l.stubs) > 0 {
		target := l.functionInstance(id, f)
		stub = l.stubs[l.stubKey(f, target)]
		// Even a bare stub could hide a more specific replacement's writes.
		if l.hasInstanceStub(f) && (stub == nil || len(target.args) == 0 || slices.ContainsFunc(target.args, parameterIn)) {
			l.refuse(id.Pos(), "package initialization reaches %s but the check cannot resolve its instance stub: give the call concrete type arguments and a matching stub", l.calleeName(f))
			return
		}
	}
	called := f
	f = f.Origin()
	if stub != nil {
		_, _, body := l.signature(stub)
		q.walk(body)
	} else if d := l.home.decls[f]; d != nil && f.Pkg() == l.home.Pkg {
		q.walk(d.Body)
	}
	if recv := called.Signature().Recv(); recv != nil {
		if types.IsInterface(recv.Type()) {
			for _, m := range l.dynamicMethods(called) {
				q.walk(l.home.decls[m].Body)
			}
		}
	}
}

// initializeOne writes one initializer, and reports false where it was
// refused.
func (l *lowerer) initializeOne(in *types.Initializer) bool {
	places := make([]place, len(in.Lhs))
	want := make([]types.Type, len(in.Lhs))
	for i, v := range in.Lhs {
		// A value given to _, as in var a, _ = f(), or to a variable the
		// scenario does not read, is kept by nothing.
		if v.Name() == "_" || !l.inits[v] {
			continue
		}
		id := &ast.Ident{NamePos: in.Rhs.Pos(), Name: v.Name()}
		p, ok := l.sharedPlace(id, v)
		if !ok {
			return false
		}
		places[i], want[i] = p, v.Type()
	}
	if !l.ready(in.Rhs.Pos(), []ast.Expr{in.Rhs}, nil) {
		return false
	}
	values, ok := l.values(in.Rhs.Pos(), []ast.Expr{in.Rhs}, want)
	if !ok {
		return false
	}
	var clauses []string
	for i, p := range places {
		if want[i] != nil {
			clauses = append(clauses, p.store(values[i])...)
		}
	}
	l.update(in.Rhs.Pos(), clauses...)
	return true
}
