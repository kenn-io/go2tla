package extract

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"slices"

	"go.kenn.io/go2tla/internal/oneway"
)

// ruleMarks finds the conditions of a rule, at which of them it can return
// false, and the guards that can keep it from those.
type ruleMarks struct {
	t     *translator
	rule  *oneway.Rule
	parts map[ast.Expr]int
}

// leadsTo is what a rule does next: it returns true, returns false, or reads
// another condition.
type leadsTo int

const (
	readsOn leadsTo = iota
	holds
	breaks
)

func (t *translator) markRule(name string, body *ast.BlockStmt) {
	if t.model.p == nil {
		return
	}
	if r := t.model.p.marks.Rule(name); r != nil {
		t.marks = &ruleMarks{t: t, rule: r, parts: map[ast.Expr]int{}}
		t.marks.block(body.List, breaks, where{top: true, open: true})
	}
}

// where is the place of a statement in its rule.
type where struct {
	// top is set outside every if and loop.
	top bool
	// open is set while no condition around the statement says anything about
	// the state the rule is about.
	open bool
}

// block walks statements that go on to next at their end.
func (m *ruleMarks) block(stmts []ast.Stmt, next leadsTo, in where) {
	if len(stmts) == 0 {
		return
	}
	rest := stmts[1:]
	switch s := stmts[0].(type) {
	case *ast.ReturnStmt:
		if len(s.Results) == 1 {
			m.add(s.Results[0])
			m.fails(s.Results[0], holds, breaks, in.open)
		}
		return
	case *ast.IfStmt:
		if v := m.t.info.Types[s.Cond].Value; v != nil {
			taken := elseOf(s)
			if constant.BoolVal(v) {
				taken = s.Body.List
			}
			m.block(slices.Concat(taken, rest), next, in)
			return
		}
		after := m.enters(rest, next)
		then, otherwise := m.enters(s.Body.List, after), m.enters(elseOf(s), after)
		cond := m.add(s.Cond)
		m.fails(s.Cond, then, otherwise, in.open)
		inside := where{open: in.open && !m.telling(s.Cond)}
		from := len(m.parts)
		m.block(s.Body.List, after, inside)
		if body := m.since(from); len(body) > 0 && s.Else == nil && after == holds && in.open {
			m.pattern(operandsOf(s.Cond, token.LAND), body)
		}
		m.block(elseOf(s), after, inside)
		from = len(m.parts)
		m.block(rest, next, in)
		if behind := m.since(from); in.top && s.Else == nil && then == holds && !m.alternatives(s.Cond, behind) {
			m.guard(s.Cond, false, cond, behind, true)
		}
		return
	case *ast.RangeStmt:
		from := len(m.parts)
		m.block(s.Body.List, m.enters(rest, next), where{open: in.open})
		if in.top && from == 0 {
			m.rule.Loop(m.condition(s.X), m.since(from))
		}
	case *ast.BlockStmt:
		m.block(slices.Concat(s.List, rest), next, in)
		return
	}
	m.block(rest, next, in)
}

// enters says what the rule does at the start of statements that go on to next
// at their end.
func (m *ruleMarks) enters(stmts []ast.Stmt, next leadsTo) leadsTo {
	if len(stmts) == 0 {
		return next
	}
	rest := stmts[1:]
	switch s := stmts[0].(type) {
	case *ast.ReturnStmt:
		if len(s.Results) == 1 {
			if v := m.t.info.Types[s.Results[0]].Value; v != nil {
				if constant.BoolVal(v) {
					return holds
				}
				return breaks
			}
		}
	case *ast.IfStmt:
		if v := m.t.info.Types[s.Cond].Value; v != nil {
			if constant.BoolVal(v) {
				return m.enters(slices.Concat(s.Body.List, rest), next)
			}
			return m.enters(slices.Concat(elseOf(s), rest), next)
		}
	case *ast.BlockStmt:
		return m.enters(slices.Concat(s.List, rest), next)
	case *ast.AssignStmt:
		return m.enters(rest, next)
	}
	return readsOn
}

func (m *ruleMarks) condition(e ast.Expr) oneway.Condition {
	return oneway.Condition{Pos: m.t.model.position(e.Pos()), Text: types.ExprString(e)}
}

// add gives the operands of a condition their numbers, in Go's order.
func (m *ruleMarks) add(e ast.Expr) []int {
	from := len(m.parts)
	operands(e, func(x ast.Expr) {
		if m.t.info.Types[x].Value == nil {
			m.parts[x] = m.rule.Part(m.condition(x))
		}
	})
	return m.since(from)
}

func (m *ruleMarks) since(from int) []int {
	var added []int
	for n := from; n < len(m.parts); n++ {
		added = append(added, n)
	}
	return added
}

func (m *ruleMarks) partsOf(exprs ...ast.Expr) []int {
	var parts []int
	for _, e := range exprs {
		operands(e, func(x ast.Expr) {
			if n, ok := m.parts[x]; ok {
				parts = append(parts, n)
			}
		})
	}
	return parts
}

// fails notes the operands at which one answer ends the rule with false, where
// the condition leads to yes and no, and the guards among them.
func (m *ruleMarks) fails(e ast.Expr, yes, no leadsTo, open bool) leadsTo {
	if v := m.t.info.Types[e].Value; v != nil {
		if constant.BoolVal(v) {
			return yes
		}
		return no
	}
	switch x := e.(type) {
	case *ast.ParenExpr:
		return m.fails(x.X, yes, no, open)
	case *ast.UnaryExpr:
		if x.Op == token.NOT {
			return m.fails(x.X, no, yes, open)
		}
	case *ast.BinaryExpr:
		switch x.Op {
		case token.LAND:
			if yes == breaks && open {
				m.pattern(operandsOf(x, token.LAND), nil)
			}
			return m.fails(x.X, m.fails(x.Y, yes, no, false), no, false)
		case token.LOR:
			if no == breaks {
				m.implications(operandsOf(x, token.LOR))
			}
			return m.fails(x.X, yes, m.fails(x.Y, yes, no, false), false)
		}
	}
	if yes == breaks || no == breaks {
		m.rule.Fails(m.parts[e])
	}
	return readsOn
}

// pattern adds the guards of a && b && ..., which describes a state the rule
// forbids, with the conditions behind it in then. Only the first operand that
// tells something of the state is one. Where that held at times and the next
// did not, the code may well keep the forbidden state away, as a lock does.
func (m *ruleMarks) pattern(all []ast.Expr, then []int) {
	for i, x := range all {
		m.guard(x, true, m.partsOf(x), slices.Concat(m.partsOf(all[i+1:]...), then), false)
		if m.telling(x) {
			return
		}
	}
}

// implications adds the guards of !a || b, x == nil || b and of n == 0 ||
// n <= limit. Any other a || b may name two states that are both allowed.
func (m *ruleMarks) implications(all []ast.Expr) {
	for i, x := range all[:len(all)-1] {
		behind := m.partsOf(all[i+1:]...)
		guard := ast.Unparen(x)
		if not, ok := guard.(*ast.UnaryExpr); ok && not.Op == token.NOT {
			m.guard(ast.Unparen(not.X), true, m.partsOf(x), behind, false)
			continue
		}
		c, ok := guard.(*ast.BinaryExpr)
		if ok && (c.Op == token.NEQ || c.Op == token.EQL && (m.isNil(c.X) || m.isNil(c.Y) || m.orders(c.X, all[i+1:]))) {
			m.guard(x, false, m.partsOf(x), behind, false)
		}
	}
}

// orders reports a condition that asks whether x is less or more than another.
func (m *ruleMarks) orders(x ast.Expr, in []ast.Expr) bool {
	found := false
	for _, e := range in {
		operands(e, func(o ast.Expr) {
			if c, ok := o.(*ast.BinaryExpr); ok && c.Op != token.EQL && c.Op != token.NEQ {
				found = found || types.ExprString(c.X) == types.ExprString(x) || types.ExprString(c.Y) == types.ExprString(x)
			}
		})
	}
	return found
}

// alternatives reports x == a before nothing but more of x == b, a list of the
// values x may have.
func (m *ruleMarks) alternatives(cond ast.Expr, behind []int) bool {
	of := func(e ast.Expr) string {
		if c, ok := ast.Unparen(e).(*ast.BinaryExpr); ok && c.Op == token.EQL {
			return types.ExprString(c.X)
		}
		return ""
	}
	x := of(cond)
	if x == "" {
		return false
	}
	for e, n := range m.parts {
		if slices.Contains(behind, n) && of(e) != x {
			return false
		}
	}
	return true
}

func (m *ruleMarks) guard(e ast.Expr, way bool, parts, next []int, early bool) {
	if len(parts) > 0 && len(next) > 0 {
		m.rule.Guard(m.condition(e), way, parts, next, early)
	}
}

// telling reports a condition that says something of the state the rule is
// about: more than that a caller is done, that a pointer is or is not nil, or
// that two objects are not the same one.
func (m *ruleMarks) telling(e ast.Expr) bool {
	tells := false
	operands(e, func(x ast.Expr) {
		switch x := x.(type) {
		case *ast.CallExpr:
			tells = tells || !m.t.helper(x, "Done")
		case *ast.BinaryExpr:
			_, a := ast.Unparen(x.X).(*ast.Ident)
			_, b := ast.Unparen(x.Y).(*ast.Ident)
			tells = tells || !(a && b) && !m.isNil(x.X) && !m.isNil(x.Y)
		default:
			tells = true
		}
	})
	return tells
}

func (m *ruleMarks) isNil(e ast.Expr) bool { return m.t.info.Types[e].IsNil() }

func operandsOf(e ast.Expr, op token.Token) []ast.Expr {
	if x, ok := ast.Unparen(e).(*ast.BinaryExpr); ok && x.Op == op {
		return slices.Concat(operandsOf(x.X, op), operandsOf(x.Y, op))
	}
	return []ast.Expr{e}
}
