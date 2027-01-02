package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"strings"

	"go.kenn.io/go2tla/internal/oneway"
)

var errorMethods = types.Universe.Lookup("error").Type().Underlying().(*types.Interface)

// Marks returns the conditions Compile marked, or nil where it was not asked
// to.
func (p *Program) Marks() *oneway.Marks { return p.marks }

// marked makes the condition of an if, a for or a case without a tag record
// which way it goes.
func (l *lowerer) marked(e ast.Expr, cond string) string {
	// A constant can go only one way.
	if l.info.value(e).Value != nil {
		return cond
	}
	return l.markAt(e, types.ExprString(e), l.markKind(e), cond)
}

func (l *lowerer) markKind(e ast.Expr) oneway.Kind {
	x, ok := ast.Unparen(e).(*ast.BinaryExpr)
	if !ok || x.Op != token.NEQ && x.Op != token.EQL {
		return oneway.Plain
	}
	value := x.X
	switch {
	case l.info.value(x.Y).IsNil():
	case l.info.value(x.X).IsNil():
		value = x.Y
	default:
		return oneway.Plain
	}
	// An error may have a type of its own, as a *failure that is returned as an
	// error elsewhere.
	switch t := l.info.TypeOf(value); {
	case t == nil || !types.Implements(t, errorMethods):
		return oneway.Nil
	case x.Op == token.NEQ:
		return oneway.ErrNotNil
	}
	return oneway.ErrIsNil
}

// markedCase does it for one case of a switch with a tag, whose condition is
// that the two are equal.
func (l *lowerer) markedCase(sw *ast.SwitchStmt, e ast.Expr, cond string) string {
	kind := oneway.Plain
	if l.info.value(e).Value != nil {
		kind = oneway.ConstantCase
	}
	return l.markAt(e, types.ExprString(sw.Tag)+" == "+types.ExprString(e), kind, cond)
}

// markAt leaves out what is not the code under check: the test's own functions
// and stubs, and library source the check follows.
func (l *lowerer) markAt(e ast.Expr, text string, kind oneway.Kind, cond string) string {
	pos := l.position(e.Pos())
	if l.p.marks == nil || l.f.followed || l.pkg.Pkg != l.home.Pkg || strings.HasSuffix(pos.Filename, "_test.go") {
		return cond
	}
	return l.p.marks.Of(oneway.Condition{Pos: pos, Text: text, Kind: kind}, l.runsThrough(e), l.r.index == 0, cond)
}

// markedCallee makes the choice of the function a call through a value runs
// record whether any state makes it. body is nil where the check has none.
func (l *lowerer) markedCallee(body *ast.BlockStmt, name, cond string) string {
	if l.p.marks == nil || body == nil || l.f.followed || l.pkg.Pkg != l.home.Pkg {
		return cond
	}
	runs, ok := l.calleeCode[body]
	if !ok {
		c := &codeReader{l: l, calls: map[*ast.BlockStmt]bool{}}
		c.callee(body)
		runs = c.code
		l.calleeCode[body] = runs
	}
	return l.p.marks.Of(oneway.Condition{Pos: l.position(body.Pos()), Text: name, Kind: oneway.Callee}, oneway.Behind{True: runs, Any: runs}, l.r.index == 0, cond)
}

// tryCallee is tryCall for a function markedCallee marked.
func (l *lowerer) tryCallee(call *ast.CallExpr, body *ast.BlockStmt, run func()) string {
	defer func(outer *ast.BlockStmt) { l.picked = outer }(l.picked)
	l.picked = body
	return l.tryCall(call, run)
}

func declBody(d *ast.FuncDecl) *ast.BlockStmt {
	if d == nil {
		return nil
	}
	return d.Body
}

// candidateBody gives the body in the package that a candidate runs, or nil.
func (l *lowerer) candidateBody(c candidate) *ast.BlockStmt {
	switch {
	case c.lit != nil:
		return c.lit.Body
	case c.fn != nil:
		return declBody(l.home.decls[c.fn.Origin()])
	}
	return nil
}
