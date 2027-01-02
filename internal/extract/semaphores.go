package extract

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"

	"go.kenn.io/go2tla/internal/tla"
)

// A semaphore.Weighted of golang.org/x/sync/semaphore is made by
// semaphore.NewWeighted(n) and kept as the pointer it gives. It is an
// object in the heap that holds its size z and how much of it is held, c.
//
// Acquire and TryAcquire take a weight of 1. Go serves waiters in the
// order they came, so a waiter for a large weight keeps a later small one
// waiting, which a model that only counts would let through. With every
// weight 1 the order changes only which waiter goes first, and the model
// takes each. A weight other than 1 is refused.
//
// Acquire is a synchronization point that waits until a slot is free and
// takes it. Its context is one the library made, which in the model is
// never done, so Acquire returns nil. TryAcquire takes a free slot at once
// and reports true, or reports false. Release gives back what it is told
// to, and giving back more than is held stops the program, as in Go.

// semaphoreSite is the name of a place that makes a semaphore.Weighted, in
// an object's identity.
const semaphoreSite = "*semaphore.Weighted"

// isNewWeighted reports a call of semaphore.NewWeighted.
func (l *lowerer) isNewWeighted(fn *types.Func) bool {
	return fn.Pkg() != nil && fn.Signature().Recv() == nil && packagePath(fn.Pkg())+"."+fn.Name() == "golang.org/x/sync/semaphore.NewWeighted"
}

// newSemaphore lowers semaphore.NewWeighted(n).
func (l *lowerer) newSemaphore(call *ast.CallExpr) {
	if len(call.Args) != 1 {
		return
	}
	if len(l.guards) > 0 {
		l.refuse(call.Pos(), "semaphore.NewWeighted makes an object on the right of && or ||, which a scenario check does not read yet: call it on a line of its own")
		return
	}
	size := l.numericAs(call.Args[0], types.Typ[types.Int64])
	key := l.local("semaphore", l.info.TypeOf(call))
	l.objectAt(call.Pos(), key, "[z |-> "+size+", c |-> 0]", semaphoreSite, nil)
	l.setResults(call, key)
}

// semaphore lowers Acquire, TryAcquire or Release on a *semaphore.Weighted.
func (l *lowerer) semaphore(call *ast.CallExpr, method string, receiver ast.Expr) {
	text := types.ExprString(call.Fun)
	if len(l.guards) > 0 {
		l.refuse(call.Pos(), "%s is on the right of && or ||, where a scenario check does not read it yet: call it on a line of its own", text)
		return
	}
	var weight ast.Expr
	switch method {
	case "Acquire":
		if len(call.Args) != 2 {
			return
		}
		weight = call.Args[1]
	case "TryAcquire", "Release":
		if len(call.Args) != 1 {
			return
		}
		weight = call.Args[0]
	default:
		l.refuse(call.Pos(), "a scenario check does not read semaphore.Weighted.%s", method)
		return
	}
	if method != "Release" {
		if v := l.info.value(weight).Value; v == nil || constant.Compare(v, token.NEQ, constant.MakeInt64(1)) {
			l.refuse(call.Pos(), "%s takes a weight other than 1, and Go serves the waiters of a semaphore in the order they came, which a scenario check follows only where each takes 1. A weight other than the constant 1 is not supported yet; wrap the call in a function of the package and stub that function", text)
			return
		}
	}
	if method == "Acquire" {
		ctx := l.value(call.Args[0], l.info.TypeOf(call.Args[0]))
		l.halts(call.Pos(), boxedType(ctx)+" # "+quote(contextTag.tag), "the context is of a type the check does not read,")
	}
	// The semaphore and the weight are read before the call, as Go reads
	// them; a deferred call has them from its defer statement. A nil
	// semaphore stops the program.
	var sem string
	if kept, deferred := l.temps[ast.Unparen(call.Fun)]; deferred {
		sem = read(kept)
		l.checkNil(call.Pos(), sem)
	} else {
		var ok bool
		if sem, ok = l.pointee(receiver); !ok {
			return
		}
	}
	held := l.local("semaphore", l.info.TypeOf(receiver))
	weighs := l.local("weight", types.Typ[types.Int64])
	l.update(call.Pos(), write(held)+" = "+sem, write(weighs)+" = "+l.value(weight, types.Typ[types.Int64]))
	sem, n := read(held), read(weighs)
	object := "s.h[" + sem + "]"
	stop := l.methodStop(call, "semaphore.Weighted."+method)
	next := l.next()
	free := object + ".c + " + n + " <= " + object + ".z"
	if l.wides() {
		// Only the size may be past 32 bits: what is held is a count.
		free = "~GoIntLess(" + object + ".z, " + object + ".c + " + n + ")"
	}
	switch method {
	case "Acquire":
		result := l.local("result", types.Universe.Lookup("error").Type())
		l.setResults(call, result)
		effect := tla.Transition(next, "!.h["+sem+"].c = @ + "+n, write(result)+" = "+nilBox)
		l.syncStep(call.Pos(), stop, free, effect)
	case "TryAcquire":
		result := l.local("result", types.Typ[types.Bool])
		l.setResults(call, result)
		took := tla.Transition(next, "!.h["+sem+"].c = @ + "+n, write(result)+" = TRUE")
		failed := tla.Transition(next, write(result)+" = FALSE")
		effect := tla.If(free, took, failed)
		l.syncStep(call.Pos(), stop, "", effect)
	case "Release":
		failure := l.syncPanic(call, "panic: semaphore: released more than held")
		release := tla.Transition(next, "!.h["+sem+"].c = @ - "+n)
		effect := tla.If(object+".c - "+n+" < 0", failure, release)
		l.syncStep(call.Pos(), stop, "", effect)
	}
}
