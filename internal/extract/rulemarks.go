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
// false, and what it reads before it comes to each.
type ruleMarks struct {
	t    *translator
	rule *oneway.Rule
	// parts holds the conditions with a mark, and loops the ranges with one.
	parts   map[ast.Expr]int
	loops   map[*ast.RangeStmt]int
	count   int
	watcher *watcher
}

// of marks what the rule writes for a condition or, with TRUE, for an object
// of a loop.
func (m *ruleMarks) of(n int, text string) string { return m.rule.Of(n, text) }

// object marks that a loop has an object, in front of what it asks of each.
func (t *translator) object(s *ast.RangeStmt, pred string) string { return t.objects()(s, pred) }

// objects gives object for the marks there are now.
func (t *translator) objects() func(s *ast.RangeStmt, pred string) string {
	m := t.marks
	return func(s *ast.RangeStmt, pred string) string {
		if m != nil {
			if n, ok := m.loops[s]; ok {
				return "(" + m.of(n, "TRUE") + " /\\ " + pred + ")"
			}
		}
		return pred
	}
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
		t.marks = &ruleMarks{t: t, rule: r, parts: map[ast.Expr]int{}, loops: map[*ast.RangeStmt]int{}}
		t.marks.watcher = newWatcher(t, t.marks, body)
		t.marks.block(body.List, breaks, where{part: -1})
	}
}

// where says what has to happen for the rule to come to a statement: the last
// condition before it has to be way, or a loop has to have an object. part is
// -1 for a statement it always comes to, and unsure for one behind a loop that
// may have ended the rule.
type where struct {
	part int
	way  bool
}

const unsure = -2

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
			m.fails(s.Results[0], holds, breaks)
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
		m.add(s.Cond)
		m.fails(s.Cond, then, otherwise)
		n, way := m.whole(s.Cond)
		picks := m.watcher.picks(s.Cond)
		from := m.count
		m.block(s.Body.List, after, where{n, way})
		m.rule.Guard(n, way, m.since(from), false, picks)
		from = m.count
		m.block(elseOf(s), after, where{n, !way})
		m.rule.Guard(n, !way, m.since(from), true, picks)
		if fallsThrough(s.Body.List) {
			m.after(s, rest, next, in)
			return
		}
		from = m.count
		in = where{n, !way}
		m.after(s.Else, rest, next, in)
		m.rule.Guard(n, !way, m.since(from), true, picks)
		return
	case *ast.RangeStmt:
		n := m.part(m.condition(s.X))
		m.loops[s] = n
		from := m.count
		m.block(s.Body.List, m.enters(rest, next), where{n, true})
		if in.part != unsure {
			m.rule.Loop(n, in.part, in.way, m.since(from))
		}
		m.after(s, rest, next, in)
		return
	case *ast.BlockStmt:
		m.block(slices.Concat(s.List, rest), next, in)
		return
	}
	m.block(rest, next, in)
}

// after walks the statements behind s, which may have ended the rule.
func (m *ruleMarks) after(s ast.Stmt, rest []ast.Stmt, next leadsTo, in where) {
	from, ends := m.count, s != nil && returnsTrue(m.t.info, s)
	if ends {
		in = where{part: unsure}
	}
	m.block(rest, next, in)
	if ends {
		m.rule.Unsure(m.since(from))
	}
}

// returnsTrue reports a statement that may end the rule with true. One that
// ends it with false did not, in a search in which the rule holds.
func returnsTrue(info *types.Info, s ast.Stmt) bool {
	found := false
	ast.Inspect(s, func(n ast.Node) bool {
		if r, ok := n.(*ast.ReturnStmt); ok {
			v := constant.Value(nil)
			if len(r.Results) == 1 {
				v = info.Types[r.Results[0]].Value
			}
			found = found || v == nil || v.Kind() != constant.Bool || constant.BoolVal(v)
		}
		_, lit := n.(*ast.FuncLit)
		return !lit
	})
	return found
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

func (m *ruleMarks) part(c oneway.Condition) int {
	m.count++
	return m.rule.Part(c)
}

// add gives the operands of a condition their numbers, in Go's order.
func (m *ruleMarks) add(e ast.Expr) {
	operands(e, func(x ast.Expr) {
		if m.t.info.Types[x].Value == nil {
			m.parts[x] = m.part(m.condition(x))
		}
	})
}

func (m *ruleMarks) since(from int) []int {
	var added []int
	for n := from; n < m.count; n++ {
		added = append(added, n)
	}
	return added
}

func (m *ruleMarks) partsOf(e ast.Expr) []int {
	var parts []int
	operands(e, func(x ast.Expr) {
		if n, ok := m.parts[x]; ok {
			parts = append(parts, n)
		}
	})
	return parts
}

// fails notes the operands at which one answer ends the rule with false, where
// the condition leads to yes and no, and what is read before each.
func (m *ruleMarks) fails(e ast.Expr, yes, no leadsTo) leadsTo {
	if v := m.t.info.Types[e].Value; v != nil {
		if constant.BoolVal(v) {
			return yes
		}
		return no
	}
	switch x := e.(type) {
	case *ast.ParenExpr:
		return m.fails(x.X, yes, no)
	case *ast.UnaryExpr:
		if x.Op == token.NOT {
			return m.fails(x.X, no, yes)
		}
	case *ast.BinaryExpr:
		switch x.Op {
		case token.LAND:
			m.guard(x.X, true, m.partsOf(x.Y))
			return m.fails(x.X, m.fails(x.Y, yes, no), no)
		case token.LOR:
			m.guard(x.X, false, m.partsOf(x.Y))
			return m.fails(x.X, yes, m.fails(x.Y, yes, no))
		}
	}
	// Whether a caller is done says nothing of the state. In broken && Done("a")
	// the first is what the rule is about.
	if call, ok := m.watcher.resolve(e).(*ast.CallExpr); ok && m.t.helper(call, "Done") {
		return readsOn
	}
	if yes == breaks || no == breaks {
		m.rule.Fails(m.parts[e])
	}
	return readsOn
}

// guard notes that the rule comes to the parts in next only where e is way.
func (m *ruleMarks) guard(e ast.Expr, way bool, next []int) {
	if len(next) == 0 || m.t.info.Types[e].Value != nil {
		return
	}
	n, isTrue := m.whole(e)
	m.rule.Guard(n, way == isTrue, next, !way, m.watcher.picks(e))
}

// whole gives the part of a condition, and which way it goes where e is true.
// One of several operands gets a mark for its answer as a whole.
func (m *ruleMarks) whole(e ast.Expr) (n int, way bool) {
	way = true
	for {
		e = ast.Unparen(e)
		not, ok := e.(*ast.UnaryExpr)
		if !ok || not.Op != token.NOT {
			break
		}
		e, way = not.X, !way
	}
	n, ok := m.parts[e]
	if !ok {
		n = m.part(m.condition(e))
		if operands := m.partsOf(e); len(operands) > 0 {
			m.rule.Whole(n, operands)
		}
		m.parts[e] = n
	}
	return n, way
}

func operandsOf(e ast.Expr, op token.Token) []ast.Expr {
	if x, ok := ast.Unparen(e).(*ast.BinaryExpr); ok && x.Op == op {
		return slices.Concat(operandsOf(x.X, op), operandsOf(x.Y, op))
	}
	return []ast.Expr{e}
}
