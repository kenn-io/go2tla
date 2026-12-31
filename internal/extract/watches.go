package extract

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"slices"
	"strings"

	"go.kenn.io/go2tla/internal/oneway"
)

// watcher records each value a rule reads, in the place where the rule reads
// it. It adds no read of its own: a rule asks whether a pointer is nil before
// it reads through it, and a read outside of that would end a check that
// passes. So a value the rule never comes to is never recorded.
type watcher struct {
	t    *translator
	rule *oneway.Rule
	// loops are the ranges around what is read, outermost first.
	loops []rangeInfo
	// known holds the watch of each value, by its text in the model.
	known map[string]int
	// log lists the watches as the rule reads them, with -1 for a value that
	// has none, and reads those of each expression.
	log   []int
	reads map[ast.Expr][]int
	// given holds what each variable of the rule stands for.
	given map[types.Object]ast.Expr
	// bounds holds the upper bounds of the numbers the rule can fail at, by the
	// number as written.
	bounds map[string][]oneway.Bound
}

func newWatcher(t *translator, m *ruleMarks, body *ast.BlockStmt) *watcher {
	w := &watcher{t: t, rule: m.rule, known: map[string]int{}, reads: map[ast.Expr][]int{}, given: map[types.Object]ast.Expr{}, bounds: map[string][]oneway.Bound{}}
	w.findBounds(body, m.failing)
	return w
}

// read gives value, which is what the rule reads for e, so that it is also
// recorded. An expression that is no read of the state it gives as it is. from
// is where the log was before e: a pointer or a key on the way to a value tells
// nothing of the value.
func (w *watcher) read(e ast.Expr, value string, from int) string {
	info := w.t.info
	path, alias := e, false
	switch x := e.(type) {
	case *ast.Ident:
		// A variable of the rule stands for what it was given.
		w.log = append(w.log, w.reads[w.given[info.Uses[x]]]...)
		return value
	case *ast.SelectorExpr, *ast.IndexExpr:
	case *ast.CallExpr:
		sel, ok := ast.Unparen(x.Fun).(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Load" || len(x.Args) != 0 {
			return value
		}
		path, alias = sel.X, isPointer(info.TypeOf(sel.X))
	default:
		return value
	}
	typ := info.TypeOf(e)
	if info.Types[e].Value != nil || typ == nil {
		return value
	}
	if _, table := typ.Underlying().(*types.Map); table {
		return value // read for its entry, which is recorded
	}
	fields, way := w.fields(path)
	// A number or a text the check does not know cannot be compared with
	// another. There is none among booleans and pointers.
	basic, _ := typ.Underlying().(*types.Basic)
	unknown := w.t.model.unknowns() && basic != nil && basic.Info()&types.IsBoolean == 0
	if len(fields) == 0 || !simple(typ) || isDuration(typ) || w.t.model.handle(typ) || unknown {
		w.rule.Unwatched()
		w.log = append(w.log[:from], -1)
		return value
	}
	key := value
	for _, l := range w.loops {
		key += " " + l.objects
	}
	n, ok := w.known[key]
	if !ok {
		c := oneway.Condition{Pos: w.t.model.position(e.Pos()), Text: types.ExprString(e)}
		n = w.rule.Watch(c, fields, way, oneway.Value{
			Pointer: isPointer(typ), Hidden: isString(typ), Alias: alias || strings.Contains(way, "["),
		}, w.count(e))
		w.known[key] = n
	}
	w.log = append(w.log[:from], n)
	name := w.t.fresh("read")
	return "(LET " + name + " == " + value + " IN IF " + w.rule.Read(n, name) + " THEN " + name + " ELSE " + name + ")"
}

// fields gives the fields a value is read from, outermost first, or nil where
// it is not read from fields alone, and the way to it: the fields by their
// declaration, and the keys of map entries as written.
func (w *watcher) fields(path ast.Expr) ([]any, string) {
	var fields []any
	way := ""
	for {
		switch x := ast.Unparen(path).(type) {
		case *ast.SelectorExpr:
			sel := w.t.info.Selections[x]
			if sel == nil || sel.Kind() != types.FieldVal {
				return nil, ""
			}
			v := sel.Obj().(*types.Var).Origin()
			fields = append(fields, v)
			way = fmt.Sprintf(".%p", v) + way
			path = x.X
		case *ast.IndexExpr:
			way = "[" + types.ExprString(x.Index) + "]" + way
			path = x.X
		case *ast.Ident:
			if from := w.given[w.t.info.Uses[x]]; from != nil {
				path = from
				continue
			}
			slices.Reverse(fields)
			return fields, way
		default:
			return nil, ""
		}
	}
}

// enter notes a loop around what is read until the function it returns runs.
func (t *translator) enter(loop rangeInfo) func() {
	if t.marks == nil {
		return func() {}
	}
	w := t.marks.watcher
	w.loops = append(w.loops, loop)
	return func() { w.loops = w.loops[:len(w.loops)-1] }
}

// isPointer reports a pointer. A rule with a type error has no types, and is
// refused where its value is written.
func isPointer(t types.Type) bool {
	if t == nil {
		return false
	}
	_, ok := t.Underlying().(*types.Pointer)
	return ok
}

// resolve follows a variable of the rule to what it was given.
func (w *watcher) resolve(e ast.Expr) ast.Expr {
	for {
		e = ast.Unparen(e)
		id, ok := e.(*ast.Ident)
		if !ok || w.given[w.t.info.Uses[id]] == nil {
			return e
		}
		e = w.given[w.t.info.Uses[id]]
	}
}

// findBounds finds the numbers that a comparison at which the rule can fail
// gives an upper bound.
func (w *watcher) findBounds(body *ast.BlockStmt, failing map[ast.Expr]bool) {
	ast.Inspect(body, func(n ast.Node) bool {
		if s, ok := n.(*ast.AssignStmt); ok && len(s.Lhs) == 1 && len(s.Rhs) == 1 {
			if id, ok := s.Lhs[0].(*ast.Ident); ok && w.t.info.Defs[id] != nil {
				w.given[w.t.info.Defs[id]] = s.Rhs[0]
			}
		}
		return true
	})
	flip := map[token.Token]token.Token{token.LSS: token.GTR, token.GTR: token.LSS, token.LEQ: token.GEQ, token.GEQ: token.LEQ}
	not := map[token.Token]token.Token{token.LSS: token.GEQ, token.GEQ: token.LSS, token.GTR: token.LEQ, token.LEQ: token.GTR}
	for e, onTrue := range failing {
		x, ok := e.(*ast.BinaryExpr)
		if !ok || flip[x.Op] == 0 {
			continue
		}
		for _, side := range []struct {
			number, bound ast.Expr
			op            token.Token
		}{{x.X, x.Y, x.Op}, {x.Y, x.X, flip[x.Op]}} {
			op, number, bound := side.op, w.resolve(side.number), w.resolve(side.bound)
			if onTrue {
				op = not[op]
			}
			if op != token.LEQ && op != token.LSS || numberField(w.t.info, number) == nil {
				continue
			}
			b := oneway.Bound{Text: types.ExprString(bound), Strict: op == token.LSS}
			if v := w.t.info.Types[bound].Value; v != nil {
				b.Text, b.Constant = constant.ToInt(v).ExactString(), true
			}
			text := types.ExprString(number)
			w.bounds[text] = append(w.bounds[text], b)
		}
	}
}

// count gives what is known of a number with an upper bound, or nil for any
// other value and for a number whose object the check cannot name.
func (w *watcher) count(e ast.Expr) *oneway.Count {
	bounds := w.bounds[types.ExprString(ast.Unparen(e))]
	x, ok := ast.Unparen(e).(*ast.SelectorExpr)
	if !ok || len(bounds) == 0 || numberField(w.t.info, x) == nil {
		return nil
	}
	chain, base := []*ast.SelectorExpr{x}, ast.Unparen(x.X)
	for {
		inner, ok := base.(*ast.SelectorExpr)
		if !ok {
			break
		}
		chain, base = append(chain, inner), ast.Unparen(inner.X)
	}
	if _, ok := base.(*ast.Ident); !ok {
		return nil
	}
	p, _, entry, ok := w.t.placeOf(x, chain, base, false)
	at := spot(p)
	if !ok || entry != nil || at == "" {
		return nil
	}
	return &oneway.Count{Spot: at, Bounds: bounds}
}

// spot names a number in the heap: its object, and the fields that lead to it
// there. It gives "" for one that is not in an object of its own.
func spot(p place) string {
	if p.object == "" || p.index != "" || p.mapOf != "" || len(p.cells) != 0 {
		return ""
	}
	return "<<" + p.object + ", " + quote(strings.NewReplacer(`["`, ".", `"]`, "").Replace(p.field)) + ">>"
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
func (l *lowerer) markChange(to ast.Expr, p place) {
	if l.p.marks == nil || l.pkg.Pkg != l.home.Pkg || l.r.index == 0 {
		return
	}
	at := spot(p)
	if v := numberField(l.info.base, to); v != nil && l.ruleFields[v] && at != "" {
		l.check(l.p.marks.Change(oneway.Condition{Pos: l.position(to.Pos()), Text: types.ExprString(to)}, v, at), "GoHalt(s, "+quote("a mark of the check stopped it")+")")
	}
}

// addsToItself reports n = n + x and n = n - x.
func addsToItself(s *ast.AssignStmt) bool {
	if s.Tok != token.ASSIGN || len(s.Lhs) != 1 || len(s.Rhs) != 1 {
		return false
	}
	x, ok := ast.Unparen(s.Rhs[0]).(*ast.BinaryExpr)
	return ok && (x.Op == token.ADD || x.Op == token.SUB) && types.ExprString(ast.Unparen(x.X)) == types.ExprString(s.Lhs[0])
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
			obj, _ := callTarget(info, x.Fun)
			fn, _ := obj.(*types.Func)
			own := fn != nil && l.home.decls[fn.Origin()] != nil
			for _, arg := range x.Args {
				t := info.TypeOf(arg)
				if _, basic := t.Underlying().(*types.Basic); !basic {
					set(arg)
				}
				// Code of another package may set any field of what it is given.
				if p, ok := t.Underlying().(*types.Pointer); ok && !own {
					whole(p.Elem())
				}
			}
		}
		return true
	})
}
