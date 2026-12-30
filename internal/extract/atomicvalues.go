package extract

import (
	"go/ast"
	"go/types"
)

// Code passes an atomic's method as a func, as a worker gives its
// reporter w.reporting.Store to set its status with. The method value
// carries the address of the atomic, a field that then lives in a cell of
// its own (see fieldcells.go), and a call through the value is the atomic
// operation on that cell, one step as a direct call is.

// atomicOps are the methods of a typed atomic a method value may name.
var atomicOps = map[string]bool{"Load": true, "Store": true, "Add": true, "Swap": true, "CompareAndSwap": true}

// atomicMethodField returns the field captured by a typed atomic method
// value x.f.M, excluding direct calls and method expressions.
func (l *lowerer) atomicMethodField(sel *ast.SelectorExpr, stack []ast.Node) *types.Var {
	s := l.pkg.Info.Selections[sel]
	if s == nil || s.Kind() != types.MethodVal || len(s.Index()) > 1 {
		return nil
	}
	fn, ok := s.Obj().(*types.Func)
	if !ok || !atomicOps[fn.Name()] || fn.Pkg() == nil || fn.Pkg().Path() != "sync/atomic" {
		return nil
	}
	if l.atomicValue(l.info.TypeOf(sel.X)) == nil {
		return nil
	}
	// A call of it, also as (x.f.M)(), is a direct call.
	if i := pastParens(stack); i >= 0 {
		if call, isCall := stack[i].(*ast.CallExpr); isCall && ast.Unparen(call.Fun) == ast.Expr(sel) {
			return nil
		}
	}
	return selectedField(l.pkg.Info, sel.X)
}

// atomicType reports a candidate that is a typed atomic's operation
// made into a value, and gives the atomic's type.
func (c candidate) atomicType(l *lowerer) types.Type {
	if c.fn == nil || !c.method || c.fn.Pkg() == nil || c.fn.Pkg().Path() != "sync/atomic" || !atomicOps[c.fn.Name()] {
		return nil
	}
	recv := recvType(c.fn)
	if recv == nil || l.atomicValue(recv) == nil {
		return nil
	}
	return recv
}

// runAtomicValue runs a call through a value that holds a typed atomic's
// operation: the operation on the cell the value carries. A value made on
// a nil pointer to an atomic stops the program where it is called, as Go
// does, and as a direct call on that pointer does.
func (l *lowerer) runAtomicValue(call *ast.CallExpr, c candidate, value string) {
	of := c.atomicType(l)
	recv := funcCapture(value, 0)
	l.checkNil(call.Pos(), recv)
	l.halts(call.Pos(), recv+` \notin DOMAIN s.h`, types.ExprString(call.Fun)+" holds a method of an atomic a call of another package made, which the check does not hold,")
	p := l.cellPlace(recv, of)
	l.atomic(call, c.fn.Name(), p, l.atomicValue(of), call.Args)
}
