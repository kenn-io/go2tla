// Package process defines the Go source subset the generator can model: one
// call of a function, with its branches, loops, deferred calls, channel
// operations, the goroutines it starts and the function literals it calls in
// place.
package process

import (
	"go/ast"
	"go/token"
	"go/types"
	"iter"
	"strings"
)

func Marked(fn *ast.FuncDecl) bool {
	if fn.Doc == nil {
		return false
	}
	for _, c := range fn.Doc.List {
		if strings.TrimSpace(c.Text) == "//tla:process" {
			return true
		}
	}
	return false
}

// Deref follows the single pointer Go permits at a selector.
func Deref(t types.Type) types.Type {
	if p, ok := t.Underlying().(*types.Pointer); ok {
		return p.Elem()
	}
	return t
}

// StructField resolves one index of a selection, or returns nil for
// incomplete type information. The caller handles any indirection.
func StructField(t types.Type, index int) *types.Var {
	st, ok := t.Underlying().(*types.Struct)
	if !ok || index >= st.NumFields() {
		return nil
	}
	return st.Field(index)
}

// Receiver returns the receiver's type name without pointer or type
// parameters, or "" for a plain function.
func Receiver(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return ""
	}
	return TypeName(fn.Recv.List[0].Type)
}

// TypeName strips pointers, parentheses and type arguments from a local
// type. Qualified names and unnamed types have no local identifier.
func TypeName(t ast.Expr) string {
	for {
		switch x := t.(type) {
		case *ast.StarExpr:
			t = x.X
		case *ast.ParenExpr:
			t = x.X
		case *ast.IndexExpr:
			t = x.X
		case *ast.IndexListExpr:
			t = x.X
		case *ast.Ident:
			return x.Name
		default:
			return ""
		}
	}
}

// NamedFields visits the names in declaration order. Unnamed fields
// occupy a position even though no identifier is yielded.
func NamedFields(lists ...*ast.FieldList) iter.Seq2[int, *ast.Ident] {
	return func(yield func(int, *ast.Ident) bool) {
		i := 0
		for _, list := range lists {
			if list == nil {
				continue
			}
			for _, field := range list.List {
				for j, id := range field.Names {
					if !yield(i+j, id) {
						return
					}
				}
				i += max(1, len(field.Names))
			}
		}
	}
}

// EnclosingBody returns the innermost function body in an AST ancestor
// stack, or nil for a package-level expression.
func EnclosingBody(stack []ast.Node) *ast.BlockStmt {
	for i := len(stack) - 1; i >= 0; i-- {
		switch f := stack[i].(type) {
		case *ast.FuncDecl:
			return f.Body
		case *ast.FuncLit:
			return f.Body
		}
	}
	return nil
}

// Targets returns the left sides a statement assigns to. A var declaration
// counts when it gives a value. A range statement assigns its key and value
// once per element.
func Targets(n ast.Node) []ast.Expr {
	switch s := n.(type) {
	case *ast.AssignStmt:
		return s.Lhs
	case *ast.IncDecStmt:
		return []ast.Expr{s.X}
	case *ast.RangeStmt:
		if s.Value != nil {
			return []ast.Expr{s.Key, s.Value}
		}
		if s.Key != nil {
			return []ast.Expr{s.Key}
		}
	case *ast.ValueSpec:
		if len(s.Values) > 0 {
			targets := make([]ast.Expr, len(s.Names))
			for i, name := range s.Names {
				targets[i] = name
			}
			return targets
		}
	}
	return nil
}

// A Binding pairs a destination with the expression that supplies it.
// A bare declaration has no source. For x, y = f(), both bindings
// have the same source and Result selects the component, starting at 0.
// A one-to-one binding has Result -1.
type Binding struct {
	Dst, Src ast.Expr
	Result   int
}

// Bindings visits the destinations of an assignment or variable declaration in order.
func Bindings(n ast.Node) iter.Seq[Binding] {
	return func(yield func(Binding) bool) {
		switch x := n.(type) {
		case *ast.AssignStmt:
			for i, dst := range x.Lhs {
				if !yield(bindingAt(dst, x.Rhs, len(x.Lhs), i)) {
					return
				}
			}
		case *ast.ValueSpec:
			for i, name := range x.Names {
				if !yield(bindingAt(name, x.Values, len(x.Names), i)) {
					return
				}
			}
		}
	}
}

func bindingAt(dst ast.Expr, rhs []ast.Expr, count, i int) Binding {
	switch len(rhs) {
	case count:
		return Binding{dst, rhs[i], -1}
	case 1:
		return Binding{dst, rhs[0], i}
	default:
		return Binding{dst, nil, -1}
	}
}

// declaredWithLiteral reports a variable whose declaration gives it a
// function literal, in the function or at package level in the same file.
func declaredWithLiteral(obj *ast.Object) bool {
	spec, ok := obj.Decl.(*ast.ValueSpec)
	if !ok || len(spec.Names) != len(spec.Values) {
		return false
	}
	for i, name := range spec.Names {
		if name.Name == obj.Name {
			_, literal := ast.Unparen(spec.Values[i]).(*ast.FuncLit)
			return literal
		}
	}
	return false
}

// literalHolders lists what body gives a function literal as its value: a
// variable, by its declaration, when it is declared or assigned one, and
// anything else, such as the field h.run, as written. A go statement whose
// callee is that variable, or is spelled like that field, starts the literal.
func literalHolders(body *ast.BlockStmt) (variables map[*ast.Object]bool, written map[string]bool) {
	variables, written = map[*ast.Object]bool{}, map[string]bool{}
	// Match a local by declaration even when shadowed. A name declared
	// in another file has no object here, so match it by spelling like a field.
	ast.Inspect(body, func(n ast.Node) bool {
		switch n.(type) {
		case *ast.AssignStmt, *ast.ValueSpec:
			for b := range Bindings(n) {
				if _, literal := ast.Unparen(b.Src).(*ast.FuncLit); !literal || b.Result >= 0 {
					continue
				}
				name := ast.Unparen(b.Dst)
				if id, ok := name.(*ast.Ident); ok && id.Obj != nil {
					variables[id.Obj] = true
				} else {
					written[types.ExprString(name)] = true
				}
			}
		}
		return true
	})
	return variables, written
}

// Issue is one construct a bounded process cannot contain.
type Issue struct {
	Pos token.Pos
	// Kind is a short stable name, such as "range" or "select".
	Kind, Message string
}

// DirectCall returns the expression of n that has one place in the order of
// steps when it is a call: the whole of a statement, the single value assigned,
// declared or returned, a deferred call, or the whole of a condition.
func DirectCall(n ast.Node) ast.Expr {
	switch s := n.(type) {
	case *ast.AssignStmt:
		if len(s.Rhs) == 1 {
			return s.Rhs[0]
		}
	case *ast.ExprStmt:
		return s.X
	case *ast.ReturnStmt:
		if len(s.Results) == 1 {
			return s.Results[0]
		}
	case *ast.DeferStmt:
		return s.Call
	case *ast.SendStmt:
		return s.Value
	case *ast.ValueSpec:
		if len(s.Values) == 1 {
			return s.Values[0]
		}
	case *ast.IfStmt:
		return conditionOperand(s.Cond)
	case *ast.ForStmt:
		return conditionOperand(s.Cond)
	case *ast.RangeStmt:
		return conditionOperand(s.X)
	case *ast.SwitchStmt:
		return conditionOperand(s.Tag)
	case ast.Expr:
		return conditionOperand(s)
	}
	return nil
}

// A condition, switch value or range operand is evaluated on its own.
// A call under any number of negations still has one place in the graph.
func conditionOperand(e ast.Expr) ast.Expr {
	for {
		e = ast.Unparen(e)
		x, ok := e.(*ast.UnaryExpr)
		if !ok || x.Op != token.NOT {
			return e
		}
		e = x.X
	}
}

// Validate lists every construct in body that the generator cannot model, in
// source order. A function literal is entered only where it runs: where it is
// called in place, and where a go statement starts it, because an actor may
// run that body. Declaring any other one runs nothing.
func Validate(body *ast.BlockStmt) []Issue {
	if body == nil {
		return []Issue{{Kind: "no body", Message: "a modeled function needs a Go body"}}
	}
	var issues []Issue
	add := func(n ast.Node, kind, message string) {
		issues = append(issues, Issue{Pos: n.Pos(), Kind: kind, Message: message})
	}
	// Visit a literal's body only if the enclosing statement evaluates
	// its call directly or starts it in a goroutine.
	var direct map[*ast.CallExpr]bool
	evaluated := func(n ast.Node) {
		if call, ok := DirectCall(n).(*ast.CallExpr); ok {
			if _, literal := ast.Unparen(call.Fun).(*ast.FuncLit); literal {
				if direct == nil {
					direct = make(map[*ast.CallExpr]bool)
				}
				direct[call] = true
			}
		}
	}
	var held map[*ast.Object]bool
	var heldAs map[string]bool
	ast.Inspect(body, func(n ast.Node) bool {
		switch s := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.SwitchStmt:
			evaluated(s)
			for _, clause := range s.Body.List {
				for _, e := range clause.(*ast.CaseClause).List {
					evaluated(e)
				}
			}
		case *ast.GoStmt:
			callee := ast.Unparen(s.Call.Fun)
			if _, literal := callee.(*ast.FuncLit); literal {
				evaluated(s.Call)
				break
			}
			// g := func() {...}; go g() runs a body that no key can give
			// to an actor, and that would be left out without a word. So
			// does a g, or a field h.run, that gets its literal in a later
			// assignment.
			if held == nil {
				held, heldAs = literalHolders(body)
			}
			var holds bool
			if id, ok := callee.(*ast.Ident); !ok {
				holds = heldAs[types.ExprString(callee)]
			} else if id.Obj == nil {
				holds = heldAs[id.Name]
			} else {
				holds = held[id.Obj] || declaredWithLiteral(id.Obj)
			}
			if holds {
				add(n, "go", "go statement that starts the function literal held in "+types.ExprString(callee)+" is not supported: start the literal itself, as in go func() {...}(), so an actor can run its body")
			}
		case *ast.SelectStmt:
			if len(s.Body.List) == 0 {
				add(n, "select", "select with no cases is not supported: it never returns, so the caller would never finish")
			}
		case *ast.TypeSwitchStmt:
			add(n, "type switch", "type switch is not supported: a branch is modeled by its condition, and a type case has none")
		case *ast.BranchStmt:
			if s.Tok == token.GOTO {
				add(n, "goto", "goto is not supported")
			}
		case *ast.CallExpr:
			fun := ast.Unparen(s.Fun)
			if id, ok := fun.(*ast.Ident); ok && (id.Name == "panic" || id.Name == "recover") {
				add(n, id.Name, "call to "+id.Name+" is not supported")
			}
			if lit, ok := fun.(*ast.FuncLit); ok {
				if direct[s] {
					issues = append(issues, Validate(lit.Body)...)
				} else {
					add(n, "called function literal", "a function literal called inside a larger expression is not supported: call it in a statement of its own")
				}
			}
		case ast.Stmt, *ast.ValueSpec:
			evaluated(n)
		}
		return true
	})
	return issues
}
