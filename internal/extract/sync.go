package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"path/filepath"

	"go.kenn.io/go2tla/internal/tla"
)

// syncPlace fixes the receiver at the end of the step before the call.
// A mutex already in a local slot stays put. A group (including Once)
// may be reached through a pointer and must keep the object for later
// steps, even if the caller changes the slot.
func (l *lowerer) syncPlace(call *ast.CallExpr, receiver ast.Expr, embedded []int, k kind) (place, bool) {
	if len(l.guards) > 0 {
		l.refuse(call.Pos(), "%s is on the right of && or || where a scenario check does not read it yet. This is a limit of the tool, not something to change in the code", types.ExprString(call.Fun))
		return place{}, false
	}
	var pointer *types.Pointer
	if k == waitGroup {
		if t := l.info.TypeOf(receiver); t != nil {
			typ, _ := embeddedType(t, embedded)
			pointer, _ = typ.Underlying().(*types.Pointer)
		}
	}
	var p place
	var ok bool
	switch {
	case len(embedded) > 0 && pointer != nil:
		held := types.TypeString(pointer.Elem(), l.qualify)
		l.refuse(call.Pos(), "%s is a method of a *%s embedded in a struct, which a scenario check does not read yet: embed the %s itself, or name the field", types.ExprString(call.Fun), held, held)
		return place{}, false
	case len(embedded) > 0:
		p, ok = l.along(receiver, receiver, embedded)
	case pointer != nil:
		object, held := l.pointee(receiver)
		if !held {
			return place{}, false
		}
		p, ok = l.cellPlace(object, pointer.Elem()), true
	default:
		p, ok = l.place(receiver)
	}
	if !ok || l.syncOnElement(call, p) {
		return place{}, false
	}
	switch {
	case p.object != "" && k == waitGroup:
		l.update(call.Pos(), l.saveObject(&p, "group"))
	case p.object != "" && !isLocal(p.object):
		l.update(call.Pos(), l.saveObject(&p, "at"))
	case len(l.checks) > 0:
		l.update(call.Pos())
	}
	return p, true
}

// Setup runs before the actors. No other caller can unblock it.
func (l *lowerer) setupBlocked(pos token.Pos) string {
	return "GoHalt(s, " + quote("Setup runs alone, and it would wait here for good, at "+l.position(pos).String()) + ")"
}

// syncStep lets an actor wait at a synchronization point until the guard
// holds. Setup has no stop: it runs alone, so it takes the step at once
// or halts if it would have to wait. A call that can block twice reuses
// its stop, for example when an RWMutex writer waits for readers.
func (l *lowerer) syncStep(pos token.Pos, stop *Stop, guard, effect string) *instr {
	if stop == nil && guard != "" {
		effect = tla.If(guard, effect, l.setupBlocked(pos))
		guard = ""
	}
	in := l.emit(pos, effect)
	in.stop, in.guard = stop, guard
	return in
}

// Method calls show the receiver and method in a trace. Other operations
// supply their own text, such as the case that woke a select.
func (l *lowerer) methodStop(call *ast.CallExpr, kind string) *Stop {
	if l.r.index == 0 {
		return nil
	}
	return l.stopAt(call, kind, types.ExprString(call.Fun))
}

// stopAt describes a synchronization point. Only actors can be scheduled.
func (l *lowerer) stopAt(node ast.Node, kind, text string) *Stop {
	if l.r.index == 0 {
		return nil
	}
	// The file as it is on disk, whatever a line directive says.
	start, end := l.pkg.Fset.PositionFor(node.Pos(), false), l.pkg.Fset.PositionFor(node.End(), false)
	file, err := filepath.Abs(start.Filename)
	if err != nil {
		file = start.Filename
	}
	return &Stop{
		Actor: l.r.actor, Kind: kind, Text: text, Pos: l.position(node.Pos()),
		File: file, Start: start.Offset, End: end.Offset,
	}
}

// A panic inside a synchronization step can leave changes behind.
// Only checks that run before the step register a recoverable message.
func (l *lowerer) syncPanic(node ast.Node, message string) string {
	return "GoPanic(s, " + quote(message+l.panicLocation(node.Pos())) + ")"
}
