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
	// known holds the watch of each place that reads a value.
	known map[ast.Expr]int
	// log lists the watches as the rule reads them, with a note for a value that
	// has none, and reads those of each expression.
	log   []int
	reads map[ast.Expr][]int
	// found is the place the last selector read, or nil for an entry of a map.
	found *place
	// given holds what each variable of the rule stands for.
	given map[types.Object]ast.Expr
}

func newWatcher(t *translator, m *ruleMarks, body *ast.BlockStmt) *watcher {
	w := &watcher{t: t, rule: m.rule, known: map[ast.Expr]int{}, reads: map[ast.Expr][]int{}, given: map[types.Object]ast.Expr{}}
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
				w.log = append(w.log, oneway.LoopObject)
			}
		}
		return value
	case *ast.SelectorExpr, *ast.IndexExpr:
	case *ast.CallExpr:
		sel, ok := ast.Unparen(x.Fun).(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Load" || len(x.Args) != 0 {
			w.log = append(w.log, oneway.NotFollowed) // whether a caller is done changes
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
		w.log = append(w.log[:from], oneway.NotFollowed)
		return value
	}
	at := ""
	if found != nil && numberField(info, e) != nil {
		at = spot(*found)
	}
	n, ok := w.known[e]
	if !ok {
		// A pointer to the field alone may be written through.
		alias = alias || slices.ContainsFunc(fields, func(f any) bool { return w.t.model.inCell(f.(*types.Var)) })
		c := oneway.Condition{Pos: w.t.model.position(e.Pos()), Text: types.ExprString(e)}
		n = w.rule.Watch(c, fields, way, oneway.Value{
			Pointer: isPointer(typ), Hidden: isString(typ), Alias: alias || strings.Contains(way, "["), Loop: root != nil && w.varies(root),
		}, at != "")
		w.known[e] = n
	}
	w.log = append(w.log[:from], n)
	name := w.t.fresh("read")
	return "(LET " + name + " == " + value + " IN IF " + w.rule.Read(n, name, at) + " THEN " + name + " ELSE " + name + ")"
}

// fields gives the fields a value is read from, outermost first, or nil where
// it is not read from fields alone, and the way to it: the fields by their
// declaration, and the keys of map entries as written. root is the variable it
// starts at.
func (w *watcher) fields(path ast.Expr) (fields []any, way string, root *ast.Ident) {
	for {
		switch x := ast.Unparen(path).(type) {
		case *ast.SelectorExpr:
			sel := w.t.info.Selections[x]
			if sel == nil || sel.Kind() != types.FieldVal {
				return nil, "", nil
			}
			through := selected(sel)
			if through == nil {
				return nil, "", nil
			}
			for _, v := range slices.Backward(through) {
				fields = append(fields, v)
				way = fmt.Sprintf(".%p", v) + way
			}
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

// selected gives the fields a selector goes through, with those of embedded
// structs that the source leaves out. It gives nil where one is of a struct type
// without a name: each place that writes such a type out declares its fields
// again, so a store to one of them would not be known for a store to this one.
func selected(sel *types.Selection) []*types.Var {
	var fields []*types.Var
	t := sel.Recv()
	for _, i := range sel.Index() {
		if p, ok := t.Underlying().(*types.Pointer); ok {
			t = p.Elem()
		}
		if _, unnamed := types.Unalias(t).(*types.Struct); unnamed {
			return nil
		}
		f := t.Underlying().(*types.Struct).Field(i)
		fields = append(fields, f.Origin())
		t = f.Type()
	}
	return fields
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

// picks reports a condition that only picks the object of a loop, as
// p == h.right or a != b.
func (w *watcher) picks(e ast.Expr) bool {
	picks := true
	operands(e, func(x ast.Expr) {
		c, ok := ast.Unparen(x).(*ast.BinaryExpr)
		picks = picks && ok && (w.varies(c.X) && isPointer(w.t.info.TypeOf(c.Y)) || w.varies(c.Y) && isPointer(w.t.info.TypeOf(c.X)))
	})
	return picks
}

// varies reports the variable of a loop. The object of the rule is one and the
// same.
func (w *watcher) varies(e ast.Expr) bool {
	id, ok := w.resolve(e).(*ast.Ident)
	if !ok || !isPointer(w.t.info.TypeOf(id)) {
		return false
	}
	v, ok := w.t.info.Uses[id].(*types.Var)
	return ok && w.t.names[v] != "goRoot"
}

// room gives how far a comparison of two integers is from its other answer, or
// false for any other condition.
func (w *watcher) room(e ast.Expr) (oneway.Room, bool) {
	x, ok := w.resolve(e).(*ast.BinaryExpr)
	if !ok || !isInteger(w.t.info.TypeOf(x.X)) {
		return oneway.Room{}, false
	}
	switch x.Op {
	case token.EQL, token.NEQ:
		return oneway.Room{Equal: true}, true
	case token.LSS:
		return oneway.Room{Low: w.side(x.X), High: w.side(x.Y), Least: 1}, true
	case token.LEQ:
		return oneway.Room{Low: w.side(x.X), High: w.side(x.Y)}, true
	case token.GTR:
		return oneway.Room{Low: w.side(x.Y), High: w.side(x.X), Least: 1}, true
	case token.GEQ:
		return oneway.Room{Low: w.side(x.Y), High: w.side(x.X)}, true
	}
	return oneway.Room{}, false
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
	return oneway.Side{Value: oneway.NotFollowed}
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
