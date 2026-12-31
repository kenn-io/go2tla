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
	kind := oneway.Plain
	if x, ok := ast.Unparen(e).(*ast.BinaryExpr); ok && (l.nilError(x.X, x.Y) || l.nilError(x.Y, x.X)) {
		switch x.Op {
		case token.NEQ:
			kind = oneway.ErrNotNil
		case token.EQL:
			kind = oneway.ErrIsNil
		}
	}
	return l.markAt(e.Pos(), types.ExprString(e), kind, cond)
}

// markedCase does it for one case of a switch with a tag, whose condition is
// that the two are equal.
func (l *lowerer) markedCase(sw *ast.SwitchStmt, e ast.Expr, cond string) string {
	kind := oneway.Plain
	if l.info.value(e).Value != nil {
		kind = oneway.ConstantCase
	}
	return l.markAt(e.Pos(), types.ExprString(sw.Tag)+" == "+types.ExprString(e), kind, cond)
}

// markAt leaves out what is not the code under check: the test's own functions
// and stubs, and library source the check follows.
func (l *lowerer) markAt(at token.Pos, text string, kind oneway.Kind, cond string) string {
	pos := l.position(at)
	if l.p.marks == nil || l.f.followed || l.pkg.Pkg != l.home.Pkg || strings.HasSuffix(pos.Filename, "_test.go") {
		return cond
	}
	return l.p.marks.Of(oneway.Condition{Pos: pos, Text: text, Kind: kind}, l.r.index == 0, cond)
}

// nilError reports a comparison of an error with nil. The error may have a
// type of its own, as a *failure that is returned as an error elsewhere.
func (l *lowerer) nilError(e, other ast.Expr) bool {
	t := l.info.TypeOf(e)
	return l.info.value(other).IsNil() && t != nil && types.Implements(t, errorMethods)
}
