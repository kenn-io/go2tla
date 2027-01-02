package extract

import (
	"go/ast"
	"go/types"

	"golang.org/x/tools/go/cfg"
)

// A type switch reads its value once, into a slot, and tests the type the
// interface holds against each case's type in turn, as Go does. Each
// clause's variable is given its value where the switch reads the value:
// the clause runs only where its case matched, and a variable is seen only
// in its clause, so that is the value it has there.

// typeSwitch is a type switch of the function being walked.
type typeSwitch struct {
	stmt *ast.TypeSwitchStmt
	// tag is the slot that holds the value the switch is on.
	tag string
}

type typeTest struct {
	sw  *typeSwitch
	typ ast.Expr
}

// A CFG has no expression node for a type test. Instead each tested type
// creates a KindSwitchNextCase block on its false edge, in source order.
func (r roles) typeTests(graph *cfg.CFG) map[*cfg.Block]typeTest {
	if len(r.switches) == 0 {
		return nil
	}
	tests := map[*cfg.Block]typeTest{}
	next := map[*ast.CaseClause]int{}
	for _, b := range graph.Blocks {
		if b.Kind != cfg.KindSwitchNextCase {
			continue
		}
		cc, ok := b.Stmt.(*ast.CaseClause)
		if !ok {
			continue
		}
		if sw := r.switches[cc]; sw != nil && next[cc] < len(cc.List) {
			tests[b] = typeTest{sw, cc.List[next[cc]]}
			next[cc]++
		}
	}
	return tests
}

// switchedOn reads the value of a type switch into its slot, and gives
// each clause's variable its value.
func (l *lowerer) switchedOn(sw *typeSwitch) {
	s := sw.stmt
	var x ast.Expr
	switch a := s.Assign.(type) {
	case *ast.ExprStmt:
		x = a.X.(*ast.TypeAssertExpr).X
	case *ast.AssignStmt:
		x = a.Rhs[0].(*ast.TypeAssertExpr).X
	}
	// The value is read as a statement of its own is, with calls of its
	// own.
	l.results, l.temps = nil, nil
	t := l.info.TypeOf(x)
	if !l.ready(x.Pos(), []ast.Expr{x}, nil) {
		return
	}
	sw.tag = l.local("switch", t)
	l.update(s.Pos(), write(sw.tag)+" = "+l.direct(x, t))
	var clauses []string
	for _, clause := range s.Body.List {
		cc := clause.(*ast.CaseClause)
		implicit, ok := l.pkg.Info.Implicits[cc].(*types.Var)
		if !ok {
			continue
		}
		// The variable as the clause's body uses it. In a generic
		// function read for one call, that is the variable with the
		// call's types, which the switch's own record does not name.
		var v *types.Var
		ast.Inspect(cc, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok {
				if used, ok := l.info.use(id).(*types.Var); ok && used.Pos() == implicit.Pos() && used.Name() == implicit.Name() {
					v = used
				}
			}
			return v == nil
		})
		if v == nil {
			continue
		}
		if l.escapes(v) {
			l.refuse(cc.Pos(), "%s is the variable of a type switch, and a scenario check does not read one that lives in an object of its own, as one whose address is taken or that a function literal captures: copy it into a variable of its own", v.Name())
			continue
		}
		if !l.held(cc.Pos(), v.Type(), "variable "+v.Name()) {
			continue
		}
		key := l.f.bind(v, l.local(v.Name(), v.Type()))
		value := read(sw.tag)
		if len(cc.List) == 1 && !l.info.value(cc.List[0]).IsNil() && !isInterface(v.Type()) {
			// One type: the value the interface holds, where it holds that
			// type, which is the only place the clause runs.
			of, ok := l.tagType(v.Type())
			if !ok {
				// Refused where the case is tested.
				continue
			}
			value = "(IF " + boxedType(read(sw.tag)) + " = " + quote(of.tag) + " THEN " + boxedValue(read(sw.tag)) + " ELSE " + l.zero(v.Type()) + ")"
		}
		clauses = append(clauses, write(key)+" = "+l.box(cc.Pos(), value, v.Type(), v.Type()))
	}
	if len(clauses) > 0 {
		l.update(s.Pos(), clauses...)
	}
}

// typeCase branches on whether the value of a type switch holds the type
// of a case.
func (l *lowerer) typeCase(t typeTest, yes, no int) {
	pos := t.typ.Pos()
	if t.sw.tag == "" {
		// The value was refused.
		l.jump(pos, yes)
		return
	}
	tag := read(t.sw.tag)
	if l.info.value(t.typ).IsNil() {
		l.branch(pos, boxedType(tag)+` = ""`, yes, no)
		return
	}
	typ := l.info.TypeOf(t.typ)
	if types.IsInterface(typ) {
		l.branch(pos, l.implementer(pos, tag, typ, "this type switch asks"), yes, no)
		return
	}
	of, ok := l.tagType(typ)
	if !ok || !l.held(pos, typ, "case "+types.ExprString(t.typ)) {
		l.refuse(pos, "case %s is a %s, which a scenario check does not read in a type switch", types.ExprString(t.typ), types.TypeString(typ, l.qualify))
		l.jump(pos, yes)
		return
	}
	// What a call outside the package returned holds a type the check does
	// not know: it may be this one.
	for _, made := range []typeTag{outsideErrorTag, outsideValueTag} {
		l.halts(pos, boxedType(tag)+" = "+quote(made.tag), "this type switch asks what a call outside the package returned, whose type the check does not know: give the call a stub,")
	}
	l.branch(pos, boxedType(tag)+" = "+quote(of.tag), yes, no)
}
