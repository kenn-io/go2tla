package extract

import (
	"cmp"
	"go/ast"
	"go/build"
	"go/token"
	"go/types"
	"path/filepath"
	"slices"

	"go.kenn.io/go2tla/internal/process"
)

// A call outside the package may run a function it is given any number of
// times before it returns, and none after: backoff.Retry runs its function
// until it succeeds, and a function of another package of the module
// may call a callback for each row it cannot read. Where that function
// touches nothing the scenario shares, as a callback that only logs what
// it is given, its runs change nothing the check can see, however many
// there are: the call reads as a call outside the package that is given
// it. A function that may change what the scenario holds is refused.

// runsAny are the functions of libraries that run the function they are
// given at the index named only while they run, any number of times.
var runsAny = map[string]int{
	"github.com/cenkalti/backoff/v7.Retry": 1,
	"strings.ContainsFunc":                 1,
	"strings.IndexFunc":                    1,
	"strings.LastIndexFunc":                1,
}

// callsAny lowers a call of a function that runs the function it is given
// only while it runs, where that function touches nothing the scenario
// shares, and reports whether it was one: a function runsAny names, or a
// function of another package of the module whose source calls the
// parameter only while it runs.
func (l *lowerer) callsAny(call *ast.CallExpr, fn *types.Func) bool {
	index, ok := runsAny[writerKey(fn)]
	if !ok {
		index, ok = l.callsDuring(fn)
	}
	if !ok || index >= len(call.Args) {
		return false
	}
	f := call.Args[index]
	if _, ok := l.info.TypeOf(f).Underlying().(*types.Signature); !ok || l.info.value(f).IsNil() {
		return false
	}
	if !l.harmless(f) && !l.runePredicate(f) {
		// A literal that reaches nothing outside itself calls no method
		// of an interface a type of the package implements, so what the
		// call hands it runs no code the check reads.
		return l.selfContained(f) && l.asOutside(call, fn, map[int]bool{index: true}, nil)
	}
	// An error or another interface the call is given, at any depth, may
	// reach the function as its error, and logging it runs its Error
	// method.
	sig := l.calledSig(call, fn)
	params := sig.Params()
	for i, arg := range call.Args {
		if i == index || l.info.value(arg).IsNil() {
			continue
		}
		t := l.info.TypeOf(arg)
		switch {
		case sig.Variadic() && i >= params.Len()-1 && !call.Ellipsis.IsValid():
			// One of several values a ...T parameter takes is a T.
			t = params.At(params.Len() - 1).Type().(*types.Slice).Elem()
		case i < params.Len():
			t = params.At(i).Type()
		}
		if mayHoldInterface(t) {
			return false
		}
	}
	return l.asOutside(call, fn, map[int]bool{index: true}, nil)
}

// selfContained reports a function literal, given directly, that reaches
// nothing outside itself (see containment.selfContained): however many
// times the call runs it, it changes nothing the scenario holds, and what
// it gives back goes to the call, whose results the check makes up.
func (l *lowerer) selfContained(f ast.Expr) bool {
	lit, ok := ast.Unparen(f).(*ast.FuncLit)
	if !ok {
		return false
	}
	// A call the scenario gives a stub for runs the stub, which the check
	// does not run where it does not run the literal.
	stubbed := false
	ast.Inspect(lit.Body, func(n ast.Node) bool {
		if call, isCall := n.(*ast.CallExpr); isCall {
			// cmp.Compare[rune](r, 0) names cmp.Compare.
			if fn := l.functionOf(unindexed(call.Fun)); fn != nil && l.callStub(call, fn) != nil {
				stubbed = true
			}
		}
		return !stubbed
	})
	return !stubbed && containment{info: l.info, home: l.pkg.Pkg, inModule: l.inModule}.selfContained(lit.Type, lit.Body, lit.Pos(), lit.End())
}

// harmless reports a function literal, given directly, that only logs:
// each statement of its body is
//
//	if logger != nil {
//		logger.Warn("...", "id", id, "err", err)
//	}
//
// on a logger the literal captures, a *slog.Logger or a *log.Logger, whose
// arguments are constants and the literal's own parameters of a boolean,
// integer, string or error type. Nothing in it can change what the
// scenario holds, stop the program or wait, however many times it runs.
func (l *lowerer) harmless(f ast.Expr) bool {
	lit, ok := ast.Unparen(f).(*ast.FuncLit)
	if !ok || len(lit.Body.List) == 0 {
		return false
	}
	for _, stmt := range lit.Body.List {
		guard, ok := stmt.(*ast.IfStmt)
		if !ok || guard.Init != nil || guard.Else != nil || len(guard.Body.List) == 0 {
			return false
		}
		cond, ok := ast.Unparen(guard.Cond).(*ast.BinaryExpr)
		if !ok || cond.Op != token.NEQ || !l.info.value(cond.Y).IsNil() {
			return false
		}
		logger, ok := ast.Unparen(cond.X).(*ast.Ident)
		if !ok || !isLogger(l.info.TypeOf(logger)) {
			return false
		}
		obj := l.info.use(logger)
		if obj == nil || (lit.Pos() <= obj.Pos() && obj.Pos() < lit.End()) || !l.stable(obj) {
			return false
		}
		for _, inner := range guard.Body.List {
			if !l.onlyLogs(lit, obj, inner) {
				return false
			}
		}
	}
	return true
}

// isLogger reports a *slog.Logger or a *log.Logger.
func isLogger(t types.Type) bool {
	path, name := pointerName(t)
	return name == "Logger" && (path == "log/slog" || path == "log")
}

// logMethods are the methods of a logger that write a record and return.
var logMethods = map[string]bool{
	"Debug": true, "Info": true, "Warn": true, "Error": true,
	"Print": true, "Printf": true, "Println": true,
}

// onlyLogs reports a statement that calls a method of logMethods on the
// captured logger obj, given only constants and lit's own parameters of a
// boolean, integer, string or error type.
func (l *lowerer) onlyLogs(lit *ast.FuncLit, obj types.Object, stmt ast.Stmt) bool {
	expr, ok := stmt.(*ast.ExprStmt)
	if !ok {
		return false
	}
	call, ok := expr.X.(*ast.CallExpr)
	if !ok {
		return false
	}
	fun, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok || !logMethods[fun.Sel.Name] {
		return false
	}
	if on, ok := ast.Unparen(fun.X).(*ast.Ident); !ok || l.info.use(on) != obj {
		return false
	}
	// A logger formats what it is given, which runs its String or Error
	// method: only values of the basic types, which have none, and the
	// parameters' errors, which come from the call.
	for _, arg := range call.Args {
		if tv := l.info.value(arg); tv.Value != nil {
			if _, basic := tv.Type.(*types.Basic); !basic {
				return false
			}
			continue
		}
		id, ok := ast.Unparen(arg).(*ast.Ident)
		if !ok {
			return false
		}
		v, ok := l.info.use(id).(*types.Var)
		if !ok || v.Pos() < lit.Type.Params.Pos() || v.Pos() >= lit.Type.Params.End() {
			return false
		}
		if _, basic := v.Type().(*types.Basic); !basic && !isError(v.Type()) {
			return false
		}
	}
	return true
}

// mayHoldInterface reports a type that is, or holds at any depth, an
// interface other than a context: a struct's field, a pointer's, a
// slice's, an array's, a map's or a channel's element.
func mayHoldInterface(t types.Type) bool {
	return anyReachable(t, nil, func(t types.Type) bool {
		return types.IsInterface(t) && !isContext(t)
	})
}

// stable reports a variable of a function that nothing assigns after it
// is declared, and whose address nothing takes: its value is the same
// where the literal checks it for nil and where it calls it.
func (l *lowerer) stable(obj types.Object) bool {
	v, ok := obj.(*types.Var)
	if !ok || v.IsField() || v.Parent() == nil || v.Parent() == l.pkg.Pkg.Scope() {
		return false
	}
	f := fileOf(l.pkg.Files, v.Pos())
	return f == nil || !l.info.modified(f, v)
}

// callsDuring finds, for a function or method of another package of the
// module, the parameter of a function type that its source calls only
// while it runs: called directly, compared with nil, given a function
// literal of its own, or passed on to a function of that package that does
// the same. A parameter it keeps, starts a goroutine with, or uses in a
// function literal may run after the call returns. It reports false where
// none is, or where the source cannot be read.
func (l *lowerer) callsDuring(fn *types.Func) (int, bool) {
	if fn.Pkg() == nil || fn.Pkg() == l.pkg.Pkg || !l.inModule(fn.Pkg().Path()) || l.stubFor(fn) != nil {
		return 0, false
	}
	if recv := fn.Signature().Recv(); recv != nil && types.IsInterface(recv.Type()) {
		return 0, false
	}
	// Only a single callback parameter can be accounted for. Check the
	// signature before reading any source from disk.
	index := -1
	params := fn.Signature().Params()
	for i := range params.Len() {
		if _, callback := params.At(i).Type().Underlying().(*types.Signature); callback {
			if index >= 0 {
				return 0, false
			}
			index = i
		}
	}
	if index < 0 {
		return 0, false
	}
	at := l.pkg.importedPosition(fn.Pos())
	files, decl := l.sourceOf(fn, at)
	if decl == nil || !sameSourceLine(at, l.source.fset.Position(decl.Name.Pos())) ||
		!callsOnlyDuring(files, decl, index, make([]during, 0, maxCallbackDepth)) {
		return 0, false
	}
	return index, true
}

// sourceOf finds fn's unique declaration among this build's package files.
func (l *lowerer) sourceOf(fn *types.Func, at token.Position) ([]*ast.File, *ast.FuncDecl) {
	if at.Filename == "" {
		return nil, nil
	}
	files := l.source.readDir(sourceQuery{dir: filepath.Dir(at.Filename), pkg: fn.Pkg().Name(), build: cmp.Or(l.pkg.Build, &build.Default)})
	return files, findDecl(files, fn.Name(), funcReceiverName(fn))
}

// funcReceiverName names the type fn is a method of, or gives "".
func funcReceiverName(fn *types.Func) string {
	recv := fn.Signature().Recv()
	if recv == nil {
		return ""
	}
	if n := namedOf(recv.Type()); n != nil {
		return n.Obj().Name()
	}
	return ""
}

// findDecl finds the one declaration of a function or a method of the
// named receiver type among files, or nil where there is none or more than
// one. An empty recv finds a function.
func findDecl(files []*ast.File, name, recv string) *ast.FuncDecl {
	var found *ast.FuncDecl
	for _, fd := range declarations(files, name, recv) {
		if fd.Body == nil {
			continue
		}
		if found != nil {
			return nil
		}
		found = fd
	}
	return found
}

const maxCallbackDepth = 5

// during is a parameter of a function callsOnlyDuring is reading.
type during struct {
	decl  *ast.FuncDecl
	index int
}

// callsOnlyDuring reports, by the syntax of decl alone, whether its
// parameter at index runs only while decl runs, as callsDuring says. A
// name the body declares again is taken to be the parameter, so such a
// body is not read. active holds the parameters being read further up: a
// function that passes its parameter on to itself, as one that walks a
// tree does, runs it only while it runs where the rest of its body does.
func callsOnlyDuring(files []*ast.File, decl *ast.FuncDecl, index int, active []during) bool {
	param := during{decl, index}
	if slices.Contains(active, param) {
		return true
	}
	name := paramName(decl, index)
	if name == "" || name == "_" || len(active) >= maxCallbackDepth {
		return false
	}
	active = append(active, param)
	ok := true
	var visit func(ast.Node) bool
	visit = func(n ast.Node) bool {
		if !ok || n == nil {
			return false
		}
		switch x := n.(type) {
		case *ast.FuncLit, *ast.GoStmt:
			// A closure or goroutine may run the parameter after return.
			ast.Inspect(x, func(child ast.Node) bool {
				ok = ok && !identIs(child, name)
				return ok
			})
			return false
		case *ast.AssignStmt:
			for i, lhs := range x.Lhs {
				if !identIs(lhs, name) {
					ast.Inspect(lhs, visit)
					continue
				}
				// Only a default of its own: name = func(...) {...}.
				if x.Tok != token.ASSIGN || len(x.Rhs) != len(x.Lhs) {
					ok = false
					return false
				}
				if _, lit := x.Rhs[i].(*ast.FuncLit); !lit {
					ok = false
					return false
				}
			}
			for _, rhs := range x.Rhs {
				ast.Inspect(rhs, visit)
			}
			return false
		case *ast.BinaryExpr:
			if x.Op == token.EQL || x.Op == token.NEQ {
				return !(identIs(x.X, name) && isNilIdent(x.Y) || identIs(x.Y, name) && isNilIdent(x.X))
			}
		case *ast.CallExpr:
			direct := identIs(ast.Unparen(x.Fun), name)
			if !direct {
				ast.Inspect(x.Fun, visit)
				if !ok {
					return false
				}
			}
			for j, arg := range x.Args {
				if direct || !identIs(ast.Unparen(arg), name) {
					ast.Inspect(arg, visit)
					continue
				}
				// Passing the callback on requires the same proof for the callee.
				callee := localCallee(files, decl, x.Fun)
				if callee == nil || x.Ellipsis.IsValid() || !callsOnlyDuring(files, callee, j, active) {
					ok = false
					return false
				}
			}
			return false
		case *ast.Ident:
			// Any other use can keep or return the callback.
			ok = x.Name != name
		}
		return true
	}
	ast.Inspect(decl.Body, visit)
	return ok
}

// localCallee resolves only unshadowed functions or methods on the
// enclosing function's own receiver, using syntax alone.
func localCallee(files []*ast.File, decl *ast.FuncDecl, fun ast.Expr) *ast.FuncDecl {
	switch f := ast.Unparen(fun).(type) {
	case *ast.Ident:
		if !declares(decl, f.Name) {
			return findDecl(files, f.Name, "")
		}
	case *ast.SelectorExpr:
		on, ok := f.X.(*ast.Ident)
		if !ok || decl.Recv == nil || len(decl.Recv.List) != 1 {
			return nil
		}
		recv := decl.Recv.List[0]
		if len(recv.Names) != 1 || on.Name != recv.Names[0].Name || declares(decl, on.Name) {
			return nil
		}
		t := recv.Type
		if star, ok := t.(*ast.StarExpr); ok {
			t = star.X
		}
		if id, ok := t.(*ast.Ident); ok {
			return findDecl(files, f.Sel.Name, id.Name)
		}
	}
	return nil
}

// declares reports a name decl's body or parameters declare, which then
// is not what it names at the package's level.
func declares(decl *ast.FuncDecl, name string) bool {
	for _, field := range process.NamedFields(decl.Type.Params, decl.Type.Results) {
		if field.Name == name {
			return true
		}
	}
	locals, _ := localNames(decl)
	return locals[name].shadows
}

func identIs(n ast.Node, name string) bool {
	id, ok := n.(*ast.Ident)
	return ok && id.Name == name
}

// isNilIdent reports the identifier nil.
func isNilIdent(e ast.Expr) bool { return identIs(ast.Unparen(e), "nil") }
