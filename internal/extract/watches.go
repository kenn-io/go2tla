package extract

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"slices"
	"strings"

	"go.kenn.io/go2tla/internal/oneway"
)

// watched puts the watches of what a rule reads in front of the rule. They are
// true in every state, so the rule keeps its value.
func (t *translator) watched(body *ast.BlockStmt, rule string) string {
	if t.marks == nil || len(t.refusals) > 0 {
		return rule
	}
	if t.model.unknowns() {
		// A number the check does not know cannot be compared with another.
		t.marks.rule.Unwatched()
		return rule
	}
	// The rule's conditions are read here outside the place Go reads them at, so
	// their own marks must not be set.
	names, refusals, marks := t.names, t.refusals, t.marks
	defer func() { t.names, t.refusals, t.marks = names, refusals, marks }()
	t.marks = nil
	t.names = map[types.Object]string{}
	for obj, name := range names {
		t.names[obj] = name
	}
	w := &watcher{t: t, marks: marks, seen: map[string]bool{}, counts: map[string]bool{}}
	w.findCounts()
	w.stmts(body.List)
	if len(w.all) == 0 {
		return rule
	}
	return "(" + strings.Join(w.all, " /\\ ") + " /\\ " + rule + ")"
}

type watcher struct {
	t     *translator
	marks *ruleMarks
	// loops are the ranges around what is read, outermost first.
	loops []rangeInfo
	all   []string
	seen  map[string]bool
	// counts holds the numbers the rule sets a bound above 0, as written.
	counts map[string]bool
}

func (w *watcher) stmts(list []ast.Stmt) {
	for _, st := range list {
		switch s := st.(type) {
		case *ast.ReturnStmt:
			for _, e := range s.Results {
				w.reads(e)
			}
		case *ast.IfStmt:
			w.reads(s.Cond)
			w.stmts(s.Body.List)
			w.stmts(elseOf(s))
		case *ast.BlockStmt:
			w.stmts(s.List)
		case *ast.AssignStmt:
			// A variable stands for what it was given.
			if name, value, ok := w.t.declared(s); ok && name != "" {
				w.reads(s.Rhs[0])
				if id, ok := s.Lhs[0].(*ast.Ident); ok {
					w.t.names[w.t.info.Defs[id]] = "(" + value + ")"
				}
			}
		case *ast.RangeStmt:
			loop, ok := w.t.ranged(s)
			if !ok || loop.empty {
				continue
			}
			w.loops = append(w.loops, loop)
			w.stmts(s.Body.List)
			w.loops = w.loops[:len(w.loops)-1]
		}
	}
}

// reads watches each value an expression reads from the state, and each
// pointer on the way to one.
func (w *watcher) reads(e ast.Expr) {
	info := w.t.info
	if info.Types[e].Value != nil || info.Types[e].IsNil() {
		return
	}
	switch x := e.(type) {
	case *ast.ParenExpr:
		w.reads(x.X)
	case *ast.UnaryExpr:
		w.reads(x.X)
	case *ast.BinaryExpr:
		w.reads(x.X)
		w.reads(x.Y)
	case *ast.SelectorExpr:
		w.watch(x, x)
	case *ast.IndexExpr:
		w.reads(x.Index)
		w.watch(x, x)
	case *ast.CallExpr:
		if sel, ok := ast.Unparen(x.Fun).(*ast.SelectorExpr); ok && sel.Sel.Name == "Load" && len(x.Args) == 0 {
			w.watch(x, sel.X)
		}
	}
}

// watch follows e, which is read at the place path.
func (w *watcher) watch(e, path ast.Expr) {
	t := w.t
	var fields []any
	var guards []string
	follows := true
	for at := ast.Unparen(path); ; {
		switch x := at.(type) {
		case *ast.SelectorExpr:
			sel := t.info.Selections[x]
			if sel == nil || sel.Kind() != types.FieldVal {
				w.marks.rule.Unwatched()
				return
			}
			_, pointer := t.info.TypeOf(x.X).Underlying().(*types.Pointer)
			// A pointer embedded in the struct may be nil too, and the source
			// does not name it.
			follows = follows && (!sel.Indirect() || pointer && len(sel.Index()) == 1)
			fields = append(fields, sel.Obj().(*types.Var).Origin())
			if _, root := ast.Unparen(x.X).(*ast.Ident); pointer {
				guards = append(guards, t.expr(x.X)+` # ""`)
				if !root {
					w.reads(x.X)
				}
			}
			at = ast.Unparen(x.X)
			continue
		case *ast.IndexExpr:
			at = ast.Unparen(x.X)
			continue
		case *ast.Ident:
		default:
			follows = false
		}
		break
	}
	typ := t.info.TypeOf(e)
	if !follows || !simple(typ) || isDuration(typ) || t.model.handle(typ) || len(fields) == 0 {
		w.marks.rule.Unwatched()
		return
	}
	value := t.expr(e)
	text := value
	for _, l := range w.loops {
		text += " " + l.objects
	}
	if w.seen[text] {
		return
	}
	w.seen[text] = true
	slices.Reverse(fields)
	slices.Reverse(guards)
	c := w.marks.condition(e)
	if _, ok := typ.Underlying().(*types.Pointer); ok {
		c.Kind = oneway.Nil
	}
	watch := w.marks.rule.Watch(c, fields, w.counts[types.ExprString(e)], value)
	if len(guards) > 0 {
		watch = "((" + strings.Join(guards, " /\\ ") + ") => " + watch + ")"
	}
	for _, l := range slices.Backward(w.loops) {
		in := ""
		if l.inHeap {
			in = l.bound + " \\in DOMAIN goHeap => "
		}
		watch = "(\\A " + l.bound + " \\in " + l.objects + " : " + in + watch + ")"
	}
	w.all = append(w.all, watch)
}

// findCounts finds the numbers that a comparison at which the rule can fail
// sets a bound. A rule that allows no more than 0 is about the number not
// being seen above it, so it says something where the number stays 0.
func (w *watcher) findCounts() {
	flip := map[token.Token]token.Token{token.LSS: token.GTR, token.GTR: token.LSS, token.LEQ: token.GEQ, token.GEQ: token.LEQ}
	not := map[token.Token]token.Token{token.LSS: token.GEQ, token.GEQ: token.LSS, token.GTR: token.LEQ, token.LEQ: token.GTR}
	for e, onTrue := range w.marks.failing {
		x, ok := e.(*ast.BinaryExpr)
		if !ok || flip[x.Op] == 0 {
			continue
		}
		for _, side := range []struct {
			number, bound ast.Expr
			op            token.Token
		}{{x.X, x.Y, x.Op}, {x.Y, x.X, flip[x.Op]}} {
			op := side.op
			if onTrue {
				op = not[op]
			}
			if v := w.t.info.Types[side.bound].Value; v != nil {
				if n, exact := constant.Int64Val(constant.ToInt(v)); exact && (op == token.LEQ && n <= 0 || op == token.LSS && n <= 1) {
					continue
				}
			}
			if numberField(w.t.info, side.number) != nil {
				w.counts[types.ExprString(ast.Unparen(side.number))] = true
			}
		}
	}
}

// numberField gives the field a selector of an integer names, or nil.
func numberField(info *types.Info, e ast.Expr) *types.Var {
	x, ok := ast.Unparen(e).(*ast.SelectorExpr)
	if !ok || info.Selections[x] == nil || info.Selections[x].Kind() != types.FieldVal {
		return nil
	}
	v, ok := info.Selections[x].Obj().(*types.Var)
	if !ok || !isInteger(v.Type()) || isDuration(v.Type()) {
		return nil
	}
	return v.Origin()
}

// markChange notes a statement that adds to a number a rule reads, or takes
// from it. The check it adds never holds.
func (l *lowerer) markChange(to ast.Expr) {
	if l.p.marks == nil || l.pkg.Pkg != l.home.Pkg || l.r.index == 0 {
		return
	}
	if v := numberField(l.info.base, to); v != nil && l.ruleFields[v] {
		l.check(l.p.marks.Change(oneway.Condition{Pos: l.position(to.Pos()), Text: types.ExprString(to)}, v), "GoHalt(s, "+quote("a mark of the check stopped it")+")")
	}
}

// markWrites notes the fields the body of a function sets, for a function a
// caller runs. Which of its statements a state comes to does not matter here.
func (l *lowerer) markWrites(body *ast.BlockStmt) {
	if l.p.marks == nil || l.r.index == 0 || l.wrote[body] {
		return
	}
	l.wrote[body] = true
	info := l.info.base
	var set func(ast.Expr)
	var whole func(types.Type)
	whole = func(t types.Type) {
		if st, ok := t.Underlying().(*types.Struct); ok {
			for f := range st.Fields() {
				l.p.marks.Written(f.Origin())
				whole(f.Type())
			}
		}
	}
	set = func(e ast.Expr) {
		if t := info.TypeOf(e); t != nil {
			whole(t)
		}
		switch x := ast.Unparen(e).(type) {
		case *ast.SelectorExpr:
			if sel := info.Selections[x]; sel != nil && sel.Kind() == types.FieldVal {
				l.p.marks.Written(sel.Obj().(*types.Var).Origin())
			}
		case *ast.IndexExpr:
			set(x.X)
		case *ast.StarExpr:
			set(x.X)
		}
	}
	ast.Inspect(body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.AssignStmt:
			for _, to := range x.Lhs {
				set(to)
			}
		case *ast.IncDecStmt:
			set(x.X)
		case *ast.UnaryExpr:
			if x.Op == token.AND {
				set(x.X)
			}
		case *ast.RangeStmt:
			for _, to := range []ast.Expr{x.Key, x.Value} {
				if to != nil && x.Tok == token.ASSIGN {
					set(to)
				}
			}
		case *ast.CompositeLit:
			// Other code reads the object by the fields it is made with.
			if t := info.TypeOf(x); t != nil {
				whole(t)
			}
		case *ast.CallExpr:
			// A method may set what it is called on, and a call what it is
			// given: clear(s.m), s.n.Add(1).
			if sel, ok := ast.Unparen(x.Fun).(*ast.SelectorExpr); ok && info.Selections[sel] != nil {
				set(sel.X)
			}
			for _, arg := range x.Args {
				if _, basic := info.TypeOf(arg).Underlying().(*types.Basic); !basic {
					set(arg)
				}
			}
		}
		return true
	})
}
