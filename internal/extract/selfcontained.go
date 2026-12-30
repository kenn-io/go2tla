package extract

import (
	"go/ast"
	"go/token"
	"go/types"

	"go.kenn.io/go2tla/internal/process"
)

// Some functions run where the check does not follow them: one a field
// holds runs whenever its owner calls it, and one a library runs while it
// runs is never lowered. The check reads such a function without running
// it only where it reaches nothing outside itself: it works on its
// parameters and its own variables, calls only libraries, and cannot
// stop the program. Whatever it does to what it is given is judged where
// it is given it.

// containment reads a body for selfContained.
type containment struct {
	info typeView
	// home is the package the body is in: a method of an interface a
	// type of home implements may run code of the module.
	home     *types.Package
	inModule func(path string) bool
}

// selfContained reports a body, from lo to hi, that reaches nothing
// outside itself. It names no variable it does not declare but a
// variable of a package outside the module of an error or basic type
// that it only reads, as io.EOF. It names no function of the module, as a
// call or as a value, and builds or converts to no type of the module
// with methods, so a library it calls runs no code of the module. It
// starts, sends, receives, selects and defers nothing, and holds no
// literal of its own. It cannot stop the program: it divides or shifts by
// no value Go may find zero or negative, indexes nothing but a map it
// reads, slices and dereferences nothing, asserts a type only with the
// ok form, and makes nothing of a size it computes. Each call in it is
// selfContainedCall.
func (c containment) selfContained(ftype *ast.FuncType, body *ast.BlockStmt, lo, hi token.Pos) bool {
	info := c.info
	constant := func(e ast.Expr) bool { return info.value(e).Value != nil }
	// A parameter that may hold code of the module, as an error the call
	// passes on, may be asked a method or its type, or compared, but not
	// handed on: given back, stored or given to a call, it reaches code
	// the check does not read.
	carrier, params := map[*types.Var]bool{}, map[*types.Var]bool{}
	if ftype != nil {
		for _, id := range process.NamedFields(ftype.Params) {
			v, isVar := info.def(id).(*types.Var)
			if !isVar {
				continue
			}
			params[v] = true
			if dispatches(v.Type(), c.inModule) {
				carrier[v] = true
			}
		}
	}
	ok := true
	ast.PreorderStack(body, nil, func(n ast.Node, stack []ast.Node) bool {
		if !ok {
			return false
		}
		switch x := n.(type) {
		case *ast.GoStmt, *ast.SendStmt, *ast.SelectStmt, *ast.DeferStmt, *ast.FuncLit:
			ok = false
		case *ast.UnaryExpr:
			ok = x.Op != token.ARROW
		case *ast.RangeStmt:
			_, ch := coreOf(info.TypeOf(x.X)).Underlying().(*types.Chan)
			ok = !ch
		case *ast.Ident:
			switch o := info.use(x).(type) {
			case *types.Var:
				if !o.IsField() && (o.Pos() < lo || o.Pos() >= hi) {
					ok = c.libraryValue(o) && !storedTo(x, stack) && !addressed(stack)
				}
				if carrier[o] {
					ok = onlyAsked(x, stack)
				}
			case *types.Func:
				ok = o.Pkg() == nil || !c.inModule(o.Pkg().Path())
			}
		}
		if e, isExpr := n.(ast.Expr); ok && isExpr && !names(info, e) && c.holdsModuleMethods(info.TypeOf(e)) {
			// A value of a type of the module with methods, however it is
			// made, as T{}, new(T) or var t T, may reach a library that
			// calls them.
			ok = false
			return false
		}
		switch x := n.(type) {
		case *ast.BinaryExpr:
			switch x.Op {
			case token.QUO, token.REM:
				ok = constant(x.Y) || !isInteger(coreOf(info.TypeOf(x.Y)))
			case token.SHL, token.SHR:
				ok = constant(x.Y)
			}
		case *ast.AssignStmt:
			switch x.Tok {
			case token.QUO_ASSIGN, token.REM_ASSIGN:
				ok = constant(x.Rhs[0]) || !isInteger(coreOf(info.TypeOf(x.Rhs[0])))
			case token.SHL_ASSIGN, token.SHR_ASSIGN:
				ok = constant(x.Rhs[0])
			}
		case *ast.IndexExpr:
			if info.value(x.X).IsType() || callableSig(coreOf(info.TypeOf(x.X))) != nil {
				// An instance of a generic type or function.
				break
			}
			_, isMap := coreOf(info.TypeOf(x.X)).Underlying().(*types.Map)
			ok = isMap && !storedTo(x, stack)
		case *ast.SliceExpr:
			ok = false
		case *ast.StarExpr:
			ok = info.value(x).IsType()
		case *ast.SelectorExpr:
			if sel := info.base.Selections[x]; sel != nil && sel.Kind() == types.FieldVal && sel.Indirect() {
				ok = false
			}
		case *ast.TypeAssertExpr:
			ok = x.Type == nil || assertsWithOK(x, stack)
		case *ast.CallExpr:
			ok = c.selfContainedCall(x, params)
		}
		return ok
	})
	return ok
}

// names reports an expression that names a type or a package, as the
// Missing of *rows.Missing in a case of a type switch, and holds no
// value.
func names(info typeView, e ast.Expr) bool {
	if info.value(e).IsType() {
		return true
	}
	id, ok := e.(*ast.Ident)
	if !ok {
		return false
	}
	switch info.use(id).(type) {
	case *types.TypeName, *types.PkgName:
		return true
	}
	return false
}

// onlyAsked reports id, a parameter, used where its value goes nowhere: a
// method is called on it, its type is asserted, or it is compared.
func onlyAsked(id *ast.Ident, stack []ast.Node) bool {
	if len(stack) == 0 {
		return false
	}
	switch p := stack[len(stack)-1].(type) {
	case *ast.SelectorExpr:
		if len(stack) < 2 {
			return false
		}
		call, isCall := stack[len(stack)-2].(*ast.CallExpr)
		return p.X == ast.Expr(id) && isCall && call.Fun == ast.Expr(p)
	case *ast.TypeAssertExpr:
		// Asked its type, as switch e.(type) or _, ok := e.(T), but not
		// bound to a name of its own, which could hand it on.
		return p.X == ast.Expr(id) && !bindsAssert(stack[:len(stack)-1])
	case *ast.BinaryExpr:
		return p.Op == token.EQL || p.Op == token.NEQ
	}
	return false
}

// bindsAssert reports a type assertion, the node after stack, whose value
// goes into a name: x := e.(T), x, ok := e.(T), or switch x := e.(type).
func bindsAssert(stack []ast.Node) bool {
	if len(stack) == 0 {
		return false
	}
	switch p := stack[len(stack)-1].(type) {
	case *ast.AssignStmt:
		return !isBlank(p.Lhs[0])
	case *ast.ValueSpec:
		return p.Names[0].Name != "_"
	}
	return false
}

// libraryValue reports a variable of a package outside the module of an
// error or a basic type, as io.EOF, which reading reaches nothing of the
// module.
func (c containment) libraryValue(v *types.Var) bool {
	if v.Pkg() == nil || v.Parent() != v.Pkg().Scope() || c.inModule(v.Pkg().Path()) {
		return false
	}
	_, basic := v.Type().Underlying().(*types.Basic)
	return basic || isError(v.Type())
}

// addressed reports whether the parent takes the address of its operand.
func addressed(stack []ast.Node) bool {
	if len(stack) == 0 {
		return false
	}
	u, ok := stack[len(stack)-1].(*ast.UnaryExpr)
	return ok && u.Op == token.AND
}

// holdsModuleMethods reports a type that is, or holds at any depth, a
// type of the module with methods a library may call, or a type
// parameter, which may be one.
func (c containment) holdsModuleMethods(t types.Type) bool {
	return holdsModuleMethods(t, c.inModule, map[types.Type]bool{})
}

func holdsModuleMethods(t types.Type, inModule func(string) bool, seen map[types.Type]bool) bool {
	if t == nil || seen[t] {
		return false
	}
	seen[t] = true
	if _, ok := types.Unalias(t).(*types.TypeParam); ok {
		// A type argument may be a type of the module with methods.
		return true
	}
	named, _ := types.Unalias(t).(*types.Named)
	if moduleMethods(named, inModule) {
		return true
	}
	if named != nil {
		for arg := range named.TypeArgs().Types() {
			if holdsModuleMethods(arg, inModule, seen) {
				return true
			}
		}
	}
	return anyComponent(t.Underlying(), nil, func(part types.Type) bool {
		return holdsModuleMethods(part, inModule, seen)
	})
}

// selfContainedCall reports a call, in a body whose parameters are params,
// that a selfContained body may make: a
// conversion, other than of a slice to an array or a pointer to one, or
// to a type of the module with methods; a builtin other than panic, close and recover,
// and make only of constant sizes; a method of an interface declared
// outside the module, called on a parameter, which no type of home
// implements, other than a
// context's Value, which gives what the context's maker put there; or a
// function or method of a package outside the module, other than one of
// sync or sync/atomic, which may wait, and one that stops the program.
// Each argument of a function or a method must carry no code of the
// module (see dispatches), as an error may. A function of the module,
// and a function value, which may be any, are refused.
func (c containment) selfContainedCall(call *ast.CallExpr, params map[*types.Var]bool) bool {
	info := c.info
	fun := unindexed(call.Fun)
	if info.value(fun).IsType() {
		// A conversion of a slice to an array, or to a pointer to one,
		// stops the program where the slice is shorter.
		t := info.TypeOf(fun)
		to := coreOf(t).Underlying()
		if p, ok := to.(*types.Pointer); ok {
			to = coreOf(p.Elem()).Underlying()
		}
		_, toArray := to.(*types.Array)
		return !toArray && !c.holdsModuleMethods(t)
	}
	var obj types.Object
	switch f := fun.(type) {
	case *ast.Ident:
		obj = info.use(f)
	case *ast.SelectorExpr:
		if sel := info.base.Selections[f]; sel != nil {
			if sel.Kind() == types.FieldVal {
				return false
			}
			obj = sel.Obj()
		} else {
			obj = info.use(f.Sel)
		}
	default:
		return false
	}
	switch o := obj.(type) {
	case *types.Builtin:
		switch o.Name() {
		case "panic", "close", "recover":
			return false
		case "make":
			// A size Go computes may be negative.
			for _, arg := range call.Args[1:] {
				if info.value(arg).Value == nil {
					return false
				}
			}
		}
		return true
	case *types.Func:
		// A library runs the methods of what it is given, as fmt.Sprint
		// runs an error's Error: each argument must carry no code of the
		// module.
		for _, arg := range call.Args {
			if dispatches(info.TypeOf(arg), c.inModule) {
				return false
			}
		}
		if recv := o.Signature().Recv(); recv != nil && o.Name() == "Value" && isContext(recv.Type()) {
			// What a context holds may be anything its maker put there,
			// as a slice the scenario shares.
			return false
		}
		if recv := o.Signature().Recv(); recv != nil && types.IsInterface(recv.Type()) {
			iface, _ := recv.Type().Underlying().(*types.Interface)
			if iface == nil {
				return false
			}
			if named, ok := types.Unalias(recv.Type()).(*types.Named); ok && named.Obj().Pkg() != nil && c.inModule(named.Obj().Pkg().Path()) {
				return false
			}
			// Only a parameter: a variable of the body's own, or a result,
			// may be nil, whose call stops the program.
			sel, isSel := fun.(*ast.SelectorExpr)
			if !isSel {
				return false
			}
			id, isID := ast.Unparen(sel.X).(*ast.Ident)
			if !isID {
				return false
			}
			v, isVar := info.use(id).(*types.Var)
			return isVar && params[v] && !implementedIn(c.home, iface)
		}
		if o.Pkg() == nil || c.inModule(o.Pkg().Path()) {
			return false
		}
		path := o.Pkg().Path()
		return path != "sync" && path != "sync/atomic" && !stopsProgram(path, o.Name())
	}
	return false
}

// implementedIn reports a type of pkg, or a pointer to one, that
// implements iface, or a generic type of pkg an instance of which may.
func implementedIn(pkg *types.Package, iface *types.Interface) bool {
	for named := range concreteTypes(pkg) {
		if named.TypeParams().Len() > 0 {
			// A generic type implements iface where an instance of it may:
			// where it has a method of each name iface names.
			if hasMethodNames(named, iface) {
				return true
			}
			continue
		}
		if types.Implements(named, iface) || types.Implements(types.NewPointer(named), iface) {
			return true
		}
	}
	return false
}

// hasMethodNames reports a type with a method, on it or its pointer, of
// each name iface names.
func hasMethodNames(named *types.Named, iface *types.Interface) bool {
	for m := range iface.Methods() {
		if obj, _, _ := types.LookupFieldOrMethod(types.NewPointer(named), true, named.Obj().Pkg(), m.Name()); obj == nil {
			return false
		}
	}
	return true
}

// assertsWithOK reports a type assertion, whose ancestors are stack,
// written in the form that gives ok, which does not stop the program.
func assertsWithOK(x *ast.TypeAssertExpr, stack []ast.Node) bool {
	if len(stack) == 0 {
		return false
	}
	switch p := stack[len(stack)-1].(type) {
	case *ast.AssignStmt:
		return len(p.Lhs) == 2 && len(p.Rhs) == 1 && ast.Unparen(p.Rhs[0]) == ast.Expr(x)
	case *ast.ValueSpec:
		return len(p.Names) == 2 && len(p.Values) == 1 && ast.Unparen(p.Values[0]) == ast.Expr(x)
	}
	return false
}
