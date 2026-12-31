package extract

import (
	"go/ast"
	"go/types"
	"slices"
	"strings"
)

// runsOnce are the functions and methods of libraries that call the
// function they are given at the index named once, before they return: a
// transaction that runs a function inside it, a connection's Raw, or a
// region of a trace or of a profile around one.
var runsOnce = map[string]int{
	"github.com/jackc/pgx/v5.BeginFunc":   2,
	"github.com/jackc/pgx/v5.BeginTxFunc": 3,
	"runtime/trace.WithRegion":            2,
	"runtime/pprof.Do":                    2,
	"database/sql.Conn.Raw":               0,
}

// asOutside lowers a call whose callbacks change nothing the check can
// see. The policy checks all other operands and makes up the results.
func (l *lowerer) asOutside(call *ast.CallExpr, fn *types.Func, callbacks map[int]bool, clocks map[int][]string) bool {
	var receiver ast.Expr
	fun, _ := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if fun != nil {
		if sel := l.selection(fun); sel != nil {
			// A promoted method may go through a nil embedded pointer.
			// Leave it to the ordinary policy, which refuses the callback.
			if len(sel.Index()) > 1 {
				return false
			}
			if sel.Kind() == types.MethodVal {
				receiver = fun.X
			}
		}
	}
	if why := l.checkOutside(call, fn, receiver, callbacks); why != "" {
		l.refuse(call.Pos(), "%s", why)
		return true
	}
	l.checkClocks(call, fn, clocks)
	if fun != nil && fn.Signature().Recv() != nil {
		l.outsideReceiver(call, fn, fun)
	}
	l.fill(call, fn)
	l.makeArgs(call, callbacks)
	l.supplier = fn
	l.choose(call, l.calledSig(call, fn).Results(), nil, l.keptResults(call, fn, receiver, ""))
	l.supplier = nil
	return true
}

// callsOnce lowers a call of a function runsOnce names: it runs the
// function given at index once, on values the policy makes up for its
// parameters, as a transaction gives a function the transaction it
// begins. Where the call returns an error, it may also fail before it runs
// the function, with an error of another package; where it runs it, the
// error is the function's, or, where that is nil, any error, as a commit
// after it may fail.
func (l *lowerer) callsOnce(call *ast.CallExpr, fn *types.Func) bool {
	if fn.Pkg() == nil {
		return false
	}
	// One that may run it any number of times; see callsany.go.
	if l.callsAny(call, fn) {
		return true
	}
	// One that keeps a clock it is given; see clocks.go.
	if l.keepsClock(call, fn) {
		return true
	}
	index, ok := runsOnce[writerKey(fn)]
	if !ok || index >= len(call.Args) {
		return false
	}
	f := call.Args[index]
	sig, ok := l.info.TypeOf(f).Underlying().(*types.Signature)
	if !ok || sig.Variadic() {
		return false
	}
	callbacks := map[int]bool{index: true}
	if why := l.outsideArgs(call, fn, callbacks); why != "" {
		l.refuse(call.Pos(), "%s: add a stub for it, %s, to the scenario's Stubs", why, quote(l.calleeName(fn)))
		return true
	}
	if !l.followable(call, fn, f) {
		return true
	}
	pos := call.Pos()
	// The call runs methods of what it is given before the function, as
	// BeginFunc begins a transaction, and of what those give back after it.
	l.guardMethods(call, fn, libraryRule{})
	l.guardChanges(call, fn)
	if why := l.begunWrites(call, fn); why != "" {
		l.refuse(pos, "%s: add a stub for it, %s, to the scenario's Stubs", why, quote(l.calleeName(fn)))
		return true
	}
	if fun, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr); ok && fn.Signature().Recv() != nil && l.handle(l.info.TypeOf(fun.X)) {
		l.outsideReceiver(call, fn, fun)
	}
	l.makeArgs(call, callbacks)
	// A context the function is given is the one the call is given, as
	// pprof.Do gives its function the context it was given, with labels.
	var given ast.Expr
	for _, arg := range call.Args {
		if t := l.info.TypeOf(arg); t != nil && isContext(t) {
			given = arg
			break
		}
	}
	// A call that gives back the function's error may fail before it runs
	// the function, as a transaction that cannot begin or a connection that
	// is closed: it then gives an error of another package and runs nothing.
	results := l.calledSig(call, fn).Results()
	fails := results.Len() == 1 && sig.Results().Len() == 1 && isError(results.At(0).Type()) && isError(sig.Results().At(0).Type())
	var result string
	end := l.label()
	if fails {
		result = l.local("result", results.At(0).Type())
		l.boxKind(outsideErrorTag)
		l.madeError()
		settled := l.settled()
		failed := "[s EXCEPT " + strings.Join(append(slices.Clone(settled), write(result)+" = "+outsideErrorBox, "!.pc = "+at(end)), ", ") + "]"
		runs := "[s EXCEPT " + strings.Join(append(slices.Clone(settled), "!.pc = "+l.next()), ", ") + "]"
		l.emit(pos, "{"+failed+", "+runs+"}")
	}
	callee := l.temporary("callee", nilFunc)
	var args, names, clear []string
	for v := range sig.Params().Variables() {
		values := l.anyValues(v.Type())
		if values == nil {
			l.refuse(pos, "%s gives the function it runs a %s, which the check cannot make up: add a stub for it, %s, to the scenario's Stubs", l.called(call, fn), types.TypeString(v.Type(), l.qualify), quote(l.calleeName(fn)))
			return true
		}
		l.makesNumbers(call, v.Type())
		// The value a library gives a function it runs is one it made, not
		// nil: a transaction, a context.
		zero := l.zero(v.Type())
		slot := l.temporary("given", zero)
		args = append(args, slot)
		names = append(names, v.Name())
		clear = append(clear, write(slot)+" = "+zero)
		value := values[len(values)-1]
		if isContext(v.Type()) && given != nil {
			value = l.expr(given)
		}
		l.update(pos, write(slot)+" = "+l.ownLengths(value))
	}
	l.update(pos, write(callee)+" = "+l.expr(f))
	clear = append(clear, write(callee)+" = "+nilFunc)
	ran := l.runOn(call, f, callee, args, names)
	if !fails {
		l.update(pos, clear...)
		l.mark(end)
		l.setResults(call)
		return true
	}
	held := l.temporary("ran", nilBox)
	l.update(pos, append([]string{write(held) + " = " + ran}, clear...)...)
	next := l.next()
	settled := l.settled()
	outcome := func(v string) string {
		return "[s EXCEPT " + strings.Join(append(append(slices.Clone(settled), write(result)+" = "+v, write(held)+" = "+nilBox), "!.pc = "+next), ", ") + "]"
	}
	l.madeError()
	l.emit(pos, "IF "+read(held)+" # "+nilBox+" THEN {"+outcome(read(held))+"} ELSE {"+outcome(nilBox)+", "+outcome(outsideErrorBox)+"}")
	l.mark(end)
	l.setResults(call, result)
	return true
}

// begun says how a value of type t, on which a call that runs a function once
// runs the methods of iface, may give the call a value of the module whose
// methods change something, as the transaction the Begin of a database gives
// is committed. It gives "" where it may not. A method of a library gives a
// value of a library.
func (l *lowerer) begun(t types.Type, iface *types.Interface) string {
	for m := range iface.Methods() {
		method, _ := lookup(t, m.Pkg(), m.Name()).(*types.Func)
		if method == nil {
			continue
		}
		if from, local := l.module().methodSource(method); from == nil && !local {
			continue
		}
		for v := range m.Signature().Results().Variables() {
			given, _ := v.Type().Underlying().(*types.Interface)
			if given == nil || given.NumMethods() == 0 || isError(v.Type()) || isContext(v.Type()) {
				continue
			}
			if why := (methodReader{l: l, forwarding: true, seen: map[string]bool{}}).implementersRead(v.Type()); why != "" {
				return "its " + m.Name() + " gives a " + types.TypeString(v.Type(), l.qualify) + ", which " + why
			}
		}
	}
	return ""
}

// begunWrites says what begun does of an operand whose type the call names.
// guardMethods judges one given as an interface, where the call runs.
func (l *lowerer) begunWrites(call *ast.CallExpr, fn *types.Func) string {
	for i, arg := range call.Args {
		t, pt := l.info.TypeOf(arg), paramType(l.calledSig(call, fn), i)
		if pt == nil || t == nil || types.IsInterface(t) || l.info.value(arg).IsNil() {
			continue
		}
		iface, _ := pt.Underlying().(*types.Interface)
		if iface == nil {
			continue
		}
		if why := l.begun(t, iface); why != "" {
			return l.called(call, fn) + " is outside the package the check reads, and is given " + types.ExprString(arg) + ", a " + types.TypeString(t, l.qualify) + "; " + why
		}
	}
	return ""
}

// followable reports whether the check can run the function f that a call
// of fn is given. It refuses where it cannot.
func (l *lowerer) followable(call *ast.CallExpr, fn *types.Func, f ast.Expr) bool {
	name := l.unfollowed(f, nil)
	if name == "" {
		return true
	}
	given := types.ExprString(f)
	if name != given {
		given += ", which may hold " + name
	}
	l.refuse(call.Pos(), "%s is given %s, and the check runs a function given to %s only where it is a function literal or a function of the package with no stub: wrap it in a function literal, or add a stub for it, %s, to the scenario's Stubs", l.called(call, fn), given, l.calleeName(fn), quote(l.calleeName(fn)))
	return false
}

// runnable reports whether the check can run each function the value f may
// hold, and knows them all.
func (l *lowerer) runnable(f ast.Expr) bool {
	_, unknown := l.sources(f, map[types.Object]bool{})
	return unknown == "" && l.unfollowed(f, nil) == ""
}

// unfollowed names a function the value f may hold that the check cannot
// run, or gives "": each function the code sets it to must be a function
// literal, or a function or method of the package with no stub. Where the
// check cannot tell what f holds, the call through it refuses, saying why.
func (l *lowerer) unfollowed(f ast.Expr, sortElem types.Type) string {
	found, why := l.sources(f, map[types.Object]bool{})
	if why != "" {
		return ""
	}
	for _, c := range found {
		if c.lit != nil {
			continue
		}
		if c.fn != nil && l.stubFor(c.fn) == nil && l.pkg.hasBody(c.fn) {
			continue
		}
		// A method expression runs as the call on its first argument does;
		// see methodexprs.go.
		if l.callsOnFirst(c) {
			continue
		}
		// A stored cmp.Compare runs through the value so a nil or
		// reassigned comparison still takes its own branch.
		if sortElem != nil && c.fn != nil && packagePath(c.fn.Pkg()) == "cmp" && c.fn.Name() == "Compare" {
			if l.ordered(sortElem) && l.instanceStub(&ast.CallExpr{Fun: f}, c.fn, c.target) == nil {
				continue
			}
		}
		return c.name
	}
	return ""
}

// runOn runs the function held in the slot callee, which the code wrote as
// f, on the values in the slots args, spelled as names, as a call through
// a value does, and gives its one result.
func (l *lowerer) runOn(call *ast.CallExpr, f ast.Expr, callee string, args, names []string) string {
	if keys := l.runFor(call, f, callee, args, names); len(keys) == 1 {
		return read(keys[0])
	}
	return "FALSE"
}

// runFor runs the function as runOn does, and gives the slots of its
// results.
func (l *lowerer) runFor(call *ast.CallExpr, f ast.Expr, callee string, args, names []string) []string {
	inner := &ast.CallExpr{Fun: f, Lparen: call.Lparen, Rparen: call.Rparen}
	fun := ast.Unparen(f)
	for i, arg := range args {
		given := &ast.Ident{NamePos: call.Args[0].Pos(), Name: names[i]}
		inner.Args = append(inner.Args, given)
		l.saveTemp(given, arg)
	}
	l.saveTemp(fun, callee)
	defer func() {
		for _, given := range inner.Args {
			delete(l.temps, given)
		}
		delete(l.temps, fun)
	}()
	l.callValue(inner)
	keys := l.results[inner]
	delete(l.results, inner)
	return keys
}
