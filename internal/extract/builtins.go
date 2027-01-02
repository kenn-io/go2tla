package extract

import (
	"go/ast"
	"go/types"

	"go.kenn.io/go2tla/internal/tla"
)

// copied reads copy(dst, src): the first min(len(dst), len(src)) elements of
// src are written over those of dst, in the array dst shares, and the call
// gives how many. Go copies as if through a buffer, so dst and src may share
// an array: every value is read before any is written. src may be a string
// where dst is a []byte, and gives its bytes.
func (l *lowerer) copied(call *ast.CallExpr) bool {
	if len(call.Args) != 2 {
		return false
	}
	st := l.sliceOf(call.Args[0])
	if st == nil || !l.held(call.Pos(), l.info.TypeOf(call.Args[0]), types.ExprString(call.Args[0])) {
		return false
	}
	if len(l.guards) > 0 {
		l.refuse(call.Pos(), "%s is on the right of && or || where a scenario check does not read it yet. This is a limit of the tool, not something to change in the code", types.ExprString(call))
		return true
	}
	if l.copies(call.Args[1].Pos(), st.Elem(), "the elements of "+types.ExprString(call.Args[1])) {
		return true
	}
	dst := l.expr(call.Args[0])
	var add string
	if isString(l.info.TypeOf(call.Args[1])) {
		add, _ = l.bytesOf(call.Args[1])
	} else {
		add = elementsOf(l.expr(call.Args[1]))
	}
	key := l.local("copied", types.Typ[types.Int])
	next := l.next()
	l.emit(call.Pos(), "LET dst == "+dst+" add == "+add+" m == IF dst.n < Len(add) THEN dst.n ELSE Len(add)\n"+
		"    IN IF m = 0 THEN "+tla.Transition(next, write(key)+" = 0")+"\n"+
		"       ELSE "+tla.Transition(next, "!.h[dst.a]."+ArrayElements+" = [k \\in DOMAIN @ |-> IF dst.o < k /\\ k <= dst.o + m THEN add[k - dst.o] ELSE @[k]]", write(key)+" = m"))
	l.setResults(call, key)
	return true
}

// cleared reads clear(s) of a slice: each of its elements takes its zero
// value, in the array s shares. A nil slice has none.
func (l *lowerer) cleared(call *ast.CallExpr, st *types.Slice) bool {
	if !l.held(call.Pos(), st.Elem(), types.ExprString(call.Args[0])) {
		return true
	}
	sl := l.expr(call.Args[0])
	next := l.next()
	l.emit(call.Pos(), "LET cleared == "+sl+"\n"+
		"    IN IF cleared.n = 0 THEN "+tla.Transition(next)+"\n"+
		"       ELSE "+tla.Transition(next, fillElements("cleared", l.zero(st.Elem()))))
	return true
}
