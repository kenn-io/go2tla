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
	// found is the place the last selector read, or nil for an entry of a map.
	found *place
	// given holds what each variable of the rule stands for.
	given map[types.Object]ast.Expr
}

func newWatcher(t *translator, m *ruleMarks, body *ast.BlockStmt) *watcher {
	w := &watcher{t: t, rule: m.rule, known: map[string]int{}, reads: map[ast.Expr][]int{}, given: map[types.Object]ast.Expr{}}
	ast.Inspect(body, func(n ast.Node) bool {
		if s, ok := n.(*ast.AssignStmt); ok && len(s.Lhs) == 1 && len(s.Rhs) == 1 {
			if id, ok := s.Lhs[0].(*ast.Ident); ok && t.info.Defs[id] != nil {
				w.given[t.info.Defs[id]] = s.Rhs[0]
			}
		}
		return true
	})
	return w
}

// read gives value, which is what the rule reads for e, so that it is also
// recorded. An expression that is no read of the state it gives as it is. from
// is where the log was before e: a pointer or a key on the way to a value tells
// nothing of the value.
func (w *watcher) read(e ast.Expr, value string, from int) string {
	info, found := w.t.info, w.found
	w.found = nil
	path, alias, load := e, false, ""
	switch x := e.(type) {
	case *ast.Ident:
		// A variable of the rule stands for what it was given. That of a loop
		// is another object each time.
		if v, ok := info.Uses[x].(*types.Var); ok {
			if from := w.given[v]; from != nil {
				w.log = append(w.log, w.reads[from]...)
			} else {
				w.log = append(w.log, -1)
			}
		}
		return value
	case *ast.SelectorExpr, *ast.IndexExpr:
	case *ast.CallExpr:
		sel, ok := ast.Unparen(x.Fun).(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Load" || len(x.Args) != 0 {
			w.log = append(w.log, -1) // whether a caller is done changes
			return value
		}
		path, alias, load = sel.X, isPointer(info.TypeOf(sel.X)), ".Load()"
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
	fields, way, root := w.fields(path)
	way += load // the pointer to an atomic is a value of its own
	// A number or a text the check does not know cannot be compared with
	// another. There is none among booleans and pointers.
	basic, _ := typ.Underlying().(*types.Basic)
	unknown := w.t.model.unknowns() && basic != nil && basic.Info()&types.IsBoolean == 0
	if len(fields) == 0 || !simple(typ) || isDuration(typ) || w.t.model.handle(typ) || unknown {
		w.log = append(w.log[:from], -1)
		return value
	}
	key := w.t.names[info.Uses[root]] + way
	for _, l := range w.loops {
		key += " " + l.objects
	}
	at := ""
	if found != nil && numberField(info, e) != nil {
		at = spot(*found)
	}
	if at != "" {
		key += " in an object"
	}
	n, ok := w.known[key]
	if !ok {
		// A pointer to the field alone may be written through.
		alias = alias || found != nil && found.base != ""
		c := oneway.Condition{Pos: w.t.model.position(e.Pos()), Text: types.ExprString(e)}
		n = w.rule.Watch(c, fields, way, oneway.Value{
			Pointer: isPointer(typ), Hidden: isString(typ), Alias: alias || strings.Contains(way, "["),
		}, at != "")
		w.known[key] = n
	}
	w.log = append(w.log[:from], n)
	name := w.t.fresh("read")
	return "(LET " + name + " == " + value + " IN IF " + w.rule.Read(n, name, at) + " THEN " + name + " ELSE " + name + ")"
}

// fields gives the fields a value is read from, outermost first, or nil where
// it is not read from fields alone, and the way to it: the fields by their
// declaration, and the keys of map entries as written. root is the variable
// it starts at.
func (w *watcher) fields(path ast.Expr) (fields []any, way string, root *ast.Ident) {
	for {
		switch x := ast.Unparen(path).(type) {
		case *ast.SelectorExpr:
			sel := w.t.info.Selections[x]
			if sel == nil || sel.Kind() != types.FieldVal {
				return nil, "", nil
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
			return fields, way, x
		default:
			return nil, "", nil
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

// flag reports a boolean of the program, directly or by a variable of the rule.
// A variable that holds a comparison is none.
func (w *watcher) flag(e ast.Expr) bool {
	switch w.resolve(e).(type) {
	case *ast.SelectorExpr, *ast.IndexExpr, *ast.CallExpr:
		return true
	}
	return false
}

// room gives how far a comparison is from making the rule fail, or false for
// one that is no comparison of two integers by their order.
func (w *watcher) room(e ast.Expr, failsWhereTrue bool) (oneway.Room, bool) {
	x, ok := e.(*ast.BinaryExpr)
	if !ok || !isInteger(w.t.info.TypeOf(x.X)) {
		return oneway.Room{}, false
	}
	low, high, least := x.X, x.Y, 0
	switch x.Op {
	case token.LSS:
		least = 1
	case token.LEQ:
	case token.GTR:
		low, high, least = x.Y, x.X, 1
	case token.GEQ:
		low, high = x.Y, x.X
	default:
		return oneway.Room{}, false
	}
	if failsWhereTrue {
		low, high, least = high, low, 1-least
	}
	return oneway.Room{Low: w.side(low), High: w.side(high), Least: least}, true
}

func (w *watcher) side(e ast.Expr) oneway.Side {
	e = w.resolve(e)
	if v := w.t.info.Types[e].Value; v != nil {
		n, exact := constant.Int64Val(constant.ToInt(v))
		if exact && !pastChecker(v) {
			return oneway.Side{Constant: true, Value: int(n)}
		}
	} else if read := w.reads[e]; len(read) == 1 {
		return oneway.Side{Value: read[0]}
	}
	return oneway.Side{Value: -1}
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

// callerMarks gives the marks for code a caller runs, and nil for Setup.
func (l *lowerer) callerMarks() *oneway.Marks {
	if l.p == nil || l.r == nil || l.r.index == 0 {
		return nil
	}
	return l.p.marks
}

// written notes the field a store of a caller goes to. Each store of the model
// into a field or a whole object is written by path or store. One through a
// pointer to a single field names no field; see fixed in watcher.read.
func (p place) written() {
	if p.marks == nil {
		return
	}
	if p.last != nil {
		p.marks.Written(p.last.Origin())
	}
	writeAll(p.marks, p.typ)
}

// writeAll notes the fields of a struct that is stored whole.
func writeAll(marks *oneway.Marks, t types.Type) {
	if st, ok := t.Underlying().(*types.Struct); ok {
		for f := range st.Fields() {
			marks.Written(f.Origin())
			writeAll(marks, f.Type())
		}
	}
}
