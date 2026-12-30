package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"strings"
)

// A library may keep a clock it is given and read it when it likes, as a
// pairing manager keeps now func() time.Time. Where every function the
// value may hold only reads the time, when and how often the library
// calls it changes nothing the check can see, so the call reads as a call
// outside the package that is given it. Such a function is time.Now, or a
// function or method of the package whose body is return time.Now(), as
// what an interface of the package's holds where each of its types in the
// package does that, or embeds the interface; a value the code never sets
// is nil, and the library
// does what it does without one where its source gives it a default first.
// A value set where the check did not see ends the check. Any other
// function a library keeps stays refused.

// keepsClock lowers a call outside the package given clocks, and reports
// whether it was one: every function value it is given is a clock.
func (l *lowerer) keepsClock(call *ast.CallExpr, fn *types.Func) bool {
	clocks := map[int]bool{}
	names := map[int][]string{}
	params := l.calledSig(call, fn).Params()
	for i, arg := range call.Args {
		if _, ok := l.info.TypeOf(arg).Underlying().(*types.Signature); !ok {
			// A nil clock is one too: the library may call it.
			if l.info.value(arg).IsNil() && i < params.Len() && isClockType(params.At(i).Type()) && !l.defaultsNil(fn, i) {
				l.refuse(call.Pos(), "%s is given a nil clock, which it may call, and its source gives none of its own in its place: add a stub for it, %s, to the scenario's Stubs", l.called(call, fn), quote(l.calleeName(fn)))
				return true
			}
			continue
		}
		// The parameter must be a clock too: a nil func in an any is an
		// interface that is not nil, which the callee's default skips.
		if i >= params.Len() || !isClockType(params.At(i).Type()) {
			return false
		}
		found, ok := l.clock(arg)
		if !ok || !l.defaultsNil(fn, i) {
			return false
		}
		clocks[i], names[i] = true, found
	}
	if len(clocks) == 0 {
		return false
	}
	return l.asOutside(call, fn, clocks, names)
}

// checkClocks guards each clock against the functions the code can set.
func (l *lowerer) checkClocks(call *ast.CallExpr, fn *types.Func, names map[int][]string) {
	// The check knows the functions the value may hold from where the code
	// sets it. One it did not see set, as through a pointer to the field,
	// ends the check, as for a call through a value.
	for i, possible := range names {
		value := l.expr(call.Args[i])
		held := make([]string, 0, len(possible))
		for _, n := range possible {
			held = append(held, quote(n))
		}
		l.halts(call.Pos(), boundFunc(value)+` # "" /\ `+boundFunc(value)+" \\notin {"+strings.Join(held, ", ")+"}", l.called(call, fn)+" is given a clock that holds a function the check did not see the package set,")
	}
}

// defaultsNil reports a function of another package of the module whose
// source gives its parameter at index a value of its own where it is
// given nil, before anything else: if now == nil { now = time.Now }. A
// clock a library is given may be nil where the code never sets it.
func (l *lowerer) defaultsNil(fn *types.Func, index int) bool {
	if fn.Pkg() == nil || fn.Pkg() == l.pkg.Pkg || !l.inModule(fn.Pkg().Path()) {
		return false
	}
	files, decl := l.sourceOf(fn, l.pkg.importedPosition(fn.Pos()))
	if decl == nil || len(decl.Body.List) == 0 {
		return false
	}
	name := paramName(decl, index)
	guard, ok := decl.Body.List[0].(*ast.IfStmt)
	if name == "" || name == "_" || !ok || guard.Init != nil || len(guard.Body.List) != 1 {
		return false
	}
	cond, ok := guard.Cond.(*ast.BinaryExpr)
	if !ok || cond.Op != token.EQL || !isNilIdent(cond.Y) {
		return false
	}
	if id, ok := cond.X.(*ast.Ident); !ok || id.Name != name {
		return false
	}
	set, ok := guard.Body.List[0].(*ast.AssignStmt)
	if !ok || set.Tok != token.ASSIGN || len(set.Lhs) != 1 || len(set.Rhs) != 1 {
		return false
	}
	if id, ok := set.Lhs[0].(*ast.Ident); !ok || id.Name != name {
		return false
	}
	// The default is one that is not nil: a function literal, or time.Now
	// by the name the file imports time as.
	switch rhs := ast.Unparen(set.Rhs[0]).(type) {
	case *ast.FuncLit:
		return true
	case *ast.SelectorExpr:
		pkg, ok := rhs.X.(*ast.Ident)
		return ok && rhs.Sel.Name == "Now" && pkg.Name == importNames(fileOf(files, decl.Pos()))["time"] && !declares(decl, pkg.Name)
	}
	return false
}

// isClockType reports func() time.Time.
func isClockType(t types.Type) bool {
	sig, ok := t.Underlying().(*types.Signature)
	return ok && sig.Params().Len() == 0 && sig.Results().Len() == 1 && isTime(sig.Results().At(0).Type())
}

// clock reports a function value of type func() time.Time each function of
// which, as the code sets it, only reads the time, with the names the
// value may hold them by.
func (l *lowerer) clock(e ast.Expr) ([]string, bool) {
	if !isClockType(l.info.TypeOf(e)) {
		return nil, false
	}
	found, why := l.sources(e, map[types.Object]bool{})
	if why != "" {
		return nil, false
	}
	var names []string
	for _, c := range found {
		names = append(names, c.name)
		switch {
		case c.fn == nil:
			return nil, false
		// A stub stands in for the function, and may do anything.
		case l.stubFor(c.fn) != nil:
			return nil, false
		case c.fn.Pkg() != nil && c.fn.Pkg().Path() == "time" && c.fn.Name() == "Now" && c.fn.Signature().Recv() == nil:
		case c.method && types.IsInterface(c.fn.Signature().Recv().Type()):
			iface, _ := c.fn.Signature().Recv().Type().Underlying().(*types.Interface)
			impls := l.implementers(iface, c.fn.Name())
			if len(impls) == 0 {
				return nil, false
			}
			for _, impl := range impls {
				names = append(names, impl.method.FullName())
				if l.stubFor(impl.method) != nil {
					return nil, false
				}
				// A type that embeds the interface itself, as
				// pausedClock embeds Clock, reads the time as
				// the value it holds does, which is one of these.
				if impl.promoted && impl.decl == nil && types.Identical(impl.method.Signature().Recv().Type().Underlying(), iface) {
					continue
				}
				if !l.readsTime(impl.decl) {
					return nil, false
				}
			}
		case c.fn.Pkg() == l.pkg.Pkg:
			if !l.readsTime(l.pkg.decls[c.fn.Origin()]) {
				return nil, false
			}
		default:
			return nil, false
		}
	}
	return names, true
}

// readsTime reports a function of the package whose body is only
// return time.Now().
func (l *lowerer) readsTime(decl *ast.FuncDecl) bool {
	if decl == nil || decl.Body == nil || len(decl.Body.List) != 1 {
		return false
	}
	ret, ok := decl.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		return false
	}
	call, ok := ast.Unparen(ret.Results[0]).(*ast.CallExpr)
	if !ok || len(call.Args) != 0 {
		return false
	}
	fn := l.functionOf(call.Fun)
	return fn != nil && fn.Pkg() != nil && fn.Pkg().Path() == "time" && fn.Name() == "Now" && fn.Signature().Recv() == nil && l.stubFor(fn) == nil
}
