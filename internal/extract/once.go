package extract

import (
	"go/ast"
	"go/types"
	"strconv"
	"strings"

	"go.kenn.io/go2tla/internal/tla"
)

// A sync.Once holds where it is, as an integer in the place it is
// declared: 0 before any caller calls Do, 1 while one runs its function, and
// 2 once that function has returned. Do is a synchronization point. The
// first caller to reach it runs the function, a caller that comes while it
// runs waits until it returns, and a caller that comes after goes on at
// once. A Once is a WaitGroup to the rest of the lowerer: held in its place,
// read only through its methods, never copied, and found through a pointer
// as a WaitGroup is.

// once lowers a call on a sync.Once.
func (l *lowerer) once(call *ast.CallExpr, method string, receiver ast.Expr, embedded []int) {
	if method != "Do" || len(call.Args) != 1 {
		l.refuse(call.Pos(), "a scenario check does not read sync.Once.%s", method)
		return
	}
	p, ok := l.syncPlace(call, receiver, embedded, waitGroup)
	if !ok {
		return
	}
	end := l.beginOnce(call, p, "Once.Do")
	// A panic in the function leaves the Once done in Go, which a recover
	// past it does not see here.
	defer l.unrecovered(len(l.r.instrs)+1, "a function sync.Once runs")()
	l.onceBody(&ast.CallExpr{Fun: call.Args[0], Lparen: call.Args[0].End(), Rparen: call.Args[0].End()})
	// The function returned: the callers that wait go on. Nothing can see
	// this before the next synchronization point, so it ends no step.
	l.update(call.Rparen, "!"+p.path()+" = 2")
	l.mark(end)
}

// beginOnce starts the first call of the function. Later callers wait
// until it returns, then skip to the label the caller marks after saving
// any results and setting the state to done.
func (l *lowerer) beginOnce(call *ast.CallExpr, p place, kind string) int {
	run, end := l.label(), l.label()
	state := p.read()
	start := tla.Transition(at(run), "!"+p.path()+" = 1")
	skip := tla.Transition(at(end))
	stop := l.methodStop(call, kind)
	guard := state + " # 1"
	if stop == nil {
		// Setup can encounter an unfinished Once only by reentering it.
		skip = tla.If(state+" = 2", skip, l.setupBlocked(call.Pos()))
		guard = ""
	}
	l.syncStep(call.Pos(), stop, guard, tla.If(state+" = 0", start, skip))
	l.mark(run)
	return end
}

// syncOnce lowers a call of sync.Once's Do, sync.OnceFunc, OnceValue or
// OnceValues, and reports false for any other call.
func (l *lowerer) syncOnce(call *ast.CallExpr, fn *types.Func, receiver ast.Expr, embedded []int) bool {
	if recv := fn.Signature().Recv(); recv != nil {
		named, _ := receiverOf(recv)
		if !isNamed(named, "sync", "Once") {
			return false
		}
		l.once(call, fn.Name(), receiver, embedded)
		return true
	}
	if !l.isOnceFunc(fn) {
		return false
	}
	l.makeOnceFunc(call, fn)
	return true
}

// A function sync.OnceFunc, OnceValue or OnceValues makes is a function
// value that carries an object of its own and the function it wraps:
// <<"sync.OnceFunc at place", object, function>>. The object
// is [o |-> state, r |-> results], with the state of a sync.Once and the
// results the function returned, which every later call gives back. The
// function value is named by the place of the call that made it, so a call
// through a value finds it as it finds a function literal.

// isOnceFunc reports sync.OnceFunc, OnceValue and OnceValues.
func (l *lowerer) isOnceFunc(fn *types.Func) bool {
	if fn == nil || packagePath(fn.Pkg()) != "sync" || fn.Signature().Recv() != nil {
		return false
	}
	switch fn.Name() {
	case "OnceFunc", "OnceValue", "OnceValues":
		return true
	}
	return false
}

// onceName names the function a call of sync.OnceFunc makes.
func (l *lowerer) onceName(call *ast.CallExpr, fn *types.Func) string {
	return "sync." + fn.Name() + " at " + l.position(call.Pos()).String()
}

// makeOnceFunc lowers a call of sync.OnceFunc, OnceValue or OnceValues.
func (l *lowerer) makeOnceFunc(call *ast.CallExpr, fn *types.Func) {
	if len(call.Args) != 1 {
		return
	}
	made, ok := l.info.TypeOf(call).Underlying().(*types.Signature)
	if !ok {
		l.refuse(call.Pos(), "the type check did not resolve what %s makes", types.ExprString(call.Fun))
		return
	}
	if !l.canAllocate(call.Fun) {
		return
	}
	var results []string
	for v := range made.Results().Variables() {
		if !l.held(call.Pos(), v.Type(), "a result of "+types.ExprString(call.Fun)) {
			return
		}
		results = append(results, l.zero(v.Type()))
	}
	wrapped := l.expr(call.Args[0])
	object := l.local("once", types.Typ[types.String])
	l.objectAt(call.Pos(), object, "[o |-> 0, r |-> <<"+strings.Join(results, ", ")+">>]", "sync."+fn.Name(), made)
	key := l.local("result", made)
	l.update(call.Pos(), write(key)+" = "+funcValue(l.onceName(call, fn), []string{read(object), wrapped}))
	l.setResults(call, key)
}

// onceCandidate gives the function a call of sync.OnceFunc, OnceValue or
// OnceValues makes, where x is one.
func (l *lowerer) onceCandidate(x *ast.CallExpr, fn *types.Func) ([]candidate, bool) {
	// sync.OnceValue[int](load) names its type arguments.
	switch ast.Unparen(x.Fun).(type) {
	case *ast.IndexExpr, *ast.IndexListExpr:
		fn = l.functionOf(unindexed(x.Fun))
	}
	if !l.isOnceFunc(fn) || len(x.Args) != 1 {
		return nil, false
	}
	sig, ok := l.info.TypeOf(x).Underlying().(*types.Signature)
	if !ok {
		return nil, false
	}
	return []candidate{{name: l.onceName(x, fn), once: x, sig: sig}}, true
}

// runOnce runs a function sync.OnceFunc, OnceValue or OnceValues made,
// which value holds, as Do runs its function: the first caller runs the
// wrapped function, a caller that comes while it runs waits, and every
// call gives the results the wrapped function returned.
func (l *lowerer) runOnce(call *ast.CallExpr, c candidate, value string) {
	wrapped := c.once.Args[0]
	object := funcCapture(value, 0)
	state := place{object: object, field: `["o"]`}
	end := l.beginOnce(call, state, "sync.OnceFunc")
	defer l.unrecovered(len(l.r.instrs)+1, "a function sync.Once runs")()
	// The wrapped function is the one the value carries, called as a call
	// through a value whose functions are the ones the code wraps.
	inner := l.local("callee", l.info.TypeOf(wrapped))
	l.update(call.Pos(), write(inner)+" = "+funcCapture(value, 1))
	saved, had := l.temps[ast.Unparen(wrapped)]
	l.saveTemp(ast.Unparen(wrapped), inner)
	runs := &ast.CallExpr{Fun: wrapped, Lparen: call.Lparen, Rparen: call.Rparen}
	if fn := l.functionOf(unindexed(c.once.Fun)); fn == nil || !exactSync(fn) {
		l.approximate(call)
	}
	l.onceBody(runs)
	if had {
		l.temps[ast.Unparen(wrapped)] = saved
	} else {
		delete(l.temps, ast.Unparen(wrapped))
	}
	var kept []string
	for _, key := range l.results[runs] {
		kept = append(kept, read(key))
	}
	l.update(call.Rparen, "!"+state.path()+" = 2", "!.h["+object+`]["r"] = <<`+strings.Join(kept, ", ")+">>")
	l.mark(end)
	var outs []string
	var clauses []string
	for i := range c.sig.Results().Len() {
		key := l.local("result", c.sig.Results().At(i).Type())
		outs = append(outs, key)
		clauses = append(clauses, write(key)+" = s.h["+object+`]["r"][`+strconv.Itoa(i+1)+"]")
	}
	if len(clauses) > 0 {
		l.update(call.Rparen, clauses...)
	}
	l.setResults(call, outs...)
}

func (l *lowerer) onceBody(call *ast.CallExpr) {
	outer := l.inOnce
	l.inOnce = true
	l.callValue(call)
	l.inOnce = outer
}
