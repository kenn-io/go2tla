package extract

import (
	"go/ast"
	"go/token"
	"go/types"
)

// origins says where the values of a scenario come from. The lowering
// records each one where it emits the operation. One call can run several
// functions, and one function can run for several calls, so nothing read
// from the syntax afterwards says which of them the model approximated.
//
// The record covers the whole scenario. Callers, goroutines and rules share
// the heap, and whether a caller finishes can depend on a sample too.
type origins struct {
	// followed is the first call read from library source and its place, or
	// "".
	followed string
	// approximate is the first operation the model approximates, or "", and
	// at is its place.
	approximate string
	at          token.Pos
}

// approximate records a call or a variable whose value or effect may differ
// from Go's: a sample, or a library call the model gives a meaning of its own.
// The functions that make up values, choose, outsideValues and sample, record
// it themselves. anyValues does not, because it also only tells whether a type
// can be made up.
func (l *lowerer) approximate(e ast.Expr) {
	if l.origins.approximate != "" {
		return
	}
	l.origins.at = e.Pos()
	if call, ok := e.(*ast.CallExpr); ok {
		e = call.Fun
	}
	l.origins.approximate = types.ExprString(e)
}

// exactSync reports the sync calls with fixtures that hold the model to Go
// in a check that follows library source.
func exactSync(fn *types.Func) bool {
	if packagePath(fn.Pkg()) != "sync" {
		return false
	}
	recv := fn.Signature().Recv()
	if recv == nil {
		return fn.Name() == "OnceFunc"
	}
	t, _ := receiverOf(recv)
	return fn.Name() == "Do" && isNamed(t, "sync", "Once") || exclusiveLock(fn)
}

// emptyContext reports context.Background and context.TODO, whose contexts the
// model holds as Go does: no deadline, no values, a nil Done and a nil Err. It
// never ends a context, so one from WithCancel or WithTimeout is approximate.
// Comparing any two ends the check.
func emptyContext(fn *types.Func) bool {
	return packagePath(fn.Pkg()) == "context" && (fn.Name() == "Background" || fn.Name() == "TODO")
}

// exclusiveLock reports Lock and Unlock, but no lock for readers and no Try.
func exclusiveLock(fn *types.Func) bool {
	recv := fn.Signature().Recv()
	if recv == nil || fn.Name() != "Lock" && fn.Name() != "Unlock" {
		return false
	}
	t, _ := receiverOf(recv)
	return isNamed(t, "sync", "Mutex") || isNamed(t, "sync", "RWMutex")
}

// mixedOrigins refuses an approximate value that a followed one may meet.
const mixedOrigins = "cannot combine a followed value with a sampled or approximate value: %s is approximate, and the check follows %s: bind one of the calls"

func (l *lowerer) checkOrigins() {
	if l.origins.followed == "" || l.refusals > 0 {
		return
	}
	if l.oncePanic.IsValid() {
		l.refuse(l.oncePanic, "a function sync.Once runs may panic: bind the call before following library source")
		return
	}
	if l.origins.approximate != "" {
		l.refuse(l.origins.at, mixedOrigins, l.origins.approximate, l.origins.followed)
	}
	l.p.followed = l.origins.followed
}

// intrinsic lowers a call on a sync type or an atomic, whose meaning the
// model supplies, and reports whether it was one.
func (l *lowerer) intrinsic(call *ast.CallExpr, fn *types.Func, receiver ast.Expr, embedded []int) bool {
	if l.syncOnce(call, fn, receiver, embedded) {
		return true
	}
	if recv := fn.Signature().Recv(); recv != nil && !types.IsInterface(recv.Type()) {
		named, _ := receiverOf(recv)
		if k, _ := l.kindOf(named); k == mutex {
			l.mutex(call, fn.Name(), receiver, embedded, isRWMutex(named))
			return true
		} else if l.atomicValue(named) != nil {
			l.atomicMethod(call, fn, receiver, embedded)
			return true
		} else if k == waitGroup && isNamed(named, "golang.org/x/sync/errgroup", "Group") {
			l.errGroup(call, fn.Name(), receiver, embedded)
			return true
		} else if k == waitGroup {
			l.waitGroup(call, fn.Name(), receiver, embedded)
			return true
		} else if isNamed(named, "sync", "Cond") && len(embedded) == 0 {
			l.cond(call, fn.Name(), receiver)
			return true
		} else if isNamed(named, "golang.org/x/sync/semaphore", "Weighted") && len(embedded) == 0 {
			l.semaphore(call, fn.Name(), receiver)
			return true
		}
	}
	if l.isNewWeighted(fn) {
		l.newSemaphore(call)
		return true
	}
	if packagePath(fn.Pkg()) == "sync" && fn.Name() == "NewCond" && len(call.Args) == 1 {
		l.newCond(call)
		return true
	}
	return packagePath(fn.Pkg()) == "sync/atomic" && fn.Signature().Recv() == nil && l.atomicFunction(call, fn)
}
