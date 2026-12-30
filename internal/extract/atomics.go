package extract

import (
	"go/ast"
	"go/token"
	"go/types"

	"go.kenn.io/go2tla/internal/tla"
)

// An atomic operation is a synchronization point: another caller can run
// before it, and it reads and writes its value in one step. The typed
// atomics of sync/atomic, atomic.Int32, Int64, Uint32, Uint64 and Bool,
// hold their value as the plain integer or boolean. The functions, as
// atomic.AddInt64(&c.n, 1), work on a plain integer field. An
// atomic.Pointer[T] holds a *T as the model holds that pointer, so it reads
// only where the check reads a *T.

// atomicTypes are the typed atomics a scenario reads, and the value each
// holds.
var atomicTypes = map[string]types.Type{
	"sync/atomic.Int32":  types.Typ[types.Int32],
	"sync/atomic.Int64":  types.Typ[types.Int64],
	"sync/atomic.Uint32": types.Typ[types.Uint32],
	"sync/atomic.Uint64": types.Typ[types.Uint64],
	"sync/atomic.Bool":   types.Typ[types.Bool],
}

// atomicValue gives the type of value a typed atomic holds, or nil.
func (l *lowerer) atomicValue(t types.Type) types.Type {
	named, ok := types.Unalias(t).(*types.Named)
	if !ok || named.Obj().Pkg() == nil {
		return nil
	}
	name := packagePath(named.Obj().Pkg()) + "." + named.Obj().Name()
	if name == "sync/atomic.Pointer" && named.TypeArgs().Len() == 1 {
		return types.NewPointer(named.TypeArgs().At(0))
	}
	return atomicTypes[name]
}

// atomicMethod lowers a method of a typed atomic, called on receiver.
func (l *lowerer) atomicMethod(call *ast.CallExpr, fn *types.Func, receiver ast.Expr, embedded []int) {
	var p place
	ok := false
	switch {
	case len(embedded) > 0:
		p, ok = l.along(receiver, receiver, embedded)
	case l.cellPointer(l.info.TypeOf(receiver)):
		// Called through a pointer, as taken.CompareAndSwap where taken
		// is a *atomic.Bool, it works on the cell the pointer names.
		p, ok = l.readCell(receiver.Pos(), receiver), true
	default:
		p, ok = l.place(receiver)
	}
	if !ok || l.syncOnElement(call, p) {
		return
	}
	of := l.atomicValue(p.typ)
	if of == nil {
		// A pointer to a typed atomic, as a *atomic.Int64 field.
		l.refuse(call.Pos(), "%s is called on a %s, which a scenario check does not read yet: hold the atomic by value in the struct that uses it", types.ExprString(call.Fun), types.TypeString(p.typ, l.qualify))
		return
	}
	l.atomic(call, fn.Name(), p, of, call.Args)
}

// atomicFunction lowers a function of sync/atomic on a plain integer, as
// atomic.AddInt64(&c.n, 1). It reports false for a function it does not
// read.
func (l *lowerer) atomicFunction(call *ast.CallExpr, fn *types.Func) bool {
	var op string
	for _, prefix := range []string{"Load", "Store", "Add", "Swap", "CompareAndSwap"} {
		if len(fn.Name()) > len(prefix) && fn.Name()[:len(prefix)] == prefix {
			op = prefix
		}
	}
	if op == "" || len(call.Args) == 0 {
		return false
	}
	address, ok := ast.Unparen(call.Args[0]).(*ast.UnaryExpr)
	if !ok || address.Op != token.AND {
		l.refuse(call.Pos(), "%s takes the address of the value it works on, written &x, as a scenario check reads it", types.ExprString(call.Fun))
		return true
	}
	p, ok := l.place(address.X)
	if !ok || l.syncOnElement(call, p) {
		return true
	}
	if k, _ := l.kindOf(p.typ); k != integer {
		l.refuse(call.Pos(), "a scenario check reads %s on an integer, and this is a %s", types.ExprString(call.Fun), types.TypeString(p.typ, l.qualify))
		return true
	}
	l.atomic(call, op, p, p.typ, call.Args[1:])
	return true
}

// atomic lowers one atomic operation op on the value at p, of type of,
// with the arguments args. Its result, where it has one, is kept in a slot
// of the frame.
func (l *lowerer) atomic(call *ast.CallExpr, op string, p place, of types.Type, args []ast.Expr) {
	text := types.ExprString(call.Fun)
	if len(l.guards) > 0 {
		l.refuse(call.Pos(), "%s is on the right of && or ||, where a scenario check does not read it yet: call it on a line of its own", text)
		return
	}
	// The model holds every handle of another package's type the policy
	// made up as one value, so a compare-and-swap against one would swap
	// where Go's compares two handles and does not. This holds for a call
	// through a func value that holds the method too.
	if op == "CompareAndSwap" && l.handle(of) && len(args) > 0 && !l.info.value(args[0]).IsNil() {
		l.refuse(call.Pos(), "%s compares a %s with one that is not nil, and a scenario check holds the values another package gives of it as one: a scenario check reads a swap of one only against nil", text, types.TypeString(of, l.qualify))
		return
	}
	// Go evaluates the arguments before the operation, so they are kept
	// at the end of the step before it, as the object the value is in is.
	var given []string
	var clauses []string
	for _, arg := range args {
		value := l.carried(arg, of)
		if l.info.value(arg).Value != nil {
			given = append(given, value)
			continue
		}
		key := l.local("arg", of)
		clauses = append(clauses, write(key)+" = "+value)
		given = append(given, read(key))
	}
	if p.object != "" && !isLocal(p.object) {
		clauses = append(clauses, l.saveObject(&p, "at"))
	}
	if len(clauses) > 0 || len(l.checks) > 0 {
		l.update(call.Pos(), clauses...)
	}
	result := func(t types.Type) string {
		key := l.local("result", t)
		l.setResults(call, key)
		return key
	}
	value := p.read()
	var effect string
	switch op {
	case "Load":
		if len(given) == 0 {
			effect = write(result(of)) + " = " + value
		}
	case "Store":
		if len(given) == 1 {
			effect = "!" + p.path() + " = " + given[0]
		}
	case "Add":
		if len(given) == 1 {
			if b, ok := of.Underlying().(*types.Basic); ok && b.Info()&types.IsBoolean == 0 {
				sum := l.arithmetic(call.Pos(), token.ADD, of, value, given[0], nil)
				effect = "!" + p.path() + " = " + sum + ", " + write(result(of)) + " = " + sum
			}
		}
	case "Swap":
		if len(given) == 1 {
			effect = "!" + p.path() + " = " + given[0] + ", " + write(result(of)) + " = " + value
		}
	case "CompareAndSwap":
		if len(given) == 2 {
			swapped := result(types.Typ[types.Bool])
			l.knownSpans(call.Pos(), of, value)
			l.knownSpans(call.Pos(), of, given[0])
			effect = "!" + p.path() + " = IF " + value + " = " + given[0] + " THEN " + given[1] + " ELSE @, " + write(swapped) + " = (" + value + " = " + given[0] + ")"
		}
	}
	if effect == "" {
		l.refuse(call.Pos(), "a scenario check does not read %s: an atomic is read with Load, Store, Add, Swap and CompareAndSwap", text)
		return
	}
	// The checks of the operation, as a sum that leaves its type's range,
	// are part of its step. Setup runs alone, so there the operation is an
	// instruction like any other, with no point where another caller runs.
	l.syncStep(call.Pos(), l.stopAt(call, "atomic."+op, text), "", tla.Transition(l.next(), effect))
}

// atomicCall reports a call of a function of sync/atomic.
func (l *lowerer) atomicCall(call *ast.CallExpr) bool {
	fn := l.functionOf(call.Fun)
	return fn != nil && packagePath(fn.Pkg()) == "sync/atomic" && fn.Signature().Recv() == nil
}
