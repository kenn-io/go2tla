package extract

import (
	"go/ast"
	"go/token"
	"go/types"
)

// A method expression, as (*box).add or tally.sum, is a method used as a
// function that takes what the method is called on first. Called
// directly, T.M(a, b) reads as the call a.M(b), so a lock, a stub, the
// outside call policy and a call on an interface apply as they do there.
// Used as a value, it is a function value of a name of its own. A call
// through the value runs a method of the package with the first argument
// as its receiver, and any other method, one a stub stands in for, one of
// another package or one of an interface, as that call on the first
// argument.

// methodExprName names the function value of a method expression. It
// differs from the name of a method value, which carries its receiver.
func methodExprName(sel *types.Selection) string {
	return "method expression (" + types.TypeString(sel.Recv(), nil) + ")." + sel.Obj().Name()
}

// unheldMethodExpr says why a method expression is not kept as a value,
// or "": the call through it passes the first argument as the receiver as
// it is, so the method must take that type itself.
func unheldMethodExpr(sel *types.Selection) string {
	fn, _ := sel.Obj().(*types.Func)
	if fn == nil {
		return "of something that is not a method"
	}
	if len(sel.Index()) > 1 {
		return "of a method an embedded field brings along"
	}
	if types.IsInterface(sel.Recv()) {
		return "of a method of an interface"
	}
	if recv := fn.Signature().Recv(); recv != nil && !types.IsInterface(recv.Type()) {
		_, wantsPointer := recv.Type().(*types.Pointer)
		_, isPointer := sel.Recv().(*types.Pointer)
		if wantsPointer != isPointer {
			return "through a pointer of a method with a value receiver"
		}
		if named, _ := receiverOf(recv); named != nil {
			if n, ok := types.Unalias(named).(*types.Named); ok && n.TypeArgs().Len() > 0 {
				return "of a generic type"
			}
		}
	}
	return ""
}

// methodExprValue reads a method expression used as a value.
func (l *lowerer) methodExprValue(x *ast.SelectorExpr, sel *types.Selection) string {
	if why := unheldMethodExpr(sel); why != "" {
		l.refuse(x.Pos(), "%s is a method expression %s, which a scenario check does not hold in a value yet: wrap it in a function literal that calls the method", types.ExprString(x), why)
		return nilFunc
	}
	return funcValue(methodExprName(sel), nil)
}

// methodExprCandidate is the function a method expression used as a value
// holds.
func (l *lowerer) methodExprCandidate(x *ast.SelectorExpr, sel *types.Selection) []candidate {
	fn, _ := sel.Obj().(*types.Func)
	sig, _ := l.info.TypeOf(x).Underlying().(*types.Signature)
	if fn == nil || sig == nil {
		return nil
	}
	return []candidate{{name: methodExprName(sel), fn: fn, expr: true, sig: sig}}
}

// callsOnFirst reports a candidate that a call through a value runs as the
// call of its method on the first argument: a method expression whose
// method a stub stands in for, or whose body the package does not have.
func (l *lowerer) callsOnFirst(c candidate) bool {
	if !c.expr {
		return false
	}
	decl := l.pkg.decls[c.fn.Origin()]
	return l.stubFor(c.fn) != nil || decl == nil || decl.Body == nil
}

// callOnFirst lowers call, which passes what fn is called on first, as
// T.M(a, b) does, as the call of fn on its first argument, a value of type
// recv, and leaves that call's results as call's.
func (l *lowerer) callOnFirst(call *ast.CallExpr, fn *types.Func, recv types.Type) {
	text := types.ExprString(call.Fun)
	if fn == nil || len(call.Args) == 0 {
		l.refuse(call.Pos(), "%s calls a method through its type with nothing to call it on", text)
		return
	}
	if types.IsInterface(recv) {
		l.refuse(call.Pos(), "%s calls a method of an interface through its type, which a scenario check does not read yet: call it on the interface value", text)
		return
	}
	first := call.Args[0]
	defer l.useTypes(l.info.withArguments(call, recv, fn.Signature().Params()))()
	if tv := l.info.value(first); tv.IsNil() {
		l.refuse(call.Pos(), "%s calls a method through its type on nil, which a scenario check does not read yet", text)
		return
	}
	if _, tuple := l.info.TypeOf(first).(*types.Tuple); tuple {
		l.refuse(call.Pos(), "%s calls a method through its type on the results of another call, which a scenario check does not read yet: give them names first", text)
		return
	}
	sel := methodSelection(recv, fn.Pkg(), fn.Name())
	if sel == nil {
		l.refuse(call.Pos(), "%s calls a method %s does not have", text, types.TypeString(recv, l.qualify))
		return
	}
	fun := l.methodSelector(first, call.Lparen, fn.Name(), sel)
	inner := &ast.CallExpr{Fun: fun, Lparen: call.Lparen, Args: call.Args[1:], Ellipsis: call.Ellipsis, Rparen: call.Rparen}
	if l.receivers != nil && l.receivers.facts.rewritten != nil {
		l.receivers.facts.rewritten[idOf(inner)] = l.id(call)
	}
	l.call(inner)
	l.setResults(call, l.results[inner]...)
	delete(l.results, inner)
}

// Resolve a method on the value as passed. Implicit addressing would
// give a boxed value methods that only its pointer has.
func methodSelection(t types.Type, pkg *types.Package, name string) *types.Selection {
	if !mayHaveMethods(t) {
		return nil
	}
	sel, ok := types.LookupSelection(t, false, pkg, name)
	if !ok || sel.Kind() != types.MethodVal {
		return nil
	}
	return new(sel)
}

// methodSelector records the selection for a call synthesized by the
// lowerer. The package's shared type information only covers source calls.
func (l *lowerer) methodSelector(recv ast.Expr, at token.Pos, name string, sel *types.Selection) *ast.SelectorExpr {
	fun := &ast.SelectorExpr{X: recv, Sel: &ast.Ident{NamePos: at, Name: name}}
	if l.madeSelections == nil {
		l.madeSelections = map[*ast.SelectorExpr]*types.Selection{}
	}
	l.madeSelections[fun] = sel
	return fun
}

// A sort or search calls the method on synthetic arguments. Only this
// call needs their types, and the package's type check has no entries
// for them.
func (v typeView) withArguments(call *ast.CallExpr, recv types.Type, params *types.Tuple) typeView {
	tv := v.value(call.Fun)
	if tv.Type == nil {
		return v
	}
	var added map[ast.Expr]types.TypeAndValue
	for i, arg := range call.Args {
		if v.value(arg).Type != nil || i > params.Len() {
			continue
		}
		if added == nil {
			added = make(map[ast.Expr]types.TypeAndValue)
			v.local = &typeScope{parent: v.local, Info: types.Info{Types: added}}
		}
		tv.Type, tv.Value = recv, nil
		if i > 0 {
			tv.Type = params.At(i - 1).Type()
		}
		added[arg] = tv
	}
	return v
}
