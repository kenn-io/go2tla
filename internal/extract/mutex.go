package extract

import (
	"go/ast"
	"go/types"

	"go.kenn.io/go2tla/internal/tla"
)

const unlockedMutex = "sync: unlock of unlocked mutex"

// Every lock call ends the preceding step. An RWMutex writer claims
// the lock before waiting for existing readers, keeping new readers out.
func (l *lowerer) mutex(call *ast.CallExpr, method string, receiver ast.Expr, embedded []int, rw bool) {
	p, ok := l.syncPlace(call, receiver, embedded, mutex)
	if !ok {
		return
	}
	kind, held, writer, readers := "Mutex.", p.read(), p.path(), "0"
	unlocked := unlockedMutex
	if rw {
		kind, held, writer, readers = "RWMutex.", held+".w", writer+".w", held+".r"
		unlocked = "sync: Unlock of unlocked RWMutex"
	}
	stop := l.methodStop(call, kind+method)
	if stop != nil && (method == "Lock" || method == "RLock") {
		stop.Lock = p.lockPlace()
		if rw {
			stop.Lock = p.lockPlace("w")
		}
	}
	next := l.next()
	free := held + ` = ""`
	setup := stop == nil
	switch {
	case method == "Lock":
		owner := "s.me"
		if setup {
			// Setup takes the lock in one step or halts.
			free += ` /\ ` + readers + " = 0"
			owner = quote(SetupOwner)
		}
		if rw && !setup {
			first, second := *stop, *stop
			first.Part, second.Part = 1, 2
			second.Lock = p.lockPlace("r")
			l.syncStep(call.Pos(), &first, free, tla.Transition(next, "!"+writer+" = "+owner))
			l.syncStep(call.Pos(), &second, readers+" = 0", tla.Transition(l.next()))
			return
		}
		l.syncStep(call.Pos(), stop, free, tla.Transition(next, "!"+writer+" = "+owner))
	case method == "Unlock":
		// Any caller may unlock a held mutex.
		l.unlock(call, stop, free, unlocked, "!"+writer+` = ""`)
	case rw && method == "RLock":
		l.syncStep(call.Pos(), stop, free, tla.Transition(next, "!"+p.path()+".r = @ + 1"))
	case rw && method == "RUnlock":
		l.unlock(call, stop, readers+" = 0", "sync: RUnlock of unlocked RWMutex", "!"+p.path()+".r = @ - 1")
	case setup:
		l.refuse(call.Pos(), "%s: Setup runs alone, before any caller, and a scenario check does not read %s there", types.ExprString(call.Fun), method)
	case method == "TryLock":
		if rw {
			free += ` /\ ` + readers + " = 0"
		}
		l.tryLock(call, stop, free, "!"+writer+" = s.me")
	case rw && method == "TryRLock":
		l.tryLock(call, stop, free, "!"+p.path()+".r = @ + 1")
	case rw:
		l.refuse(call.Pos(), "a scenario check does not read sync.RWMutex.%s: lock with Lock or RLock", method)
	default:
		l.refuse(call.Pos(), "a scenario check does not read sync.Mutex.%s", method)
	}
}

func (l *lowerer) unlock(call *ast.CallExpr, stop *Stop, invalid, message string, writes ...string) {
	failure := "{[s EXCEPT !.f = " + quote(message) + "]}"
	if stop == nil {
		failure = l.syncPanic(call, message)
	}
	l.syncStep(call.Pos(), stop, "", tla.If(invalid, failure, tla.Transition(l.next(), writes...)))
}

// TryLock and TryRLock can fail even when the lock is free. Each
// outcome records the result and advances to the same instruction.
func (l *lowerer) tryLock(call *ast.CallExpr, stop *Stop, free, take string) {
	key := l.local("locked", types.Typ[types.Bool])
	l.setResults(call, key)
	next := l.next()
	failed := tla.Transition(next, write(key)+" = FALSE")
	took := tla.Transition(next, take, write(key)+" = TRUE")
	l.syncStep(call.Pos(), stop, "", failed+` \cup `+tla.If(free, took, "{}"))
}
