package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"strconv"
)

// A package map whose values are slices written out as literals, as a
// table of the parameters each action takes, is read as a table too: each
// slice is an array made before Setup. The package must never change one
// of those arrays, so the check follows where each value read out of the
// map goes. It may be ranged over, indexed, given to len or compared with
// nil where it is read, or given to a function of slices that only reads
// it. Or it may be kept in a local variable that nothing assigns again
// and that the package uses only those ways.

// readsOnly reports whether the library call can use a table without
// exposing its backing array or mutable storage in an element. The
// predicate runs on a copy. A clone copies only the outer array.
func readsOnly(info *types.Info, call *ast.CallExpr) bool {
	sel, ok := unindexed(call.Fun).(*ast.SelectorExpr)
	if !ok || info.Selections[sel] != nil || len(call.Args) == 0 {
		return false
	}
	fn, ok := info.Uses[sel.Sel].(*types.Func)
	if !ok || fn.Pkg() == nil {
		return false
	}
	if fn.Pkg().Path() != "slices" {
		return fn.Pkg().Path() == "strings" && fn.Name() == "Join"
	}
	switch fn.Name() {
	case "Contains", "Index", "Equal":
		return true
	case "IndexFunc", "ContainsFunc", "Clone":
		t := info.TypeOf(call.Args[0])
		if t == nil {
			return false
		}
		st, ok := coreOf(t).Underlying().(*types.Slice)
		if !ok {
			return false
		}
		elem := st.Elem()
		if tp, ok := types.Unalias(elem).(*types.TypeParam); ok {
			// A constraint can allow several distinct underlying types.
			return valuesOnly(tp)
		}
		// A table may name ordinary functions, but a clone must also
		// rule out hidden references in interfaces and closures.
		clone := fn.Name() == "Clone" && fn.Signature().Recv() == nil
		if anyReference(elem, func(ref types.Type) bool { return ref != nil || clone }) {
			return false
		}
		return clone || !mayHoldInterface(elem)
	}
	return false
}

// tableValuesChanged gives where the package may change a slice it reads out
// of the map v, or NoPos.
func (l *lowerer) tableValuesChanged(v *types.Var) token.Pos {
	pkg := l.pkg
	at := token.NoPos
	// kept checks a local variable a value is kept in.
	kept := func(id *ast.Ident) bool {
		local, ok := pkg.Info.Defs[id].(*types.Var)
		if !ok {
			return id.Name == "_"
		}
		return !l.assignedAt(local).IsValid() && !l.usedOtherwise(local).IsValid()
	}
	for _, f := range pkg.Files {
		if pkg.testFile(f) {
			continue
		}
		ast.PreorderStack(f, nil, func(n ast.Node, stack []ast.Node) bool {
			if at.IsValid() {
				return false
			}
			parent := ast.Node(nil)
			if len(stack) > 0 {
				parent = stack[len(stack)-1]
			}
			switch x := n.(type) {
			case *ast.Ident:
				// The table itself is only ranged over, indexed or given to
				// len, where it is named: a function it is passed to could
				// change a slice in it.
				if pkg.Info.Uses[x] == v && !tableUse(pkg.Info, x, parent) {
					at = x.Pos()
				}
			case *ast.RangeStmt:
				// for k, values := range table
				if id, ok := ast.Unparen(x.X).(*ast.Ident); ok && pkg.Info.Uses[id] == v && x.Value != nil {
					if value, ok := x.Value.(*ast.Ident); !ok || x.Tok != token.DEFINE || !kept(value) {
						at = x.Value.Pos()
					}
				}
			case *ast.IndexExpr:
				if id, ok := ast.Unparen(x.X).(*ast.Ident); ok && pkg.Info.Uses[id] == v && !l.readOnlyValue(x, stack, kept) {
					at = x.Pos()
				}
			}
			return true
		})
	}
	return at
}

// readOnlyValue reports a value read out of a table, table[k], that goes
// only where nothing can change it. parents are the nodes around it.
func (l *lowerer) readOnlyValue(x *ast.IndexExpr, parents []ast.Node, kept func(*ast.Ident) bool) bool {
	info := l.pkg.Info
	var e ast.Expr = x
	for i := len(parents) - 1; i >= 0; i-- {
		switch p := parents[i].(type) {
		case *ast.ParenExpr:
			e = p
			continue
		case *ast.RangeStmt:
			return p.X == e
		case *ast.IndexExpr:
			// An element read. A store into one assigns the table, which
			// the table refuses on its own.
			return p.X == e
		case *ast.BinaryExpr:
			other := p.Y
			if p.Y == e {
				other = p.X
			}
			return (p.Op == token.EQL || p.Op == token.NEQ) && info.Types[other].IsNil()
		case *ast.CallExpr:
			if builtinName(info, p.Fun) == "len" {
				return true
			}
			return readsOnly(info, p) && !p.Ellipsis.IsValid()
		case *ast.AssignStmt:
			// values, ok := table[k], into variables of their own.
			if p.Tok != token.DEFINE || len(p.Rhs) != 1 || p.Rhs[0] != e {
				return false
			}
			id, ok := p.Lhs[0].(*ast.Ident)
			return ok && kept(id)
		case *ast.ValueSpec:
			if len(p.Values) != 1 || p.Values[0] != e {
				return false
			}
			return kept(p.Names[0])
		}
		return false
	}
	return false
}

// tableSlice reads a value of the map table v that is a slice written out
// as a literal of constants: an array made before Setup, as a table's is.
// It gives "" for any other value, and false where it refused this one.
// n, the place of the value in the literal, tells the arrays of one map
// apart.
func (l *lowerer) tableSlice(e ast.Expr, v *types.Var, value ast.Expr, elem types.Type, n int) (string, bool) {
	st, ok := elem.Underlying().(*types.Slice)
	lit, isLit := ast.Unparen(value).(*ast.CompositeLit)
	if !ok || !isLit {
		return "", true
	}
	name := types.ExprString(e)
	// An element a method could change in place, as a struct with a
	// pointer method, is left out: booleans, integers and strings have none.
	if k, _ := l.kindOf(st.Elem()); k != boolean && k != integer && k != duration && k != text {
		l.refuse(e.Pos(), "%s is a package variable whose values are slices of %s, and a scenario check reads such a table only of booleans, integers and strings", name, types.TypeString(st.Elem(), l.qualify))
		return "", false
	}
	// A named one may have a method with a pointer receiver, as a
	// flag.Value's Set, which changes an element in place.
	if types.NewMethodSet(types.NewPointer(st.Elem())).Len() > types.NewMethodSet(st.Elem()).Len() {
		l.refuse(e.Pos(), "%s is a package variable whose values are slices of %s, which has a method that can change an element in place, so a scenario check does not read it", name, types.TypeString(st.Elem(), l.qualify))
		return "", false
	}
	for _, element := range lit.Elts {
		if _, keyed := element.(*ast.KeyValueExpr); keyed {
			l.refuse(element.Pos(), "a scenario check does not read a slice written with an index before an element yet")
			return "", false
		}
		if at := l.allocates(element); at.IsValid() {
			l.refuse(e.Pos(), "%s is a package variable whose value at %s makes a slice, a map or a pointer inside a slice, which a scenario check does not read in a table", name, l.position(at))
			return "", false
		}
	}
	if at := l.tableValuesChanged(v); at.IsValid() {
		l.refuse(e.Pos(), "%s is a package variable whose slices the package may change at %s, where it, or a value read out of it, goes other than to a range, an index read or len, or for a value also a comparison with nil, a function of slices that only reads it, or a variable used only those ways, so a scenario check does not read it", name, l.position(at))
		return "", false
	}
	var elements []string
	for _, element := range lit.Elts {
		elements = append(elements, l.numericAs(element, st.Elem()))
	}
	id := quote(globalSite + " " + v.Name() + " " + strconv.Itoa(n))
	return l.p.globalSlice(id, elements), true
}

// tableUse reports a use of a table, id, that only reads it where it is
// named: a range over it, an index, or len of it.
func tableUse(info *types.Info, id *ast.Ident, parent ast.Node) bool {
	switch p := parent.(type) {
	case *ast.RangeStmt:
		return p.X == id
	case *ast.IndexExpr:
		return p.X == id
	case *ast.CallExpr:
		return builtinName(info, p.Fun) == "len"
	}
	return false
}
