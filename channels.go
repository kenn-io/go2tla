package modelcheck

import (
	"errors"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"go.kenn.io/go2tla/internal/process"
	"go.kenn.io/go2tla/internal/tla"
	"golang.org/x/tools/go/cfg"
)

// unstarted is the invariant the generated module adds when a model starts
// goroutines. It fails when a go statement runs with none of its actors left
// to start: the code started more goroutines than Model.Go names, and going on
// would leave the extra ones out of the check.
const unstarted = "EveryGoStatementStartsANamedActor"

// receivedFrom returns the channel of a receive expression, allowing parentheses.
func receivedFrom(expr ast.Expr) ast.Expr {
	if u, ok := ast.Unparen(expr).(*ast.UnaryExpr); ok && u.Op == token.ARROW {
		return u.X
	}
	return nil
}

// indexCalls numbers goroutine literals in source order across the whole
// function, including the literals it runs. A literal in the inline map
// runs in this caller (true) or as a goroutine (false). For an outline,
// adopt the caller's names before reading keys inside an inline literal.
func indexCalls(body *ast.BlockStmt, named *naming) (map[*ast.GoStmt]string, map[*ast.FuncLit]bool) {
	keys := map[*ast.GoStmt]string{}
	inline := map[*ast.FuncLit]bool{}
	var deferred *ast.CallExpr
	literals := 0
	ast.Inspect(body, func(n ast.Node) bool {
		switch s := n.(type) {
		case *ast.FuncLit:
			_, runs := inline[s]
			return runs
		case *ast.DeferStmt:
			deferred = s.Call
		case *ast.CallExpr:
			if lit, ok := ast.Unparen(s.Fun).(*ast.FuncLit); ok {
				if _, started := inline[lit]; started {
					break // the enclosing go statement was visited first
				}
				inline[lit] = true
				if named != nil {
					*named = named.adopt(*named, callable{params: lit.Type.Params, body: lit.Body}, s, s == deferred)
				}
			}
		case *ast.GoStmt:
			lit, ok := ast.Unparen(s.Call.Fun).(*ast.FuncLit)
			if !ok {
				keys[s] = spelling(s.Call.Fun)
				break
			}
			inline[lit] = false
			literals++
			keys[s] = "func"
			if literals > 1 {
				keys[s] = "func#" + strconv.Itoa(literals)
			}
		}
		return true
	})
	return keys, inline
}

// literalKey reports a Model.Go key that names a function literal: "func",
// "func#2", or either after the name of its function, as in "manager.begin func".
func literalKey(key string) bool {
	key = key[strings.LastIndexByte(key, ' ')+1:]
	return key == "func" || strings.HasPrefix(key, "func#")
}

// qualified is the Model.Go key that names a function literal of one
// function, for a model whose selected functions each start one.
func qualified(function, key string) string { return function + " " + key }

// link reports a block that only links one case of a select to the next. The
// actor is never there: it leaves the select by one of the steps from its head.
// The block after the last case is the exception when the select has a
// default, because the graph puts the default's statements in it.
func (s *controlFlow) link(b *cfg.Block) bool {
	return b.Kind == cfg.KindSelectAfterCase && !s.defaultAfter[b.Stmt.(*ast.CommClause)]
}

// head returns the select a block ends in, or nil.
func (s *controlFlow) head(b *cfg.Block) *ast.SelectStmt {
	if len(b.Succs) != 2 || b.Succs[0].Kind != cfg.KindSelectCaseBody {
		return nil
	}
	return s.selectOf[b.Succs[0].Stmt.(*ast.CommClause).Comm]
}

// arm is one way out of a select: a case, or the default.
type arm struct {
	// guard holds the default back while a bound case can be taken.
	guard string
	// first is the action that takes the case, and decides when it can be
	// taken. rest follows as steps of their own.
	first string
	rest  []string
	label string
	pos   token.Position
	// body is where the case's statements start, and clause the case.
	body   int
	clause *ast.CommClause
}

// arms returns the ways out of a select. A case whose send or receive is
// bound can be taken only when its first action is enabled. An unbound case
// can always be taken. The default can be taken only when no bound case is
// enabled. Without a default the actor waits until some case can be taken.
func (m Model) arms(sel *ast.SelectStmt, head *cfg.Block, base int, fset *token.FileSet, seen usage) ([]arm, error) {
	all := make([]arm, 0, len(sel.Body.List))
	var busy []string
	var fallback *ast.CommClause
	link := head
	for _, stmt := range sel.Body.List {
		clause := stmt.(*ast.CommClause)
		if clause.Comm == nil {
			fallback = clause
			continue
		}
		a := arm{label: "case " + spelling(clause.Comm), pos: fset.Position(clause.Pos()), body: base + int(link.Succs[0].Index), clause: clause}
		link = link.Succs[1]
		ch, dir := receivedFrom(process.DirectCall(clause.Comm)), ast.RECV
		if send, ok := clause.Comm.(*ast.SendStmt); ok {
			ch, dir = send.Chan, ast.SEND
		}
		_, actions, err := m.channel(ch, dir, a.pos, seen, true)
		if err != nil {
			return nil, err
		}
		if len(actions) != 0 {
			a.first, a.rest = actions[0], actions[1:]
			busy = append(busy, "~ENABLED "+a.first+"(self)")
		}
		all = append(all, a)
	}
	if fallback != nil {
		all = append(all, arm{guard: strings.Join(busy, ` /\ `), label: "select default", pos: fset.Position(fallback.Pos()), body: base + int(link.Index), clause: fallback})
	}
	return all, nil
}

// channel resolves a send or receive to its actions. A select uses the
// first action as a guard, so it must be valid before we build the arm.
func (m Model) channel(ch ast.Expr, dir ast.ChanDir, pos token.Position, seen usage, selecting bool) (string, []string, error) {
	bindings, used, what := m.Receives, &seen.receives, "receive from"
	if dir == ast.SEND {
		bindings, used, what = m.Sends, &seen.sends, "send on"
	}
	if ch == nil || len(bindings) == 0 {
		return "", nil, nil
	}
	key := spelling(ch)
	actions, ok := bindings[key]
	if !ok {
		return "", nil, nil
	}
	if len(actions) == 0 {
		return "", nil, fmt.Errorf("%s: bound %s %s needs at least one action", pos, what, key)
	}
	if selecting && !tla.Name(actions[0]) {
		return "", nil, fmt.Errorf("%s: invalid TLA+ operator %q", pos, actions[0])
	}
	used.add(key)
	if err := seen.one("channel", key, ch, pos); err != nil {
		return "", nil, fmt.Errorf("%s: %w", pos, err)
	}
	return key, actions, nil
}

// In out <- <-in both bindings must be valid, and the receive runs first.
func (st *cursor) operations(n ast.Node, direct ast.Expr) error {
	m, seen := st.scoped, st.bindings
	recv := receivedFrom(direct)
	if err := m.misplaced(n, recv); err != nil {
		return fmt.Errorf("%s: %w", st.pos, err)
	}
	in, take, err := m.channel(recv, ast.RECV, st.pos, seen, false)
	if err != nil {
		return err
	}
	var out string
	var put []string
	if send, ok := n.(*ast.SendStmt); ok {
		out, put, err = m.channel(send.Chan, ast.SEND, st.pos, seen, false)
		if err != nil {
			return err
		}
	}
	if len(take) > 0 {
		if err := st.actions(take, "<-"+in); err != nil {
			return err
		}
	}
	if len(put) > 0 {
		return st.actions(put, out+" <- ...")
	}
	return nil
}

// one reports a bound channel or go key that names two variables, such as a
// done declared again in an inner block, in a goroutine's function literal,
// or in a function the caller follows. One binding would treat them as one
// channel, and a wait on one could be let through by the other. Sends,
// receives, closes and range loops on one spelling are one channel key. It
// keeps the same table as every other key, so one rule serves them all.
func (seen usage) one(kind, key string, e ast.Expr, pos token.Position) error {
	first, err := seen.own(kind, key, key, e, pos, "")
	if err != nil {
		return err
	}
	if first != nil {
		return fmt.Errorf("%s key %q names 2 variables in this function, used here and at %s; one binding would treat them as one", kind, key, first.pos)
	}
	return nil
}

// misplaced reports a bound receive in n other than the one from own. Such a
// receive has no single place in the order of steps.
func (m Model) misplaced(n ast.Node, own ast.Expr) error {
	if len(m.Receives) == 0 {
		return nil
	}
	var err error
	ast.Inspect(n, func(node ast.Node) bool {
		if _, ok := node.(*ast.FuncLit); ok {
			return false
		}
		if u, ok := node.(*ast.UnaryExpr); ok && u.Op == token.ARROW && u.X != own {
			if _, bound := m.Receives[spelling(u.X)]; bound {
				err = fmt.Errorf("bound receive from %s must be a whole statement, the single value assigned, sent or returned, a whole condition, or the receive of a select case", spelling(u.X))
				return false
			}
		}
		return true
	})
	return err
}

// closing returns the Model.Closes actions for a call of the built-in close.
func (m Model) closing(call *ast.CallExpr, src *checked) (key string, actions []string, ok bool) {
	// A close the package declares is that function, not the built-in.
	if id, isIdent := ast.Unparen(call.Fun).(*ast.Ident); len(m.Closes) == 0 || !isIdent || id.Name != "close" || !src.builtin(id) || len(call.Args) != 1 {
		return "", nil, false
	}
	key = spelling(call.Args[0])
	actions, ok = m.Closes[key]
	return key, actions, ok
}

// start returns the actors a go statement starts. A goroutine that is not
// bound is left out of the model, as a call that is not bound is. A function
// literal is refused there when a binding matches code inside it, because the
// binding would then be dropped without a word. outer is the body the go
// statement is in.
func (st *cursor) start(stmt *ast.GoStmt) ([]string, error) {
	seen, pos := st.bindings, st.pos
	outer := seen.at
	function, proc := outer.scope, outer.proc
	// Number literals across the whole declaration, including
	// when this body is itself a literal.
	if st.goroutines == nil {
		st.goroutines, _ = indexCalls(outer.decl.Body, nil)
	}
	// The model as the author wrote it: a key limited to this
	// function does not hold in what the literal runs.
	m := st.walk.m
	literal, _ := ast.Unparen(stmt.Call.Fun).(*ast.FuncLit)
	if literal != nil {
		proc.offset = int(literal.Pos() - outer.names.src.file.FileStart)
	}
	key := st.goroutines[stmt]
	// The key with the function's name comes first.
	named := false
	if _, ok := m.Go[qualified(function, key)]; ok {
		key, named = qualified(function, key), true
	}
	actors, ok := m.Go[key]
	// An empty list leaves the goroutine out, so nothing reads its body.
	if literal != nil && (!ok || len(actors) > 0) {
		if err := capturesPassed(literal, outer, key); err != nil {
			return nil, err
		}
	}
	if !ok {
		var refusal error
		if literal != nil {
			bound, err := m.boundWork(proc, seen)
			if err != nil {
				return nil, err
			}
			if bound != "" {
				refusal = fmt.Errorf("%w: this go statement starts a function literal that contains the %s; name the actor that runs it in Model.Go[%q], or write Model.Go[%q] = []string{} to say it starts nothing modeled", ErrUnboundGo, bound, key, key)
			}
		} else if outer.names.mayRun(stmt.Call.Fun) {
			// A callee that may run code of this package is not left out
			// without a word. Which function a name runs is not known
			// without types, so its body is not read: the author says
			// what it starts.
			refusal = fmt.Errorf("%w: it may start %s, which may run code of this package; name the actors it starts in Model.Go[%q], or write Model.Go[%q] = []string{} to say it starts nothing modeled", ErrUnboundGo, spelling(stmt.Call.Fun), key, key)
		}
		// Inspection lists missing bindings. A dry run needs only the
		// first refusal, after it has checked for bound operations.
		if refusal != nil && (seen.mode == forInspection || seen.probing != nil) {
			if seen.probing != nil && seen.unbound == nil {
				seen.unbound = fmt.Errorf("%s: %w", pos, refusal)
			}
			return nil, nil
		}
		return nil, refusal
	}
	seen.starts.add(key)
	// An empty list is the author saying the go statement starts nothing
	// the model needs.
	if len(actors) == 0 {
		return nil, nil
	}
	// One spelling can be two callees, such as the Run of a w declared
	// again in another block with another type.
	if literal == nil {
		if err := seen.one("go", key, stmt.Call.Fun, pos); err != nil {
			return nil, err
		}
	}
	// One key is one list of actors. Shared by the go statements of two
	// functions, it would hand an actor to whichever runs first, although
	// the two may start different code under one spelling.
	site := [2]string{function, filepath.Clean(proc.File)}
	if first, ok := seen.sites[key]; ok && first != site {
		// The function's name is all a key can add, so two functions of
		// one name in two files cannot be told apart.
		if named || first[0] == function {
			return nil, fmt.Errorf("Model.Go[%q] matches go statements in two functions named %s, in %s and %s; a key cannot tell them apart, so one model cannot start both", key, function, first[1], proc.File)
		}
		return nil, fmt.Errorf("Model.Go[%q] matches go statements in two selected functions, %s and %s, which would share its actors; name the function in the key, as in Model.Go[%q]", key, first[0], function, qualified(function, key))
	}
	seen.sites[key] = site
	if literal != nil {
		for _, a := range actors {
			seen.literals[a] = proc
		}
	}
	return actors, nil
}

// capturesPassed refuses a function literal a go statement starts when it
// reads a parameter that took the caller's spelling: a parameter of a
// followed function, or of a function literal called in place. The
// goroutine can run after the call returns, when the caller's variable may
// hold something else, and another call can pass something else again. A
// parameter that keeps its own name is read as written, which holds.
func capturesPassed(literal *ast.FuncLit, outer *frame, key string) error {
	if len(outer.names.alias) == 0 {
		return nil
	}
	other := nonVariables{}
	for node := range ast.Preorder(literal.Body) {
		id := other.variable(node, outer.names.src)
		obj := outer.names.src.object(id)
		param := outer.names.alias[obj]
		if param.body == nil {
			continue
		}
		way := "bind the call in Model.Calls instead of following it"
		if param.body != outer.decl.Body {
			way = "move the function literal called in place into a named function and bind its call in Model.Calls"
		}
		return fmt.Errorf("the function literal this go statement starts reads %s, which this call of %s spells %s, as its caller passed it; the goroutine can run after the call returns, when the caller's %s may hold something else, so this is not supported; %s, or write Model.Go[%q] = []string{} to leave the goroutine out", obj.Name(), outer.scope, id.Name, id.Name, way, key)
	}
	return nil
}

// ErrUnboundGo marks the error for a go statement that is not bound in
// Model.Go although its callee may run code of the package. modelcheck init
// writes a starter that stops on it, so the author decides what it starts.
var ErrUnboundGo = errors.New("go statement not bound")

// mayRun reports whether a go statement's callee may run a function or
// method of this package, from what the type check says the callee is. A
// function or method the package declares may; one of another package, a
// function value held in a variable, a parameter or a field, and a
// conversion may not. A method of an interface runs whatever the dynamic
// type has, so it may when the package declares a method of that name. A
// callee the check could not resolve, as a method on a type from an import
// it could not read, may when the package declares a function or method of
// its name.
func (n naming) mayRun(fun ast.Expr) bool {
	name, obj, selected := n.src.callee(fun)
	switch f := obj.(type) {
	case *types.Func:
		if selected && dispatched(f) {
			return n.src.declaresFunc(f.Name(), true)
		}
		_, mine := n.src.here(f)
		return mine
	case nil:
		switch x := name.(type) {
		case *ast.Ident:
			return n.src.declaresFunc(x.Name, false)
		case *ast.SelectorExpr:
			_, imported := n.src.object(baseIdent(x.X, false)).(*types.PkgName)
			return !imported && n.src.declaresFunc(x.Sel.Name, true)
		}
	}
	return false
}

// boundWork names the first binding that the actor of a go statement's
// function literal would run, or "" when it would run none. It reads the
// literal as that actor would, with the generator itself, so it cannot read
// the code another way. The reading keeps its own usage, so what the literal
// matches does not count as used by the caller.
func (m Model) boundWork(proc routine, seen usage) (string, error) {
	// A literal whose dry run is under way is read by that run already.
	at := filepath.Clean(proc.File) + "#" + strconv.Itoa(proc.offset)
	if seen.probing[at] {
		return "", nil
	}
	scratch := m.usage(forGeneration)
	scratch.actors, scratch.types, scratch.probing = seen.actors, seen.types, seen.probing
	if scratch.probing == nil {
		scratch.probing = map[string]bool{}
	}
	scratch.probing[at] = true
	defer delete(scratch.probing, at)
	// A call on a Sync value changes state other callers read, as a bound
	// call does.
	var err error
	if scratch.sync, err = newBuiltins(m, scratch); err != nil {
		return "", err
	}
	if _, err := m.projectFunction(proc, scratch); err != nil {
		return "", err
	}
	for _, kind := range []struct {
		what string
		used map[string]bool
	}{
		{"call", scratch.calls}, {"close of", scratch.closes}, {"send on", scratch.sends},
		{"receive from", scratch.receives}, {"assignment to", scratch.assigns}, {"go statement", scratch.starts},
	} {
		if key := firstKeyExcept(kind.used, nil); key != "" {
			what := kind.what
			switch {
			case what == "receive from" && strings.HasPrefix(key, "range "):
				what = "receive"
			case what == "assignment to" && strings.Contains(key, " "):
				what = "assignment"
			}
			return "bound " + what + " " + key, nil
		}
	}
	if scratch.sync != nil {
		for _, key := range slices.Sorted(maps.Keys(scratch.sync.entries)) {
			if scratch.sync.entries[key].used {
				return "call on the Sync entry " + strconv.Quote(key), nil
			}
		}
	}
	// A go statement the actor's code must bind is bound work too: left
	// out with the literal around it, it would go unnoticed.
	if scratch.unbound != nil {
		return "go statement that must be bound (" + scratch.unbound.Error() + ")", nil
	}
	return "", nil
}

// literalAt finds the body of the function literal at pos in fn.
func literalAt(fn *ast.FuncDecl, pos token.Pos) *ast.BlockStmt {
	for n := range ast.Preorder(fn.Body) {
		if lit, ok := n.(*ast.FuncLit); ok && lit.Pos() == pos {
			return lit.Body
		}
	}
	return nil
}

// turn returns the actions of a range loop bound in Model.Receives by its
// own key, "range ch". Each turn of the loop is then a receive: the loop takes
// another element only when the first action is enabled, and runs it. The key
// names the loop and not the channel, because the source does not say what a
// loop ranges over, and a slice elsewhere may be spelled like the channel.
func (m Model) turn(loop *ast.RangeStmt, key string, pos token.Position, seen usage) ([]string, error) {
	actions, ok := m.Receives[key]
	if !ok {
		return nil, nil
	}
	// A loop with two variables is not over a channel. The key is left for
	// a loop with one variable that is spelled the same.
	if loop.Value != nil {
		seen.pairs.add(key)
		return nil, nil
	}
	if len(actions) == 0 {
		return nil, fmt.Errorf("bound receive %s needs at least one action", key)
	}
	if !tla.Name(actions[0]) {
		return nil, fmt.Errorf("invalid TLA+ operator %q", actions[0])
	}
	seen.receives.add(key)
	if err := seen.one("channel", spelling(loop.X), loop.X, pos); err != nil {
		return nil, err
	}
	return actions, nil
}

// goroutines validates Model.Go and records which key starts each idle actor.
func (m Model) goroutines(actors map[string]*program, literals map[string]routine) error {
	for _, key := range slices.Sorted(maps.Keys(m.Go)) {
		for _, a := range m.Go[key] {
			slot, ok := actors[a]
			if !ok {
				return fmt.Errorf("Model.Go[%q] starts unknown actor %q; list it in Actors", key, a)
			}
			if other := slot.start; other != "" {
				return fmt.Errorf("actor %q is started twice, by Model.Go[%q] and Model.Go[%q]; a go statement that runs more than once needs one actor per goroutine", a, other, key)
			}
			slot.start = key
			_, named := m.Processes[a]
			if literalKey(key) {
				if named {
					return fmt.Errorf("actor %q runs the function literal of Model.Go[%q], so it cannot have a Processes entry", a, key)
				}
				literals[a] = routine{} // filled when the parent reaches the go statement
			} else if !named {
				return fmt.Errorf("actor %q is started by go %s; give it the function it runs in Processes", a, key)
			}
		}
	}
	return nil
}

// written reports whether a selected function has the operation a key of
// one kind names, anywhere in its body. A binding that matched nothing
// although the operation is written is in code that never runs, or, when
// left reports it, only in a function literal that a go statement starts and
// the model leaves out.
func (m Model) written(field, key string, seen usage, routines map[routine]*routineBody) (found, left bool) {
	for proc := range routines {
		if proc.offset != 0 {
			if _, listed := routines[routine{Process: proc.Process}]; listed {
				continue // the enclosing function already includes this literal
			}
		}
		src, fn, err := seen.lookup(proc.File, proc.Function)
		if err != nil {
			continue
		}
		keys, inline := indexCalls(fn.Body, nil)
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if found {
				return false
			}
			var match bool
			switch s := n.(type) {
			case *ast.FuncLit:
				here, called := inline[s]
				return called && !here
			case *ast.SendStmt:
				match = field == "Sends" && spelling(s.Chan) == key
			case *ast.UnaryExpr:
				match = field == "Receives" && s.Op == token.ARROW && spelling(s.X) == key
			case *ast.RangeStmt:
				match = field == "Receives" && s.Value == nil && rangeKey(s) == key
			case *ast.CallExpr:
				if field == "Closes" {
					channel, _, bound := m.closing(s, src)
					match = bound && channel == key
				}
			case *ast.GoStmt:
				match = field == "Go" && (keys[s] == key || qualified(Selector(fn), keys[s]) == key)
			}
			if match {
				left = seen.omitted(proc.File, inline, n)
				found = !left
			}
			return !found
		})
		if found {
			return true, false
		}
	}
	return false, left
}

// unmatched reports a channel or go binding that matched no code.
func (m Model) unmatched(seen usage, routines map[routine]*routineBody) error {
	for _, kind := range []struct {
		field, what string
		bindings    map[string][]string
		used        map[string]bool
	}{
		{"Sends", "send on", m.Sends, seen.sends},
		{"Receives", "receive from", m.Receives, seen.receives},
		{"Closes", "close of", m.Closes, seen.closes},
		{"Go", "go statement", m.Go, seen.starts},
	} {
		key := firstKeyExcept(kind.bindings, kind.used)
		if key == "" {
			continue
		}
		if kind.field == "Receives" && seen.pairs[key] {
			return fmt.Errorf("Model.Receives[%q] matches only a loop with two variables, which is not over a channel", key)
		}
		found, left := m.written(kind.field, key, seen, routines)
		if found {
			return fmt.Errorf("modeled %s %q (Model.%s) is only in code that never runs, such as a statement after a return", kind.what, key, kind.field)
		}
		if left {
			return fmt.Errorf("modeled %s %q (Model.%s) is only in a function literal that a go statement starts and Model.Go leaves out", kind.what, key, kind.field)
		}
		if kind.field == "Receives" {
			if ranged, _ := m.written("Receives", "range "+key, seen, routines); ranged {
				return fmt.Errorf("modeled receive from %q (Model.Receives) matches no receive; the function ranges over it, and a range loop is bound by its own key, %q", key, "range "+key)
			}
		}
		return fmt.Errorf("modeled %s %q (Model.%s) not found in any selected function; `modelcheck inspect` lists the channel operations and go statements of a function", kind.what, key, kind.field)
	}
	return nil
}

// unreached consumes the actor index. Only actors outside Model.Go
// can start others initially. Each reachable actor joins the queue once.
func (m Model) unreached(waiting map[string]*program) string {
	if len(m.Go) == 0 {
		return ""
	}
	queue := make([]*routineBody, 0, len(waiting))
	for name, p := range waiting {
		if !p.idle() {
			delete(waiting, name)
			queue = append(queue, p.routineBody)
		}
	}
	for head := 0; head < len(queue) && len(waiting) > 0; head++ {
		for _, e := range queue[head].edges {
			for _, child := range e.starts {
				if p := waiting[child]; p != nil {
					delete(waiting, child)
					queue = append(queue, p.routineBody)
				}
			}
		}
	}
	if len(waiting) != 0 {
		for _, a := range m.Actors {
			if waiting[a] != nil {
				return a
			}
		}
	}
	return ""
}
