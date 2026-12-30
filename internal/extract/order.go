package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
)

// The Go specification fixes the order in which the calls of a statement
// run, and leaves open when everything else the statement evaluates is
// evaluated. The model follows the order gc gives it: the calls run in the
// order they are written, and every other operand is read where it is used,
// after them. The length of a map is the exception: gc reads it where it
// is written among the calls, as if it were one, so in
// T{a: add(), b: len(m), c: add()} it sees the first add and not the
// second.

// openOrder refuses a call whose argument makes a call, unless what the call
// runs, or is made on, is of a form known to be read in one order. The
// specification leaves open whether Go reads it before the argument's call,
// which may change it, or after. The model reads it after. So does gc, or the
// difference cannot be seen, for the forms steady lists. It reads others
// before, such as b.hooks[1:][0], b.hooks[len(b.hooks)-1] and b.get().hook.
func (l *lowerer) openOrder(call *ast.CallExpr) bool {
	callee, concrete := call.Fun, false
	if fun, ok := ast.Unparen(callee).(*ast.SelectorExpr); ok {
		if sel := l.selection(fun); sel != nil && sel.Kind() == types.MethodVal {
			callee, concrete = fun.X, !types.IsInterface(l.info.TypeOf(fun.X))
		}
	}
	i := slices.IndexFunc(call.Args, l.makesCall)
	if i < 0 || l.calls(callee) || l.steady(callee, concrete) {
		return false
	}
	l.refuse(call.Pos(), "Go does not fix whether it reads %[1]s before the call in the argument %[2]s or after it: put %[1]s, or the argument, in a variable first", types.ExprString(callee), types.ExprString(call.Args[i]))
	return true
}

// steady reports a name, or a field, an element or a pointer's target reached
// from one by names and constants. So is a constant, or an empty literal, which
// holds nothing that a call can change. A concrete type's method may be called
// on one that calls help to reach.
func (l *lowerer) steady(e ast.Expr, concrete bool) bool {
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident, *ast.FuncLit, *ast.IndexListExpr:
		return true
	case *ast.SelectorExpr:
		return l.selection(x) == nil || l.steady(x.X, concrete)
	case *ast.StarExpr:
		return l.steady(x.X, concrete)
	case *ast.IndexExpr:
		_, name := ast.Unparen(x.Index).(*ast.Ident)
		at := l.info.value(x.Index)
		return (name || at.Value != nil || at.IsType() || concrete && l.calls(x.Index)) && l.steady(x.X, concrete)
	case *ast.CompositeLit:
		return len(x.Elts) == 0
	case *ast.UnaryExpr:
		lit, ok := ast.Unparen(x.X).(*ast.CompositeLit)
		return ok && len(lit.Elts) == 0
	}
	return l.info.value(e).Value != nil || concrete && l.calls(e)
}

// calls reports a call, which a conversion and a len are not.
func (l *lowerer) calls(e ast.Expr) bool {
	x, ok := ast.Unparen(e).(*ast.CallExpr)
	return ok && l.info.value(x).Value == nil && !l.info.value(x.Fun).IsType() && !inlineBuiltin(builtinName(l.info.base, x.Fun))
}

// makesCall reports an expression with a call in it.
func (l *lowerer) makesCall(e ast.Expr) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		x, ok := n.(ast.Expr)
		found = found || ok && l.calls(x)
		_, lit := n.(*ast.FuncLit)
		return !found && !lit
	})
	return found
}

// A short-circuit expression contributes two acts, one per operand.
// Any calls between them run only if the left side leaves the result open.
type evaluation int

const (
	invoke evaluation = iota
	mapLength
	leftSide
	rightSide
	askClock
)

type act struct {
	kind evaluation
	expr ast.Expr
	slot string
}

// The compiler evaluates calls in source order, inside out. When there
// are none, all operands can stay in the expression, including lengths
// and short-circuit decisions. Discover both in the same walk.
type plan struct {
	l    *lowerer
	acts []act

	calling bool
	unread  []*ast.CallExpr
}

func (p *plan) Visit(node ast.Node) ast.Visitor {
	e, ok := node.(ast.Expr)
	if !ok {
		return p
	}
	if p.l.info.value(e).Value != nil {
		return nil
	}
	switch x := e.(type) {
	case *ast.FuncLit:
		return nil
	case *ast.BinaryExpr:
		if x.Op != token.LAND && x.Op != token.LOR {
			if !p.l.asksGap(x) {
				return p
			}
			// Asking the clock has an answer for each outcome, so it is a
			// step of its own, after the operands.
			p.calling = true
			ast.Walk(p, x.X)
			ast.Walk(p, x.Y)
			p.acts = append(p.acts, act{kind: askClock, expr: x})
			return nil
		}
		ast.Walk(p, x.X)
		p.acts = append(p.acts, act{kind: leftSide, expr: x})
		ast.Walk(p, x.Y)
		p.acts = append(p.acts, act{kind: rightSide, expr: x})
		return nil
	case *ast.CallExpr:
		name := builtinName(p.l.info.base, x.Fun)
		inline := p.l.info.value(x.Fun).IsType() || inlineBuiltin(name)
		if !inline {
			p.calling = true
			switch name {
			case "", "delete", "clear", "append", "copy", "close", "recover", "panic":
			default:
				p.unread = append(p.unread, x)
				return nil
			}
			// Include the callee itself, as in s.lock()().
			ast.Walk(p, x.Fun)
		}
		for _, arg := range x.Args {
			ast.Walk(p, arg)
		}
		if !inline {
			p.acts = append(p.acts, act{kind: invoke, expr: x})
		} else if name == "len" && len(x.Args) == 1 && p.l.mapOf(x.Args[0]) != nil {
			p.acts = append(p.acts, act{kind: mapLength, expr: x})
		}
		return nil
	}
	return p
}

// The top of the stack holds the guard for the entire path to this
// operand. Pop it before joining the two sides of a short circuit.
func (l *lowerer) evaluateActs(pos token.Pos, acts []act) {
	type decision struct{ left, guard string }
	var stack []decision
	for _, a := range acts {
		var left string
		if a.kind == rightSide {
			last := len(stack) - 1
			left, stack = stack[last].left, stack[:last]
		}
		after := -1
		if len(stack) > 0 {
			after = l.when(pos, stack[len(stack)-1].guard)
		}
		switch a.kind {
		case invoke:
			l.call(a.expr.(*ast.CallExpr))
		case mapLength:
			l.update(pos, write(a.slot)+" = "+l.carry(a.expr))
			l.saveTemp(a.expr, a.slot)
		case askClock:
			l.compareGap(a.expr.(*ast.BinaryExpr), a.slot)
		case leftSide:
			x := a.expr.(*ast.BinaryExpr)
			l.update(pos, write(a.slot)+" = "+l.expr(x.X))
			left = read(a.slot)
			guard := rightGuard(x, left)
			if len(stack) > 0 {
				guard = stack[len(stack)-1].guard + " /\\ " + guard
			}
			stack = append(stack, decision{left, guard})
		case rightSide:
			x := a.expr.(*ast.BinaryExpr)
			l.update(pos, write(l.temps[x])+" = "+l.shortCircuit(x, left))
		}
		if after >= 0 {
			l.mark(after)
		}
	}
}

// ready lowers calls in evaluation order. Calls that locate assignment
// targets precede those that produce the assigned values.
func (l *lowerer) ready(pos token.Pos, exprs, targets []ast.Expr) bool {
	p := plan{l: l}
	for _, list := range [][]ast.Expr{targets, exprs} {
		for _, e := range list {
			if e != nil {
				ast.Walk(&p, e)
			}
		}
	}
	if !p.calling {
		l.wipe = nil
		return true
	}
	before := l.refusals
	outer := l.began
	l.began = before
	defer func() { l.began = outer }()
	// Allocate slots before lowering any call so nested frames do not
	// change the order of the caller's locals.
	var wipe []string
	for i := range p.acts {
		a := &p.acts[i]
		if a.kind == leftSide {
			left, value := l.temporary("left", "FALSE"), l.temporary("logic", "FALSE")
			a.slot = left
			l.saveTemp(a.expr, value)
			wipe = append(wipe, write(left)+" = FALSE", write(value)+" = FALSE")
		}
		if a.kind == askClock {
			a.slot = l.temporary("compared", "FALSE")
			wipe = append(wipe, write(a.slot)+" = FALSE")
		}
		if a.kind == mapLength {
			a.slot = l.temporary("length", "0")
			wipe = append(wipe, write(a.slot)+" = 0")
		}
	}
	if len(p.unread) > 0 {
		for _, call := range p.unread {
			l.call(call)
		}
		return false
	}
	l.evaluateActs(pos, p.acts)
	l.wipe = wipe
	return before == l.refusals
}

// statementValues holds the slots used while evaluating one statement.
// Calls may have zero or several results. Other saved operands have one.
// The last instruction clears temporary slots with the writes in wipe.
type statementValues struct {
	results map[*ast.CallExpr][]string
	temps   map[ast.Expr]string
	wipe    []string
}

// setResults records that the statement has evaluated call, even if the
// call returned no values. Statements without calls need no result table.
func (v *statementValues) setResults(call *ast.CallExpr, slots ...string) {
	if v.results == nil {
		v.results = make(map[*ast.CallExpr][]string)
	}
	v.results[call] = slots
}

// saveTemp binds an expression to its already evaluated value. Most
// statements have no such values and need no map.
func (v *statementValues) saveTemp(e ast.Expr, slot string) {
	if v.temps == nil {
		v.temps = map[ast.Expr]string{}
	}
	v.temps[e] = slot
}

// settled returns the clauses that put back the slots a statement used to
// evaluate its operands, for the instruction that ends the statement. Two
// states that differ only in what such a slot held are then one state.
func (v *statementValues) settled() []string {
	wipe := v.wipe
	v.wipe = nil
	return wipe
}
