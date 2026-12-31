package extract

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"os"
	"slices"
	"strings"

	"go.kenn.io/go2tla/internal/tla"
)

// A rule written in Go is a function that takes what Setup returns and
// reports whether a state is allowed. It is never run. Its body is read
// and written as a TLA+ expression over the state the model keeps: the
// object Setup returned is goRoot, a field read through a pointer is a
// read of goHeap, go2tla.All[*T]() is every object of T made so far,
// and go2tla.Done(name) is whether that caller has returned.
//
// A rule reads only what rules need: comparisons of booleans, integers,
// strings and pointers, the ordering of integers and strings, &&, ||, !,
// field reads,
// a map's entry, Load of a typed atomic,
// a variable declared with :=, if, return, and a range over All that
// returns early. Anything else is refused with its position.

// GoRule is a rule a scenario states in Go.
type GoRule struct {
	Name string
	Func ast.Node
	// State is set for a state the scenario has to reach. It is read as a rule
	// is, and is not one that holds.
	State bool
}

// TranslatedRule is a Go rule translated into a TLA+ expression.
type TranslatedRule struct {
	Name, Expr string
}

// RuleExprs translates the rules into TLA+ expressions. When prog is non-nil,
// ranges over go2tla.All use the program's constant type sets instead of
// GoObjects, so the checker compiles the rules without an Assert or INSTANCE.
func RuleExprs(pkg Package, rules []GoRule, callers []string, prog *Program) ([]TranslatedRule, error) {
	l := newLowerer(pkg, prog)
	l.dir, _ = os.Getwd()
	t := &translator{info: pkg.Info, model: l, names: map[types.Object]string{}, callers: callers}
	var out []TranslatedRule
	for _, r := range rules {
		switch {
		case !tla.Name(r.Name):
			t.refuse(r.Func.Pos(), "the rule %q needs a name the checker reads: letters, digits and _, starting with a letter", r.Name)
			continue
		case strings.HasPrefix(r.Name, "Go") || strings.HasPrefix(r.Name, "go"):
			t.refuse(r.Func.Pos(), "the rule %q has a name that starts with Go or go, which the generated modules use", r.Name)
			continue
		}
		t.large = l.wides() || namesLarge(pkg.Info, r.Func)
		out = append(out, TranslatedRule{Name: r.Name, Expr: t.rule(r)})
	}
	if len(t.refusals) > 0 {
		return nil, &Refused{Items: t.refusals}
	}
	return out, nil
}

// translator writes the body of a rule.
type translator struct {
	info  *types.Info
	model *lowerer
	// names holds the TLA+ name of each variable a rule reads: its
	// parameter, a range's variable, a variable declared with :=.
	names    map[types.Object]string
	count    int
	callers  []string
	refusals []Refusal
	// large is set for a rule in which an integer may be past 32 bits: one the
	// model holds, or a constant the rule names. A variable of the rule may
	// have such a constant, so all its comparisons then allow for one.
	large bool
	// marks notes which conditions of the rule the search reads, or is nil.
	marks *ruleMarks
}

func (t *translator) refuse(pos token.Pos, format string, args ...any) {
	t.refusals = append(t.refusals, Refusal{Pos: t.model.position(pos), Message: fmt.Sprintf(format, args...)})
}

// rule writes one rule: its parameter is the object Setup returned.
func (t *translator) rule(r GoRule) string {
	var typ *ast.FuncType
	var body *ast.BlockStmt
	switch f := r.Func.(type) {
	case *ast.FuncLit:
		typ, body = f.Type, f.Body
	case *ast.FuncDecl:
		typ, body = f.Type, f.Body
	}
	if typ == nil || body == nil || len(typ.Params.List) != 1 || len(typ.Params.List[0].Names) > 1 {
		t.refuse(r.Func.Pos(), "a rule takes one value, what Setup returns, and reports whether the state is allowed")
		return "FALSE"
	}
	// A rule that reads only All and Done leaves its parameter unnamed, as
	// func(*db) bool, and then has nothing to read it by.
	for _, name := range typ.Params.List[0].Names {
		if param := t.info.Defs[name]; param != nil {
			t.names[param] = "goRoot"
		}
	}
	t.marks = nil
	if !r.State {
		t.markRule(r.Name, body)
	}
	return t.block(body.List, "FALSE", false)
}

// simplifyIf simplifies a boolean IF-THEN-ELSE when either branch is a
// constant TRUE or FALSE.
func simplifyIf(cond, yes, no string) string {
	switch {
	case yes == "TRUE" && no == "FALSE":
		return cond
	case yes == "FALSE" && no == "TRUE":
		return "(~" + cond + ")"
	case yes == "TRUE":
		return "(" + cond + " \\/ " + no + ")"
	case yes == "FALSE":
		return "((~" + cond + ") /\\ " + no + ")"
	case no == "TRUE":
		return "((~" + cond + ") \\/ " + yes + ")"
	case no == "FALSE":
		return "(" + cond + " /\\ " + yes + ")"
	}
	return "(IF " + cond + " THEN " + yes + " ELSE " + no + ")"
}

// simplifyOr simplifies a disjunction with constant operands.
func simplifyOr(a, b string) string {
	switch {
	case a == "FALSE":
		return b
	case b == "FALSE":
		return a
	case a == "TRUE" || b == "TRUE":
		return "TRUE"
	}
	return "(" + a + " \\/ " + b + ")"
}

// fallsThrough reports whether stmts can reach its end without returning.
func fallsThrough(stmts []ast.Stmt) bool {
	for _, st := range stmts {
		switch s := st.(type) {
		case *ast.ReturnStmt:
			return false
		case *ast.BlockStmt:
			if !fallsThrough(s.List) {
				return false
			}
		case *ast.IfStmt:
			if !fallsThrough(s.Body.List) && !fallsThrough(elseOf(s)) {
				return false
			}
		}
	}
	return true
}

// block writes the rule's return value, or next where the statements
// fall through. In a search over go2tla.All, it writes whether the
// body returns at all. The enclosing range supplies the return value.
func (t *translator) block(stmts []ast.Stmt, next string, search bool) string {
	if len(stmts) == 0 {
		return next
	}
	rest := stmts[1:]
	switch s := stmts[0].(type) {
	case *ast.ReturnStmt:
		if search {
			return "TRUE"
		}
		if len(s.Results) != 1 {
			t.refuse(s.Pos(), "a rule returns one value: write return true or return false")
			return "FALSE"
		}
		return t.expr(s.Results[0])
	case *ast.IfStmt:
		if s.Init != nil {
			t.refuse(s.Pos(), "a rule does not read an if with a statement before its condition: write the statement on its own line")
			return "FALSE"
		}
		cond := t.expr(s.Cond)
		elseStmts := elseOf(s)
		then := func(k string) string {
			return simplifyIf(cond, t.block(s.Body.List, k, search), t.block(elseStmts, k, search))
		}
		if len(rest) == 0 {
			return then(next)
		}
		cont := t.block(rest, next, search)
		// Inline the continuation when at most one branch falls through to it
		// or it is a constant, avoiding an eager LET over an unused path.
		if cont == "TRUE" || cont == "FALSE" || !fallsThrough(s.Body.List) || !fallsThrough(elseStmts) {
			return then(cont)
		}
		k := t.fresh("k")
		return "(LET " + k + " == " + cont + " IN " + then(k) + ")"
	case *ast.AssignStmt:
		name, value, ok := t.declared(s)
		if !ok {
			return "FALSE"
		}
		return "(LET " + name + " == " + value + " IN " + t.block(rest, next, search) + ")"
	case *ast.RangeStmt:
		rng, ok := t.ranged(s)
		if !ok {
			return "FALSE"
		}
		var value string
		if !search {
			var found bool
			value, found = t.returned(s.Body.List)
			if !found {
				t.refuse(s.Pos(), "a range in a rule returns from its body, true or false, as a search does: one that returns nothing says nothing")
				return "FALSE"
			}
		}
		leave := t.enter(rng)
		pred := t.rangeExists(rng, s)
		leave()
		cont := t.block(rest, next, search)
		if rng.empty {
			return cont
		}
		if search {
			return simplifyOr(pred, cont)
		}
		return simplifyIf(pred, value, cont)
	case *ast.BlockStmt:
		return t.block(slices.Concat(s.List, rest), next, search)
	}
	t.refuse(stmts[0].Pos(), "a rule does not read this statement: a rule has if, return, := and a range over go2tla.All")
	return "FALSE"
}

// elseOf is the statements of an if's else branch.
func elseOf(s *ast.IfStmt) []ast.Stmt {
	switch e := s.Else.(type) {
	case *ast.BlockStmt:
		return e.List
	case *ast.IfStmt:
		return []ast.Stmt{e}
	}
	return nil
}

// rangeInfo describes a translated `for _, x := range go2tla.All[*T]()`.
type rangeInfo struct {
	obj     types.Object
	bound   string
	objects string
	typeKey string
	// inHeap is true when objects is a constant GoTypeN set and each element
	// must be guarded by `bound \in DOMAIN goHeap`.
	inHeap bool
	empty  bool
}

// exists quantifies over the objects of the range that have been allocated.
func (r rangeInfo) exists(pred string) string {
	if r.empty {
		return "FALSE"
	}
	if r.inHeap {
		pred = r.bound + " \\in DOMAIN goHeap /\\ " + pred
	}
	return "(\\E " + r.bound + " \\in " + r.objects + " : " + pred + ")"
}

// nestedSearch matches a single inner range whose only statement is
// if condition { return ... }. More complex bodies use ordinary control flow.
func nestedSearch(body []ast.Stmt) (*ast.RangeStmt, ast.Expr) {
	if len(body) != 1 {
		return nil, nil
	}
	r, ok := body[0].(*ast.RangeStmt)
	if !ok || len(r.Body.List) != 1 {
		return nil, nil
	}
	test, ok := r.Body.List[0].(*ast.IfStmt)
	if !ok || test.Init != nil || test.Else != nil || len(test.Body.List) != 1 {
		return nil, nil
	}
	if _, ok := test.Body.List[0].(*ast.ReturnStmt); !ok {
		return nil, nil
	}
	return r, test.Cond
}

// The outer object guarantees an inner range over the same type is
// nonempty. A leading test independent of the inner object can therefore
// run once, before that range. Later tests must also be safe to evaluate
// without the guards that precede them.
func (t *translator) rangeExists(outer rangeInfo, s *ast.RangeStmt) string {
	body := s.Body.List
	loop, condition := nestedSearch(body)
	if loop == nil {
		return outer.exists(t.object(s, t.block(body, "FALSE", true)))
	}
	inner, ok := t.ranged(loop)
	if !ok {
		return "FALSE"
	}
	defer t.enter(inner)()
	object := t.objects()
	if outer.typeKey != inner.typeKey {
		return outer.exists(t.object(s, inner.exists(t.object(loop, t.block(loop.Body.List, "FALSE", true)))))
	}
	var before, inside []string
	// The log must not change how a rule is evaluated. Where an operand is
	// moved, the operands are read in other states than in Go, so nothing is
	// recorded of them.
	if t.marks != nil && t.moves(condition, outer.obj, inner.obj) {
		m := t.marks
		m.rule.Moved(m.partsOf(condition))
		t.marks = nil
		defer func() { t.marks = m }()
	}
	// Descend only through parentheses and conjunctions, in Go's order.
	ast.Inspect(condition, func(n ast.Node) bool {
		switch x := n.(type) {
		case nil, *ast.ParenExpr:
			return true
		case *ast.BinaryExpr:
			if x.Op == token.LAND {
				return true
			}
		}
		part := n.(ast.Expr)
		expr := t.expr(part)
		if !t.model.info.references(part, inner.obj) && (len(inside) == 0 || t.hoists(part, outer.obj)) {
			before = append(before, expr)
		} else {
			inside = append(inside, expr)
		}
		return false
	})
	if len(inside) == 0 {
		inside, before = before, nil
	}
	pred := inner.exists(strings.Join(inside, " /\\ "))
	if len(before) != 0 {
		pred = strings.Join(before, " /\\ ") + " /\\ " + pred
	}
	// The inner range has an object wherever the outer one does.
	return outer.exists(object(s, object(loop, pred)))
}

// moves reports that rangeExists reads an operand of the condition before one
// that Go reads first.
func (t *translator) moves(condition ast.Expr, outer, inner types.Object) bool {
	stays := false
	for _, x := range operandsOf(condition, token.LAND) {
		x = ast.Unparen(x)
		switch {
		case t.model.info.references(x, inner):
			stays = true
		case stays && t.hoists(x, outer):
			return true
		}
	}
	return false
}

// hoists reports an operand that rangeExists may read before the ones in front
// of it. One that compares a value the check may not know ends the check there,
// so it stays behind them.
func (t *translator) hoists(expr ast.Expr, outer types.Object) bool {
	known := true
	operands(expr, func(e ast.Expr) {
		if x, ok := ast.Unparen(e).(*ast.BinaryExpr); ok {
			known = known && !t.mayStop(x.X) && !t.mayStop(x.Y)
		}
	})
	return known && safeToHoist(t.info, expr, outer)
}

// mayStop reports a side of a comparison at which compared may end the check.
func (t *translator) mayStop(e ast.Expr) bool {
	if t.info.Types[e].Value != nil {
		return false
	}
	k, _ := t.model.kindOf(t.info.TypeOf(e))
	return k == duration && t.model.elapses() || (k == integer || k == text) && t.model.unknowns()
}

// safeToHoist reports whether expr can be evaluated ahead of earlier conjuncts
// without introducing a nil dereference. Only direct non-pointer field reads
// on outerObj (guaranteed non-nil in DOMAIN goHeap), identifiers, literals,
// and boolean/comparison operations over them are allowed.
func safeToHoist(info *types.Info, expr ast.Expr, outerObj types.Object) bool {
	switch x := ast.Unparen(expr).(type) {
	case *ast.Ident, *ast.BasicLit:
		return true
	case *ast.UnaryExpr:
		return safeToHoist(info, x.X, outerObj)
	case *ast.BinaryExpr:
		return safeToHoist(info, x.X, outerObj) && safeToHoist(info, x.Y, outerObj)
	case *ast.SelectorExpr:
		id, ok := ast.Unparen(x.X).(*ast.Ident)
		if !ok || info.Uses[id] != outerObj {
			return false
		}
		sel := info.Selections[x]
		if sel == nil || sel.Kind() != types.FieldVal {
			return false
		}
		typ := info.TypeOf(x.X)
		if ptr, ok := typ.Underlying().(*types.Pointer); ok {
			typ = ptr.Elem()
		}
		// A promoted field reached through another pointer is unsafe.
		for _, index := range sel.Index() {
			st, ok := typ.Underlying().(*types.Struct)
			if !ok {
				return false
			}
			typ = st.Field(index).Type()
		}
		return true
	default:
		return false
	}
}

// returned gives the value every return in a range's body gives. A range
// is a search, so they all give one: true where a match is enough, false
// where one breaks the rule.
func (t *translator) returned(stmts []ast.Stmt) (string, bool) {
	var yes, no bool
	for _, s := range stmts {
		ast.Inspect(s, func(n ast.Node) bool {
			if r, ok := n.(*ast.ReturnStmt); ok && len(r.Results) != 1 {
				t.refuse(r.Pos(), "a rule returns one value: write return true or return false")
				return false
			}
			if r, ok := n.(*ast.ReturnStmt); ok && len(r.Results) == 1 {
				tv := t.info.Types[r.Results[0]]
				if tv.Value == nil || tv.Value.Kind() != constant.Bool {
					t.refuse(r.Pos(), "a return inside a range of a rule gives true or false, as a search does")
					return false
				}
				if constant.BoolVal(tv.Value) {
					yes = true
				} else {
					no = true
				}
			}
			_, lit := n.(*ast.FuncLit)
			return !lit
		})
	}
	if yes && no {
		t.refuse(stmts[0].Pos(), "the returns inside a range of a rule give one value, true or false: split the rule in two")
		return "FALSE", true
	}
	return boolText(yes), yes || no
}

// declared reads x := e.
func (t *translator) declared(s *ast.AssignStmt) (string, string, bool) {
	if s.Tok != token.DEFINE || len(s.Lhs) != 1 || len(s.Rhs) != 1 {
		t.refuse(s.Pos(), "a rule declares one variable at a time with :=, and assigns nothing")
		return "", "", false
	}
	id, ok := s.Lhs[0].(*ast.Ident)
	obj := t.info.Defs[id]
	if !ok || obj == nil {
		t.refuse(s.Pos(), "a rule declares one variable at a time with :=")
		return "", "", false
	}
	value := t.expr(s.Rhs[0])
	return t.bind(obj), value, true
}

// bind gives a variable of the rule a TLA+ name of its own.
func (t *translator) bind(obj types.Object) string {
	name := t.fresh(obj.Name())
	t.names[obj] = name
	return name
}

// fresh gives a TLA+ name no other part of the rule has.
func (t *translator) fresh(what string) string {
	t.count++
	return fmt.Sprintf("r%d_%s", t.count, what)
}

// ranged reads `for _, x := range go2tla.All[*T]()`: the name of x,
// and the objects it ranges over.
func (t *translator) ranged(s *ast.RangeStmt) (rangeInfo, bool) {
	call, ok := ast.Unparen(s.X).(*ast.CallExpr)
	if !ok || !t.helper(call, "All") || len(call.Args) != 0 {
		t.refuse(s.Pos(), "a rule ranges only over go2tla.All[*T](), every object of a type")
		return rangeInfo{}, false
	}
	if s.Key != nil {
		if id, ok := s.Key.(*ast.Ident); !ok || id.Name != "_" {
			t.refuse(s.Pos(), "a range over go2tla.All in a rule has no index: write for _, x := range")
			return rangeInfo{}, false
		}
	}
	id, ok := s.Value.(*ast.Ident)
	if !ok || s.Tok != token.DEFINE {
		t.refuse(s.Pos(), "a range over go2tla.All in a rule declares its variable: write for _, x := range")
		return rangeInfo{}, false
	}
	var named *types.Named
	if slice, ok := t.info.TypeOf(s.X).(*types.Slice); ok {
		if pointer, ok := types.Unalias(slice.Elem()).(*types.Pointer); ok {
			named, _ = types.Unalias(pointer.Elem()).(*types.Named)
		}
	}
	if named == nil {
		t.refuse(s.Pos(), "go2tla.All in a rule takes a pointer to a struct type of the package, as All[*candidate]")
		return rangeInfo{}, false
	}
	obj := t.info.Defs[id]
	if obj == nil {
		t.refuse(s.Pos(), "a range over go2tla.All in a rule declares its variable: write for _, x := range")
		return rangeInfo{}, false
	}
	tname := typeName(t.model.pkg.Pkg, named)
	bound := t.bind(obj)
	if t.model.p != nil {
		name, alike := t.model.p.of(named, tname)
		if alike {
			t.refuse(s.Pos(), "go2tla.All[*%s]() cannot tell the objects of this type from those of another the scenario makes, which prints the same: a type of one name is declared in two places, so rename one", tname)
			return rangeInfo{}, false
		}
		tname = name
		if op, empty, ok := t.model.p.TypeSet(tname); ok {
			return rangeInfo{obj: obj, bound: bound, objects: op, typeKey: tname, inHeap: !empty, empty: empty}, true
		}
	}
	return rangeInfo{obj: obj, bound: bound, objects: "GoObjects(" + quote(tname) + ")", typeKey: tname}, true
}

// helper reports a call of go2tla's function name.
func (t *translator) helper(call *ast.CallExpr, name string) bool {
	fun := ast.Unparen(call.Fun)
	if index, ok := fun.(*ast.IndexExpr); ok {
		fun = index.X
	}
	// Only a direct name may precede a type argument.
	if _, wrapped := fun.(*ast.ParenExpr); wrapped {
		return false
	}
	fn := t.model.functionOf(fun)
	return fn != nil && fn.Pkg() != nil && fn.Pkg().Path() == "go.kenn.io/go2tla" && fn.Name() == name
}

// expr writes an expression of a rule, and marks one that is a condition.
func (t *translator) expr(e ast.Expr) string {
	if t.marks == nil {
		return t.plain(e)
	}
	w := t.marks.watcher
	from := len(w.log)
	text := w.read(e, t.plain(e), from)
	w.reads[e] = slices.Clone(w.log[from:])
	if n, ok := t.marks.parts[e]; ok {
		t.marks.rule.Reads(n, w.log[from:])
		if _, compares := e.(*ast.BinaryExpr); !compares && len(w.log) == from+1 && w.log[from] >= 0 {
			t.marks.rule.Flag(n)
		}
		if onTrue, ok := t.marks.failing[e]; ok {
			if room, ok := w.room(e, onTrue); ok {
				t.marks.rule.Compares(n, room)
			}
		}
		return t.marks.of(n, text)
	}
	return text
}

func (t *translator) plain(e ast.Expr) string {
	tv := t.info.Types[e]
	if tv.Value != nil {
		switch tv.Value.Kind() {
		case constant.Bool:
			return boolText(constant.BoolVal(tv.Value))
		case constant.Int:
			if n, exact := constant.Int64Val(tv.Value); exact && isDuration(tv.Type) {
				return spanText(n)
			}
			if pastChecker(tv.Value) {
				return wideText(tv.Value)
			}
			n, _ := constant.Int64Val(tv.Value)
			return number(n)
		case constant.String:
			// One the model cannot hold as text is refused, not changed.
			text := constant.StringVal(tv.Value)
			if why := unkept(text); why != "" {
				t.refuse(e.Pos(), "%s %s", types.ExprString(e), why)
				return `""`
			}
			return quote(text)
		}
	}
	if tv.IsNil() {
		return `""`
	}
	switch x := e.(type) {
	case *ast.ParenExpr:
		return t.expr(x.X)
	case *ast.Ident:
		if name, ok := t.names[t.info.Uses[x]]; ok {
			return name
		}
		t.refuse(x.Pos(), "a rule reads its parameter, the variables it declares and constants, and %s is none of them", x.Name)
		return "FALSE"
	case *ast.UnaryExpr:
		if x.Op == token.NOT {
			return "(~" + t.expr(x.X) + ")"
		}
	case *ast.BinaryExpr:
		switch x.Op {
		case token.LAND, token.LOR:
			op := map[token.Token]string{token.LAND: "/\\", token.LOR: "\\/"}[x.Op]
			return "(" + t.expr(x.X) + " " + op + " " + t.expr(x.Y) + ")"
		case token.EQL, token.NEQ:
			// The model holds these as values the checker compares as Go
			// does. A nil pointer is "".
			for _, side := range []ast.Expr{x.X, x.Y} {
				if tv := t.info.Types[side]; !tv.IsNil() && !simple(tv.Type) {
					t.refuse(x.Pos(), "a rule compares booleans, integers, strings and pointers to structs, and %s is of type %s", types.ExprString(side), tv.Type)
					return "FALSE"
				}
			}
			if l := t.model; l.handle(t.info.TypeOf(x.X)) && l.handle(t.info.TypeOf(x.Y)) {
				t.refuse(x.Pos(), "a rule compares %s with nil only: the check may not know which object one another package gave is", types.TypeString(t.info.TypeOf(x.X), l.qualify))
				return "FALSE"
			}
			if t.wide(x.X) {
				return t.wideOrder(x)
			}
			op := map[token.Token]string{token.EQL: "=", token.NEQ: "#"}[x.Op]
			return "(" + t.compared(x.X) + " " + op + " " + t.compared(x.Y) + ")"
		case token.LSS, token.LEQ, token.GTR, token.GEQ:
			typ := t.info.TypeOf(x.X)
			if isString(typ) || isDuration(typ) {
				return t.model.inOrder(typ, x.Op, t.compared(x.X), t.compared(x.Y))
			}
			if !isInteger(typ) {
				t.refuse(x.Pos(), "a rule orders integers, strings and durations only, and %s is of type %s", types.ExprString(x.X), typ)
				return "FALSE"
			}
			if t.wide(x.X) {
				return t.wideOrder(x)
			}
			return "(" + t.compared(x.X) + " " + x.Op.String() + " " + t.compared(x.Y) + ")"
		}
	case *ast.SelectorExpr:
		return t.read(x, false)
	case *ast.IndexExpr:
		// A map's entry, or the zero value where the map does not hold
		// the key. A nil map holds none. An entry that is a struct is read
		// for its fields, as rows["a"].state.
		if m, ok := t.info.TypeOf(x.X).Underlying().(*types.Map); ok && simple(m.Key()) && (simple(m.Elem()) || structValue(m.Elem())) {
			return t.mapEntry(x, "", m.Elem())
		}
	case *ast.CallExpr:
		// The value a typed atomic holds, as c.n.Load().
		if sel, ok := ast.Unparen(x.Fun).(*ast.SelectorExpr); ok && sel.Sel.Name == "Load" && len(x.Args) == 0 {
			l := t.model
			if on, ok := ast.Unparen(sel.X).(*ast.SelectorExpr); ok {
				typ := t.info.TypeOf(on)
				// Through a pointer, Load reads the cell the pointer names.
				p, ok := typ.Underlying().(*types.Pointer)
				cell := ok && l.cellPointer(typ) && l.atomicValue(p.Elem()) != nil
				if l.atomicValue(typ) == nil && !cell {
					break
				}
				if l.p != nil && l.p.followed != "" {
					t.refuse(x.Pos(), mixedOrigins, types.ExprString(sel), l.p.followed)
					return "FALSE"
				}
				if cell {
					return "goHeap[" + t.read(on, true) + "]" + l.cellField(p.Elem())
				}
				return t.read(on, true)
			}
		}
		if t.helper(x, "Done") && len(x.Args) == 1 {
			if v := t.info.Types[x.Args[0]].Value; v != nil && v.Kind() == constant.String {
				name := constant.StringVal(v)
				if !slices.Contains(t.callers, name) {
					t.refuse(x.Pos(), "go2tla.Done(%q) names no caller of the scenario: its callers are %s", name, strings.Join(t.callers, ", "))
					return "FALSE"
				}
				return "GoDone(" + quote(name) + ")"
			}
			t.refuse(x.Pos(), "go2tla.Done in a rule takes the name of a caller as a constant")
			return "FALSE"
		}
	}
	t.refuse(e.Pos(), "a rule does not read %s: a rule has comparisons, &&, ||, !, field reads, go2tla.Done and a range over go2tla.All. Arithmetic is not read: compare the values instead", types.ExprString(e))
	return "FALSE"
}

// compared reads one side of a comparison, or a key. A rule cannot ask how much time
// passed between two clock readings, nor read a number or a text the check
// does not know, so one that does ends the check.
func (t *translator) compared(e ast.Expr) string {
	value := t.expr(e)
	if t.info.Types[e].Value != nil {
		return value
	}
	switch k, _ := t.model.kindOf(t.info.TypeOf(e)); {
	case k == duration && t.model.elapses():
		return "GoGapLength(" + value + ")"
	case (k == integer || k == text) && t.model.unknowns():
		return "GoKnownValue(" + value + ")"
	}
	return value
}

// wide reports an integer that may be past 32 bits.
func (t *translator) wide(e ast.Expr) bool {
	typ := t.info.TypeOf(e)
	return t.large && isInteger(typ) && !isDuration(typ)
}

// wideOrder writes such a comparison. The operators end the check at a number
// it does not know.
func (t *translator) wideOrder(x *ast.BinaryExpr) string {
	a, b, op, not := t.expr(x.X), t.expr(x.Y), "GoIntLess", "~"
	switch x.Op {
	case token.EQL:
		op, not = "GoIntSame", ""
	case token.NEQ:
		op = "GoIntSame"
	case token.LSS:
		not = ""
	case token.GTR:
		a, b, not = b, a, ""
	case token.LEQ:
		a, b = b, a
	}
	return "(" + not + op + "(" + a + ", " + b + "))"
}

// simple reports a type a rule compares: a boolean, an integer, a string,
// or a pointer to a struct.
func simple(t types.Type) bool {
	switch u := t.Underlying().(type) {
	case *types.Basic:
		return u.Info()&(types.IsBoolean|types.IsInteger|types.IsString) != 0 && u.Kind() != types.Uintptr
	case *types.Pointer:
		return structValue(u.Elem())
	}
	return false
}

// isInteger reports an integer type.
func isInteger(t types.Type) bool {
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Info()&types.IsInteger != 0
}
