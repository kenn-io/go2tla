package extract

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
)

// A followed body holds only what the model reads as Go runs it: private
// scalar fields, locals, len and an index of a string, conversions,
// arithmetic, comparisons, if, for and break. The list is of what is
// admitted, so code of a kind it does not name refuses the check. A call in
// the body gets its own decision when it is lowered (see treeCall).
//
// A body of an opened package also makes and links objects of the types the
// opening holds field by field: it may use pointers to those structs and
// their fields, the address of a field, maps, nil and several results, the
// zero time, a new error of a constant text, and Lock and Unlock. A function
// value there is nil: a branch that would need another is left out where the
// check can tell that it never runs (see pruning.go), and refused elsewhere.

// A preflight walks one body in the types the call gives it.
type preflight struct {
	l    *lowerer
	info typeView
	// heap is set for a body of an opened package.
	heap  bool
	fixed fixedValues
	// guarded is set on the right of && and ||, where the model cannot make
	// an object.
	guarded bool
	at      token.Pos
	why     string
}

// preflight gives the first thing in a body that the list does not admit,
// or "".
func (l *lowerer) preflight(b *body, sig *types.Signature, info typeView, known map[*types.Var]constant.Value) (token.Pos, string) {
	p := &preflight{l: l, info: info, heap: l.opensPackage(b.pkg)}
	p.fixed = fixedValues{info: info, known: known, heap: p.heap}
	if !p.heap && !l.plainSignature(sig) {
		return b.decl.Pos(), "it takes or returns something other than booleans, integers, strings and structs that keep those private"
	}
	for _, tuple := range []*types.Tuple{taken(sig), sig.Results()} {
		for v := range tuple.Variables() {
			if sig.Variadic() || !p.holds(v.Type()) {
				return b.decl.Pos(), "it takes or returns a " + types.TypeString(v.Type(), l.qualify)
			}
		}
	}
	p.stmts(b.decl.Body.List)
	return p.at, p.why
}

// holds reports a type of a value the body may keep.
func (p *preflight) holds(t types.Type) bool {
	if t == nil {
		return false
	}
	if p.l.plainValue(t) {
		return true
	}
	if !p.heap {
		return false
	}
	if isError(t) || isTime(t) || isFunc(t) {
		return true
	}
	switch u := types.Unalias(t).(type) {
	case *types.Pointer:
		return p.structs(u.Elem())
	case *types.Map:
		return leafScalar(u.Key()) != 0 && p.holds(u.Elem())
	}
	return false
}

// structs reports a struct whose fields the body may reach.
func (p *preflight) structs(t types.Type) bool {
	return p.heap && p.l.opened(t) && structValue(t)
}

func (p *preflight) refuse(n ast.Node, format string, args ...any) {
	if p.why == "" {
		p.at, p.why = n.Pos(), fmt.Sprintf(format, args...)
	}
}

func (p *preflight) stmts(list []ast.Stmt) {
	for _, s := range list {
		p.stmt(s)
	}
}

func (p *preflight) stmt(s ast.Stmt) {
	switch s := s.(type) {
	case nil, *ast.EmptyStmt:
	case *ast.BlockStmt:
		p.stmts(s.List)
	case *ast.ReturnStmt:
		p.exprs(s.Results)
	case *ast.IfStmt:
		p.stmt(s.Init)
		p.expr(s.Cond)
		v := p.fixed.of(s.Cond)
		if v == nil || constant.BoolVal(v) {
			p.stmt(s.Body)
		}
		if v == nil || !constant.BoolVal(v) {
			p.stmt(s.Else)
		}
	case *ast.ForStmt:
		p.stmt(s.Init)
		if s.Cond != nil {
			p.expr(s.Cond)
		}
		p.stmt(s.Post)
		p.stmt(s.Body)
	case *ast.BranchStmt:
		if s.Tok != token.BREAK || s.Label != nil {
			p.refuse(s, "it uses %s", s.Tok)
		}
	case *ast.IncDecStmt:
		p.target(s.X)
	case *ast.ExprStmt:
		call, ok := ast.Unparen(s.X).(*ast.CallExpr)
		if !ok || !p.heap {
			p.refuse(s, "it runs %s for its effect", types.ExprString(s.X))
			return
		}
		p.call(call)
	case *ast.AssignStmt:
		if op, ok := operators[s.Tok]; !ok && s.Tok != token.ASSIGN && s.Tok != token.DEFINE {
			p.refuse(s, "it uses the operator %s", s.Tok)
		} else if ok {
			p.operator(s, op)
		}
		for _, e := range s.Lhs {
			p.target(e)
		}
		p.exprs(s.Rhs)
	case *ast.DeclStmt:
		decl, _ := s.Decl.(*ast.GenDecl)
		if decl == nil || decl.Tok != token.VAR && decl.Tok != token.CONST {
			p.refuse(s, "it declares something other than a variable or a constant")
			return
		}
		if decl.Tok == token.CONST {
			return
		}
		for _, spec := range decl.Specs {
			spec := spec.(*ast.ValueSpec)
			for _, name := range spec.Names {
				p.target(name)
			}
			p.exprs(spec.Values)
		}
	default:
		p.refuse(s, "it holds a statement the check does not follow into a library (%T)", s)
	}
}

// target admits an assignment to a local variable and, in the heap, to a
// field or a map entry.
func (p *preflight) target(e ast.Expr) {
	if isBlank(e) {
		return
	}
	id, ok := ast.Unparen(e).(*ast.Ident)
	if !ok && p.heap {
		switch x := ast.Unparen(e).(type) {
		case *ast.SelectorExpr, *ast.IndexExpr:
			p.expr(x)
			return
		}
	}
	if !ok {
		p.refuse(e, "it assigns to %s", types.ExprString(e))
		return
	}
	p.local(id)
}

func (p *preflight) local(id *ast.Ident) {
	v, ok := p.info.ObjectOf(id).(*types.Var)
	if !ok || !localVar(v) {
		p.refuse(id, "it uses %s, which is no local variable", id.Name)
	} else if !p.holds(v.Type()) {
		p.refuse(id, "its variable %s is a %s", id.Name, types.TypeString(v.Type(), p.l.qualify))
	}
}

func (p *preflight) exprs(list []ast.Expr) {
	for _, e := range list {
		p.expr(e)
	}
}

func (p *preflight) operator(at ast.Node, op token.Token) {
	switch op {
	case token.ADD, token.SUB, token.MUL, token.QUO, token.REM,
		token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ,
		token.LAND, token.LOR, token.NOT:
	default:
		p.refuse(at, "it uses the operator %s", op)
	}
}

func (p *preflight) expr(e ast.Expr) {
	tv := p.info.value(e)
	if call, ok := ast.Unparen(e).(*ast.CallExpr); ok && tv.Value == nil {
		// The results of a call are checked with the function it runs.
		p.call(call)
		return
	}
	if x, ok := ast.Unparen(e).(*ast.IndexExpr); ok && p.heap && tv.Value == nil {
		// v, ok := m[k] has the two types, so ask the map.
		if m, ok := p.info.TypeOf(x.X).Underlying().(*types.Map); ok && p.holds(m) {
			p.expr(x.X)
			p.expr(x.Index)
			return
		}
	}
	if tv.IsNil() && p.heap {
		return
	}
	if !p.holds(tv.Type) {
		p.refuse(e, "%s is a %s", types.ExprString(e), types.TypeString(tv.Type, p.l.qualify))
		return
	}
	if tv.Value != nil {
		return
	}
	switch x := e.(type) {
	case *ast.ParenExpr:
		p.expr(x.X)
	case *ast.Ident:
		p.local(x)
	case *ast.UnaryExpr:
		if x.Op == token.AND {
			p.address(x)
			return
		}
		p.operator(x, x.Op)
		p.expr(x.X)
	case *ast.BinaryExpr:
		p.operator(x, x.Op)
		p.expr(x.X)
		outer := p.guarded
		p.guarded = outer || x.Op == token.LAND || x.Op == token.LOR
		p.expr(x.Y)
		p.guarded = outer
	case *ast.IndexExpr:
		if !isString(p.info.TypeOf(x.X)) {
			p.refuse(x, "it indexes %s", types.ExprString(x.X))
			return
		}
		p.expr(x.X)
		p.expr(x.Index)
	case *ast.SelectorExpr:
		p.field(x)
	case *ast.CompositeLit:
		p.literal(x)
	default:
		p.refuse(e, "it evaluates %s", types.ExprString(e))
	}
}

func (p *preflight) literal(x *ast.CompositeLit) {
	if isTime(p.info.TypeOf(x)) && len(x.Elts) > 0 {
		p.refuse(x, "it makes the time %s", types.ExprString(x))
	}
	for _, elt := range x.Elts {
		if kv, ok := elt.(*ast.KeyValueExpr); ok {
			elt = kv.Value
		}
		p.expr(elt)
	}
}

// field admits a path of fields, each declared by the struct it is read
// from. A struct on the way is no value of its own.
func (p *preflight) field(x *ast.SelectorExpr) {
	sel := p.info.base.Selections[x]
	t := p.info.TypeOf(x.X)
	at := t
	if t != nil {
		if ptr, ok := t.Underlying().(*types.Pointer); ok {
			at = ptr.Elem()
		}
	}
	if sel == nil || sel.Kind() != types.FieldVal || len(sel.Index()) != 1 || !p.l.sealedScalar(t) && !p.structs(at) {
		p.refuse(x, "it reads %s", types.ExprString(x))
		return
	}
	if isFunc(sel.Type()) && sel.Obj().Exported() {
		p.refuse(x, "any package may set the function %s", types.ExprString(x))
		return
	}
	if inner, ok := ast.Unparen(x.X).(*ast.SelectorExpr); ok {
		p.field(inner)
		return
	}
	p.expr(x.X)
}

// address admits &T{...} of an opened struct and the address of a field.
func (p *preflight) address(x *ast.UnaryExpr) {
	switch of := ast.Unparen(x.X).(type) {
	case *ast.CompositeLit:
		p.literal(of)
	case *ast.SelectorExpr:
		p.field(of)
	default:
		p.refuse(x, "it takes the address %s", types.ExprString(x))
	}
}

func (p *preflight) call(call *ast.CallExpr) {
	if p.info.value(call.Fun).IsType() {
		to, from := leafScalar(p.info.TypeOf(call)), types.BasicInfo(0)
		if len(call.Args) == 1 {
			from = leafScalar(p.info.TypeOf(call.Args[0]))
		}
		if to == 0 || to != from {
			p.refuse(call, "it converts with %s", types.ExprString(call))
			return
		}
		p.expr(call.Args[0])
		return
	}
	switch obj, on := callTarget(p.info.base, call.Fun); fn := obj.(type) {
	case *types.Builtin:
		if p.heap && p.builtin(call, fn.Name()) {
			return
		}
		if fn.Name() != "len" || !isString(p.info.TypeOf(call.Args[0])) {
			p.refuse(call, "it calls %s", types.ExprString(call))
			return
		}
	case *types.Func:
		if p.heap && exactCall(p.info, call, fn) {
			if p.guarded {
				p.refuse(call, "it calls %s on the right of && or ||", types.ExprString(call.Fun))
			}
			if lock, ok := ast.Unparen(on).(*ast.SelectorExpr); on != nil && !ok {
				p.refuse(call, "it locks %s, which is no field", types.ExprString(on))
			} else if ok {
				p.field(lock)
			}
			p.exprs(call.Args)
			return
		}
		if on != nil {
			p.expr(on)
		}
	default:
		p.refuse(call, "it calls %s, and the check cannot tell which function that runs", types.ExprString(call.Fun))
		return
	}
	p.exprs(call.Args)
}

// builtin admits a map made empty, a zero struct and a delete.
func (p *preflight) builtin(call *ast.CallExpr, name string) bool {
	switch name {
	case "make", "new":
		if len(call.Args) != 1 || !p.holds(p.info.TypeOf(call)) {
			return false
		}
		_, isMap := p.info.TypeOf(call).Underlying().(*types.Map)
		return isMap == (name == "make")
	case "delete":
		p.exprs(call.Args)
		return true
	}
	return false
}
