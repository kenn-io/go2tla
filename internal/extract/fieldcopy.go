package extract

import (
	"go/ast"
	"go/token"
	"go/types"

	"golang.org/x/tools/go/ast/astutil"
)

// A function may keep the address of a field of a local struct it is done
// with, as a reporter keeps &state.SlowSince of a recovery state it
// decoded and reads no more. Where nothing reads the struct after the &,
// a pointer to a new cell holding a copy of the field is the same to every
// reader: the cell is the only place the field's value lives from then on.
//
// "After" is Go's order of statements, not the order of the source: within
// one statement Go may read an operand after a call to its right, as
// c.N + set(&c.N) reads c.N after set writes it. So the struct is read
// only in statements that finish before the one that holds the &: an
// earlier statement of a block that holds it, or the condition of an if
// whose branch holds it. With no loop, switch, select or label between the
// struct's declaration and the &, none of those runs again; a goto, which
// could, is refused wherever it is.

// fieldCopy reports &v.f, of a field reached from a local struct variable
// v through fields held by value, where nothing can read v after the &.
// v is declared by a statement of a block, which leads to the & only
// through blocks and ifs. Every other mention of v is in a statement
// before the one on that path in its block, or in the Init or Cond of an
// if on the path; none is in a closure, a defer or a go statement. v is no
// named result, which a bare return reads. Nothing else takes the address
// of v or of a part of it, or calls a method with a pointer receiver on
// it, which would share its storage.
func (l *lowerer) fieldCopy(x *ast.UnaryExpr) bool {
	e := ast.Unparen(x.X)
	if _, isSel := e.(*ast.SelectorExpr); !isSel {
		return false
	}
	base, v := l.localRecord(e)
	if v == nil || v.Pkg() != l.pkg.Pkg || v.Parent() == nil {
		return false
	}
	// A bare return reads a named result.
	if l.result(v) {
		return false
	}
	var path []ast.Node
	for _, f := range l.pkg.Files {
		if f.Pos() <= x.Pos() && x.End() <= f.End() {
			path, _ = astutil.PathEnclosingInterval(f, x.Pos(), x.End())
		}
	}
	// path runs from x out to the file; walk it from the function in.
	var fn *ast.FuncDecl
	for i, n := range path {
		if d, isDecl := n.(*ast.FuncDecl); isDecl {
			fn, path = d, path[:i]
			break
		}
	}
	if fn == nil || fn.Body == nil {
		return false
	}
	// read is where a mention of v runs before the statement that holds
	// the &.
	type span struct{ pos, end token.Pos }
	var read []span
	declared := false
	for i := len(path) - 1; i >= 0; i-- {
		var inner ast.Node = x
		if i > 0 {
			inner = path[i-1]
		}
		switch n := path[i].(type) {
		case *ast.BlockStmt:
			for _, st := range n.List {
				if st == inner {
					break
				}
				if st.Pos() <= v.Pos() && v.Pos() < st.End() {
					switch d := st.(type) {
					case *ast.DeclStmt:
						declared = true
					case *ast.AssignStmt:
						declared = d.Tok == token.DEFINE
					}
				}
				read = append(read, span{st.Pos(), st.End()})
			}
			continue
		case *ast.IfStmt:
			if inner == n.Body || inner == n.Else {
				if n.Init != nil {
					read = append(read, span{n.Init.Pos(), n.Init.End()})
				}
				read = append(read, span{n.Cond.Pos(), n.Cond.End()})
				continue
			}
		}
		if !declared {
			continue
		}
		// Below the declaration, the & is in this statement: nothing in it
		// but the & may name v, and it must run once.
		switch path[i].(type) {
		case *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt,
			*ast.CaseClause, *ast.CommClause, *ast.LabeledStmt, *ast.DeferStmt, *ast.GoStmt, *ast.FuncLit:
			return false
		}
	}
	if !declared {
		return false
	}
	before := func(pos token.Pos) bool {
		for _, s := range read {
			if s.pos <= pos && pos < s.end {
				return true
			}
		}
		return false
	}
	ok := true
	ast.Inspect(fn.Body, func(m ast.Node) bool {
		if !ok {
			return false
		}
		switch y := m.(type) {
		case *ast.FuncLit, *ast.DeferStmt, *ast.GoStmt:
			// A closure, and a call deferred or started, may run after the &.
			if l.info.references(y, v) {
				ok = false
			}
			return ok
		case *ast.Ident:
			if l.info.use(y) == v && y != base && !before(y.Pos()) {
				ok = false
			}
		case *ast.UnaryExpr:
			// Another address of v or of a part of it, as an alias p :=
			// &c.N made before, shares the storage the copy would split
			// off.
			if y != x && y.Op == token.AND && l.rootVar(y.X) == v {
				ok = false
			}
		case *ast.SelectorExpr:
			// So does a method with a pointer receiver.
			if s := l.pkg.Info.Selections[y]; s != nil && s.Kind() == types.MethodVal && l.rootVar(y.X) == v {
				if _, ptr := receiverOf(s.Obj().(*types.Func).Signature().Recv()); ptr {
					ok = false
				}
			}
		}
		return true
	})
	return ok
}

// rootVar gives the variable e is a part of, through fields, elements,
// indices and parentheses, or nil.
func (l *lowerer) rootVar(e ast.Expr) *types.Var {
	for {
		switch y := ast.Unparen(e).(type) {
		case *ast.Ident:
			v, _ := l.info.use(y).(*types.Var)
			if v == nil {
				v, _ = l.info.def(y).(*types.Var)
			}
			return v
		case *ast.SelectorExpr:
			if s := l.pkg.Info.Selections[y]; s == nil || s.Kind() != types.FieldVal {
				return nil
			}
			e = y.X
		case *ast.IndexExpr:
			e = y.X
		default:
			return nil
		}
	}
}
