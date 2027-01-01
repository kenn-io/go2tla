package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"maps"
	"slices"
)

// A defer statement arms its call, and the call runs when the function
// returns, the last one armed first. The model keeps, for each defer
// statement of a frame, whether it has run: a slot that is TRUE once it
// has. A function returns through its exit, where each armed call runs in
// the reverse of the order of the statements. That is the order Go runs
// them in because a defer statement in a loop is refused: without one,
// the statements that ran ran in the order they are written.
//
// Go evaluates the receiver and the arguments of a deferred call at the
// defer statement, and so does the model: it copies each into a slot of
// the frame, and the call reads the slots when it runs. A deferred
// function literal reads the variables around it when it runs, in Go as in
// the model, and its parameters are given the copies of its arguments.

// deferral is one defer statement of a frame.
type deferral struct {
	call *ast.CallExpr
	// armed is the slot that is TRUE once the statement has run.
	armed string
	// copies holds the slot of each part of the call that was evaluated at
	// the defer statement: the arguments, and the receiver or the pointer
	// it is reached through.
	copies map[ast.Expr]string
	// places marks a part that is another name for a place, as a receiver that
	// is the address of a field. Its slot holds nothing.
	places map[ast.Expr]bool
	// at holds the instructions that arm the call and that ask, where the
	// function returns, whether to run it.
	at *deferSteps
}

type deferSteps struct{ arms, asks *instr }

// deferred lowers a defer statement: it evaluates what the call is given
// and arms it.
func (l *lowerer) deferred(s *ast.DeferStmt) {
	if why := l.undeferrable(s); why != "" {
		l.refuse(s.Pos(), "%s", why)
		return
	}
	d := deferral{call: s.Call, copies: map[ast.Expr]string{}, places: map[ast.Expr]bool{}, at: &deferSteps{}}
	// Each argument is kept as its own type: the call puts it in the
	// parameter's type when it runs, as it would any argument.
	var parts []ast.Expr
	// A call through a value: Go finds the function at the defer, before
	// the arguments, so in defer b.pick()(b.arg()) pick runs before arg.
	if l.throughValue(s.Call) {
		parts = append(parts, ast.Unparen(s.Call.Fun))
	}
	args := s.Call.Args
	// An atomic function works on the place its first argument names, as
	// atomic.AddInt64(&c.n, -1): that place is found at the defer, through
	// the pointer it is reached through, as a lock's is.
	var address ast.Expr
	if l.atomicCall(s.Call) && len(args) > 0 {
		if u, ok := ast.Unparen(args[0]).(*ast.UnaryExpr); ok && u.Op == token.AND {
			address, args = l.reachedThrough(u.X), args[1:]
		}
	}
	for _, arg := range args {
		if tv := l.info.value(arg); tv.Value == nil && !tv.IsNil() {
			parts = append(parts, arg)
		}
	}
	// What the call is made on: the receiver itself, which a value
	// receiver copies and a pointer receiver names, or, for a mutex held
	// in a struct, the pointer the struct is reached through. Go evaluates
	// first, the expression that gives it, before the arguments.
	receiver, first := address, address
	var method *ast.SelectorExpr
	if fun, ok := ast.Unparen(s.Call.Fun).(*ast.SelectorExpr); ok {
		if sel := l.selection(fun); sel != nil && sel.Kind() == types.MethodVal {
			if of, _ := receiverOf(sel.Obj().Type().(*types.Signature).Recv()); l.isMutex(of) || l.atomicValue(of) != nil || isNamed(of, "sync", "Cond") || l.isWaitGroupType(of) {
				receiver = l.reachedThrough(fun.X)
				first = receiver
			} else {
				method, first = fun, fun.X
			}
		}
	}
	if !l.ready(s.Pos(), append([]ast.Expr{first}, parts...), nil) {
		return
	}
	var clauses []string
	keep := func(e ast.Expr, value string, t types.Type) {
		key := l.local("deferred", t)
		d.copies[e] = key
		_, d.places[e] = l.aliasOf(e)
		clauses = append(clauses, write(key)+" = "+value)
	}
	held := ""
	if method != nil {
		value, of, ok := l.receive(method)
		if !ok {
			return
		}
		keep(method, value, of)
		if fn, _ := l.selection(method).Obj().(*types.Func); types.IsInterface(of) && l.callStub(s.Call, fn) == nil {
			held = value
		}
	} else if receiver != nil {
		keep(receiver, l.numeric(receiver), l.info.TypeOf(receiver))
	}
	for _, part := range parts {
		keep(part, l.carry(part), l.info.TypeOf(part))
	}
	if held != "" {
		// Go looks the method up in the interface at the defer statement,
		// after the arguments, so a nil one stops the program there. A nil
		// function stops it where the call runs.
		l.checkNil(s.Pos(), boxedType(held))
	}
	d.armed = l.local("deferred", types.Typ[types.Bool])
	l.f.deferrals = append(l.f.deferrals, d)
	l.update(s.Pos(), append(clauses, write(d.armed)+" = TRUE")...)
	d.at.arms = l.r.instrs[len(l.r.instrs)-1]
}

// isMutex reports a sync.Mutex.
func (l *lowerer) isMutex(t types.Type) bool {
	k, _ := l.kindOf(t)
	return k == mutex
}

// reachedThrough gives the pointer a mutex is reached through, as p in
// p.in.mu, or nil where it is in a variable of the function, whose place
// does not change.
func (l *lowerer) reachedThrough(e ast.Expr) ast.Expr {
	for {
		t := l.info.TypeOf(e)
		if t == nil {
			// A package's name: the call is refused where it runs.
			return nil
		}
		if _, pointer := t.Underlying().(*types.Pointer); pointer {
			return e
		}
		x, ok := ast.Unparen(e).(*ast.SelectorExpr)
		if !ok {
			return nil
		}
		e = x.X
	}
}

// undeferrable says why a defer statement is not read, or "".
func (l *lowerer) undeferrable(s *ast.DeferStmt) string {
	body := frameBody(l.f.node)
	if body == nil {
		return "a scenario check does not read defer here"
	}
	if loops(body, s) {
		return "a scenario check does not read defer inside a loop, whose calls all wait for the function to return: where each belongs to one turn, move the loop's body into a function of its own and defer there"
	}
	if lit, ok := ast.Unparen(s.Call.Fun).(*ast.FuncLit); ok {
		sig, _ := l.info.TypeOf(lit).(*types.Signature)
		switch {
		case sig == nil || sig.Results().Len() > 0:
			return "a scenario check does not read a deferred function literal that returns values: Go drops them, so return nothing"
		case sig.Variadic():
			return "a scenario check does not read a deferred function literal with a variable number of parameters: give it fixed parameters"
		case sig.Params().Len() != len(s.Call.Args):
			return "a scenario check reads a deferred function literal only when each parameter is given one argument: list the values one by one"
		}
		nested := false
		ast.Inspect(lit.Body, func(n ast.Node) bool {
			_, isDefer := n.(*ast.DeferStmt)
			nested = nested || isDefer
			_, inner := n.(*ast.FuncLit)
			return !nested && !inner
		})
		if nested {
			return "a scenario check does not read a defer inside a deferred function literal: move it into a function of its own"
		}
	}
	// Go runs the call that gives the results at the defer statement, and
	// the deferred call reads only what was copied there, one argument each.
	if inner, _ := l.info.spread(s.Call.Args); inner != nil {
		return "a scenario check does not read a deferred call given the results of another call yet: give the results names before the defer statement, and pass those"
	}
	return ""
}

// loops reports a statement inside a loop of body.
func loops(body *ast.BlockStmt, target ast.Node) bool {
	inside := false
	var walk func(n ast.Node, loop bool)
	walk = func(n ast.Node, loop bool) {
		ast.Inspect(n, func(m ast.Node) bool {
			switch x := m.(type) {
			case nil:
				return false
			case *ast.FuncLit:
				return false
			case *ast.ForStmt:
				if m != n {
					walk(x.Body, true)
					return false
				}
			case *ast.RangeStmt:
				if m != n {
					walk(x.Body, true)
					return false
				}
			}
			if m == target {
				inside = inside || loop
			}
			return true
		})
	}
	walk(body, false)
	return inside
}

// unwind runs the calls the frame's defer statements armed, the last armed
// first. It is lowered at the frame's exit. Each call reads what was copied
// at its defer statement.
func (l *lowerer) unwind() {
	// The statements are read block by block, which is not always the
	// order they are written: an else branch can come after the statement
	// that follows the if. Without loops, the order written is the order
	// they run.
	deferrals := slices.Clone(l.f.deferrals)
	slices.SortFunc(deferrals, func(a, b deferral) int { return int(a.call.Pos() - b.call.Pos()) })
	body, outer := len(l.r.instrs), l.deferring
	defer func() { l.deferring = outer }()
	var recovers []deferral
	for _, d := range slices.Backward(deferrals) {
		l.deferring = &deferring{frame: l.f, call: d.call}
		after := l.when(d.call.Pos(), read(d.armed))
		d.at.asks = l.r.instrs[len(l.r.instrs)-1]
		l.statementValues = statementValues{temps: maps.Clone(d.copies)}
		if lit, ok := ast.Unparen(d.call.Fun).(*ast.FuncLit); ok {
			// The literal's body runs in the frame it closes over, with
			// its parameters given the copies. A return in it ends the
			// literal, not the function.
			f := l.f
			l.deferring.direct = f
			var given []string
			params := l.info.TypeOf(lit).(*types.Signature).Params()
			for i := range params.Len() {
				v := params.At(i)
				key := f.bind(v, l.local(slotName(v.Name(), "parameter"), v.Type()))
				value := l.carried(d.call.Args[i], v.Type())
				given = append(given, write(key)+" = "+value)
			}
			if len(given) > 0 {
				l.update(d.call.Pos(), given...)
			}
			exit, results, returns := f.exit, f.results, f.returns
			f.exit, f.results, f.returns = l.label(), nil, nil
			l.body(lit.Body)
			l.mark(f.exit)
			f.exit, f.results, f.returns = exit, results, returns
		} else if !l.call(d.call) {
			l.refuse(d.call.Pos(), "a scenario check does not read a deferred conversion")
		}
		if l.deferring.recovers {
			recovers = append(recovers, d)
		}
		l.update(d.call.Pos(), write(d.armed)+" = FALSE")
		l.mark(after)
	}
	by := l.f
	if outer := recoveringCaller(l.f); outer != nil {
		// The panic may go on to a caller's recover, so every armed call has
		// to run first, also one that does not recover.
		recovers = deferrals
		if !l.f.recovers {
			by = outer
		}
	}
	l.recovering(l.f, by, recovers, body)
	// A named result that lives in an object of its own goes to the slot
	// the caller reads once the deferred calls, which may set it, have run.
	var carried []string
	for i, key := range l.f.results {
		if v, own := l.f.owned[i]; own {
			carried = append(carried, write(key)+" = "+l.escaped(l.f.vars[v], v.Type()).read())
		}
	}
	if len(carried) > 0 {
		l.update(frameBody(l.f.node).Rbrace, carried...)
	}
}
