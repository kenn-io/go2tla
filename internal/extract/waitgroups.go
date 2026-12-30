package extract

import (
	"go/ast"
	"go/types"

	"go.kenn.io/go2tla/internal/tla"
)

// A sync.WaitGroup holds its count, as an integer in the place it is
// declared, and is read only through its methods. Add and Done are
// synchronization points that change the count, and Wait is one that waits
// until the count is zero. A count below zero stops the program, as in Go.

// waitGroup lowers a call on a sync.WaitGroup. Go is Add(1) and a
// goroutine that runs its function and then calls Done.
func (l *lowerer) waitGroup(call *ast.CallExpr, method string, receiver ast.Expr, embedded []int) {
	delta := ""
	switch method {
	case "Add":
		if len(call.Args) != 1 {
			return
		}
		delta = l.value(call.Args[0], types.Typ[types.Int])
	case "Done":
		delta = "-1"
	case "Go":
		if len(call.Args) != 1 {
			return
		}
		delta = "1"
	case "Wait":
	default:
		l.refuse(call.Pos(), "a scenario check does not read sync.WaitGroup.%s", method)
		return
	}
	p, ok := l.syncPlace(call, receiver, embedded, waitGroup)
	if !ok {
		return
	}
	if method == "Go" && p.object == "" {
		l.refuse(call.Pos(), "%s starts a goroutine on a WaitGroup it cannot reach: hold the WaitGroup in a struct, or in a variable a goroutine captures", types.ExprString(call.Fun))
		return
	}
	stop := l.methodStop(call, "WaitGroup."+method)
	if method == "Wait" {
		l.syncStep(call.Pos(), stop, p.read()+" = 0", tla.Transition(l.next()))
		return
	}
	failure := l.syncPanic(call, "sync: negative WaitGroup counter")
	updated := tla.Transition(l.next(), "!"+p.path()+" = count")
	change := "LET count == " + p.read() + " + " + delta + " IN IF count < 0 THEN " + failure + " ELSE " + updated
	l.syncStep(call.Pos(), stop, "", change)
	if method == "Go" {
		run := &ast.CallExpr{Fun: call.Args[0], Lparen: call.Args[0].End(), Rparen: call.Args[0].End()}
		l.launch(call, run, &waitFor{object: p.object, field: p.field})
	}
}

// isWaitGroupType reports a sync.WaitGroup.
func (l *lowerer) isWaitGroupType(t types.Type) bool {
	k, _ := l.kindOf(t)
	return k == waitGroup
}

// An errgroup.Group is a WaitGroup with the first error its functions
// return and a limit on how many run at once: [n |-> count, e |-> first
// error, m |-> limit], where -1 is no limit, as SetLimit(-1) sets. Go waits
// while the limit is reached, and the goroutine it starts keeps the error
// its function returns where none is kept yet. Wait waits until the count
// is zero and gives the first error.

// errGroupZero is the zero errgroup.Group.
var errGroupZero = "[n |-> 0, e |-> " + nilBox + ", m |-> -1]"

// errGroup lowers a call on an errgroup.Group.
func (l *lowerer) errGroup(call *ast.CallExpr, method string, receiver ast.Expr, embedded []int) {
	switch method {
	case "Go", "Wait", "SetLimit":
	default:
		l.refuse(call.Pos(), "a scenario check does not read errgroup.Group.%s yet", method)
		return
	}
	if method != "Wait" && len(call.Args) != 1 {
		return
	}
	limit := ""
	if method == "SetLimit" {
		limit = l.value(call.Args[0], types.Typ[types.Int])
	}
	p, ok := l.syncPlace(call, receiver, embedded, waitGroup)
	if !ok {
		return
	}
	if method == "Go" && p.object == "" {
		l.refuse(call.Pos(), "%s starts a goroutine on a group it cannot reach: hold the group in a struct, or in a variable a goroutine captures", types.ExprString(call.Fun))
		return
	}
	stop := l.methodStop(call, "errgroup.Group."+method)
	count, first, most := p.read()+`["n"]`, p.read()+`["e"]`, p.read()+`["m"]`
	switch method {
	case "SetLimit":
		// Go stops the program where goroutines of the group still run.
		failure := l.syncPanic(call, "errgroup: modify limit while goroutines in the group are still active")
		effect := tla.If(count+" # 0", failure, tla.Transition(l.next(), "!"+p.path()+`["m"] = `+limit))
		l.syncStep(call.Pos(), stop, "", effect)
	case "Wait":
		key := l.local("result", types.Universe.Lookup("error").Type())
		l.setResults(call, key)
		l.syncStep(call.Pos(), stop, count+" = 0", tla.Transition(l.next(), write(key)+" = "+first))
	case "Go":
		free := "(" + most + " < 0 \\/ " + count + " < " + most + ")"
		l.syncStep(call.Pos(), stop, free, tla.Transition(l.next(), "!"+p.path()+`["n"] = @ + 1`))
		run := &ast.CallExpr{Fun: call.Args[0], Lparen: call.Args[0].End(), Rparen: call.Args[0].End()}
		l.launch(call, run, &waitFor{object: p.object, field: p.field + `["n"]`, err: p.field + `["e"]`})
	}
}
