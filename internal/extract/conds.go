package extract

import (
	"go/ast"
	"go/token"
	"go/types"

	"go.kenn.io/go2tla/internal/tla"
)

// A sync.Cond is made by sync.NewCond(&x.mu), where x points to a struct
// and mu is a sync.Mutex field of it. It is an object in the heap that
// names its mutex, the object o and the field f, and holds q, the callers
// that wait on it and have not been woken.
//
// Wait is two synchronization points, as in Go: it adds the caller to q
// and lets go of the mutex, and later, once a Signal or Broadcast has
// taken the caller out of q, it takes the mutex again. Signal wakes any
// one waiter, which covers the one Go wakes. Broadcast wakes all of them.

// condSite is the name of a place that makes a sync.Cond, in an object's
// identity. No Go type has it as its name.
const condSite = "*sync.Cond"

// newCond lowers sync.NewCond(&x.mu).
func (l *lowerer) newCond(call *ast.CallExpr) {
	l.setResults(call)
	address, ok := ast.Unparen(call.Args[0]).(*ast.UnaryExpr)
	var field *ast.SelectorExpr
	if ok && address.Op == token.AND {
		field, _ = ast.Unparen(address.X).(*ast.SelectorExpr)
	}
	var sel *types.Selection
	pointer := false
	if field != nil {
		sel = l.selection(field)
		_, pointer = l.info.TypeOf(field.X).Underlying().(*types.Pointer)
	}
	if sel == nil || sel.Kind() != types.FieldVal || len(sel.Index()) != 1 || !pointer || !l.isMutex(sel.Obj().Type()) || isRWMutex(sel.Obj().Type()) {
		l.refuse(call.Pos(), "a scenario check reads sync.NewCond(&x.mu), where x points to a struct and mu is a sync.Mutex field of it")
		return
	}
	object, ok := l.pointee(field.X)
	if !ok {
		return
	}
	if len(l.guards) > 0 {
		l.refuse(call.Pos(), "sync.NewCond makes an object on the right of && or ||, which a scenario check does not read yet: call it on a line of its own")
		return
	}
	key := l.local("cond", l.info.TypeOf(call))
	cond := "[o |-> " + object + ", f |-> " + quote(sel.Obj().Name()) + ", q |-> {}]"
	l.objectAt(call.Pos(), key, cond, condSite, nil)
	l.setResults(call, key)
}

// cond lowers Wait, Signal or Broadcast on a *sync.Cond.
func (l *lowerer) cond(call *ast.CallExpr, method string, receiver ast.Expr) {
	text := types.ExprString(call.Fun)
	switch {
	case l.r.index == 0:
		l.refuse(call.Pos(), "%s: Setup runs alone, before any caller, and a scenario check does not read a sync.Cond there", text)
		return
	case len(l.guards) > 0:
		l.refuse(call.Pos(), "%s is on the right of && or ||, where a scenario check does not read it yet: call it on a line of its own", text)
		return
	}
	if _, pointer := l.info.TypeOf(receiver).Underlying().(*types.Pointer); !pointer {
		l.refuse(call.Pos(), "a scenario check reads a sync.Cond through the pointer sync.NewCond gives: keep that pointer in the struct")
		return
	}
	// The cond is found at the end of the step before the call, as a lock
	// is, and a nil one stops the program.
	c, ok := l.pointee(receiver)
	if !ok {
		return
	}
	key := l.local("cond", l.info.TypeOf(receiver))
	l.update(call.Pos(), write(key)+" = "+c)
	c = read(key)
	me := "s.me"
	cond := "s.h[" + c + "]"
	lock := ".h[" + cond + ".o][" + cond + ".f]"
	mutex := "s" + lock
	stop := l.stopAt(call, "Cond."+method, text)
	next := l.next()
	switch method {
	case "Wait":
		l.unlock(call, stop, mutex+` = ""`, unlockedMutex,
			"!.h["+c+"].q = @ \\cup {"+me+"}", "!"+lock+` = ""`)
		// Woken, the caller takes the mutex back when it is free.
		free := me + " \\notin " + cond + ".q /\\ " + mutex + ` = ""`
		l.syncStep(call.Pos(), stop, free, tla.Transition(l.next(), "!"+lock+" = "+me))
	case "Signal":
		wake := tla.Choices(next, "w", cond+".q", "!.h["+c+"].q = @ \\ {w}")
		signal := tla.If(cond+".q = {}", tla.Transition(next), wake)
		l.syncStep(call.Pos(), stop, "", signal)
	case "Broadcast":
		l.syncStep(call.Pos(), stop, "", tla.Transition(next, "!.h["+c+"].q = {}"))
	default:
		l.refuse(call.Pos(), "a scenario check does not read sync.Cond.%s", method)
	}
}
