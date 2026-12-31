package extract

import (
	"fmt"
	"go/ast"
	"go/types"
	"slices"
	"strconv"
	"strings"

	"go.kenn.io/go2tla/internal/tla"
)

// A go statement starts a goroutine, which is a caller of its own: its
// steps run from one synchronization point to the next, as a caller's do.
// Each go statement has a routine, the code its goroutines run, and a few
// goroutines that may run it. The go statement reads what the call is made
// on and its arguments, as Go does there, and starts the first of those
// goroutines that has not started, with them. A goroutine that has not
// started is at the program counter -1, and takes no step.

// goroutinesPerGo is how many goroutines one go statement may start.
const goroutinesPerGo = 4

// spawn is the routine a go statement starts goroutines on.
type spawn struct {
	// stmt is the go statement, or the call of WaitGroup.Go.
	stmt ast.Node
	// node is the function the goroutine runs: a declaration, or the
	// function literal of the go statement.
	node ast.Node
	// captured lists the variables whose objects the goroutine shares with
	// the function around the literal.
	captured []capture
	index    int
	name     string
	// goroutines names the goroutines that may run it.
	goroutines []string
	// errField is where the first error of the errgroup.Group that started
	// it is, after the group's object, or "".
	errField string
	// tentative is set where every go statement that starts it is in a
	// method of an interface read as an attempt. Where its code cannot be
	// read, those go statements end the check instead, as the method's
	// branch would. launches are those go statements' instructions.
	tentative bool
	launches  []*instr
	// inst is set for a goroutine that runs a generic function or a method
	// of a generic type: its body as the go statement's types read it, for
	// the type arguments key names.
	inst        *instance
	key         string
	replacement functionInstance
	// group is set for a goroutine WaitGroup.Go starts: the path, after
	// the object it is passed last, to the WaitGroup it calls Done on when
	// its function returns.
	group string
	// timer is set for a goroutine time.AfterFunc starts: it is passed the
	// timer last, and runs its function only where the timer is armed
	// when it starts (see timers.go).
	timer bool
}

// waitFor is the WaitGroup a goroutine WaitGroup.Go starts calls Done on:
// the object that holds it, read at the call, and the path to it there.
//
// For an errgroup.Group, field is its count and err its first error, which
// the goroutine sets from what its function returns where none is set.
type waitFor struct{ object, field, err string }

// launch starts a goroutine that runs call, at the go statement or the
// call of WaitGroup.Go at. For WaitGroup.Go, group is the WaitGroup.
func (l *lowerer) launch(s ast.Node, call *ast.CallExpr, group *waitFor) {
	l.launchWith(s, call, group, "")
}

// launchWith is launch for a goroutine time.AfterFunc starts as well, which
// is passed the timer, an expression of the state, last. It gives the
// routine and what the goroutine is passed before the timer, or nil where
// the check refused the go statement.
func (l *lowerer) launchWith(s ast.Node, call *ast.CallExpr, group *waitFor, timer string) (*spawn, []string) {
	if l.initializing {
		// The model starts Setup's goroutines once Setup ends, which would
		// leave out how one started while the package initializes runs
		// beside the rest of it.
		l.refuse(s.Pos(), "this go statement runs while the package initializes, before Setup, and a scenario check does not run a goroutine then: this is a limit of the tool, not something to change in the code")
		return nil, nil
	}
	if l.openOrder(call) {
		return nil, nil
	}
	var node ast.Node
	var fn *types.Func
	var on *ast.SelectorExpr
	switch fun := unindexed(call.Fun).(type) {
	case *ast.FuncLit:
		node = fun
	case *ast.Ident:
		fn, _ = l.info.use(fun).(*types.Func)
	case *ast.SelectorExpr:
		if sel := l.selection(fun); sel != nil && sel.Kind() == types.MethodVal {
			fn, on = sel.Obj().(*types.Func), fun
		} else if sel == nil {
			fn, _ = l.info.use(fun.Sel).(*types.Func)
		}
	}
	// want is what the goroutine's function takes, after what a method is
	// called on.
	var want *types.Signature
	var inst *instance
	var replacement functionInstance
	if fn != nil {
		decl := l.pkg.decls[fn.Origin()]
		want = fn.Signature()
		recv := fn.Signature().Recv()
		switch stub := l.callStub(call, fn); {
		case recv != nil && types.IsInterface(recv.Type()):
			l.refuse(s.Pos(), "%s starts a method of an interface, which a scenario check does not start as a goroutine yet: start a function of the package that calls it", types.ExprString(call.Fun))
			return nil, nil
		case stub != nil:
			// A stub stands in for the function, and the goroutine runs it.
			_, want = l.checkStub(call, fn, stub)
			if want == nil {
				return nil, nil
			}
			node, decl = stub, nil
			replacement = l.functionInstance(call.Fun, fn)
		case decl != nil && decl.Body != nil && generic(fn):
			made, why := l.instantiate(call, fn, decl)
			if why != "" {
				l.refuse(s.Pos(), "%s %s", l.called(call, fn), why)
				return nil, nil
			}
			inst, want = made, made.sig
		case decl == nil || decl.Body == nil:
			l.refuse(s.Pos(), "%s starts a function outside the package the check reads, so the check cannot know what the goroutine does: add a stub for it, %q, to the scenario's Stubs", l.called(call, fn), l.calleeName(fn))
			return nil, nil
		}
		if decl != nil {
			node = decl
		}
	}
	if node == nil {
		l.refuse(s.Pos(), "%s starts a goroutine through a value that holds a function, and the check cannot tell which function it runs", types.ExprString(call.Fun))
		return nil, nil
	}
	_, sig, _ := l.signature(node)
	if sig == nil {
		l.refuse(s.Pos(), "the type check did not resolve what this go statement starts")
		return nil, nil
	}
	if want != nil {
		sig = want
	}
	if sig.Variadic() || len(call.Args) != sig.Params().Len() {
		l.refuse(s.Pos(), "a scenario check does not read this go statement's arguments yet: it passes a variable number of them, or the results of another call")
		return nil, nil
	}
	var captured []capture
	if lit, ok := node.(*ast.FuncLit); ok {
		inst = l.literalInstance(lit)
		var ok bool
		if captured, ok = l.captures(lit); !ok {
			return nil, nil
		}
	}
	// Go reads what the call is made on and the arguments at the go
	// statement.
	exprs := call.Args
	if on != nil {
		// Go reads what the method is called on first.
		exprs = append([]ast.Expr{on.X}, exprs...)
	}
	if !l.ready(s.Pos(), exprs, nil) {
		return nil, nil
	}
	var receiver string
	if on != nil {
		before := l.refusals
		receiver, _, _ = l.receive(on)
		if l.refusals != before {
			return nil, nil
		}
	}
	passed := fixedArgs(call, sig).fixedValues(l, receiver, nil)
	passed, ok := l.appendCaptures(passed, captured)
	if !ok {
		return nil, nil
	}
	field := ""
	if group != nil {
		passed, field = append(passed, group.object), group.field
	}
	given := slices.Clone(passed)
	if timer != "" {
		passed = append(passed, timer)
	}
	sp := l.spawnOf(s, call, node, captured, field, inst, replacement)
	sp.timer = timer != ""
	if group != nil {
		sp.errField = group.err
	}
	instances := make([]string, len(sp.goroutines))
	for i, g := range sp.goroutines {
		instances[i] = quote(g)
	}
	free := "{" + strings.Join(instances, ", ") + "} \\ (s.y \\cup DOMAIN s.n)"
	start := fmt.Sprintf("GoStart%d(%s)", sp.index, strings.Join(passed, ", "))
	if len(passed) == 0 {
		start = fmt.Sprintf("GoStart%d", sp.index)
	}
	halt := "GoHalt(s, " + quote(fmt.Sprintf("this go statement started %d goroutines, the most one go statement may start in a check, at %s", goroutinesPerGo, l.position(s.Pos()))) + ")"
	in := l.emit(s.Pos(), "LET free == "+free+" IN IF free = {} THEN "+halt+
		" ELSE LET id == CHOOSE g \\in free : TRUE IN "+tla.Transition(l.next(), append(l.settled(), clockFork, "!.n = (id :> "+start+") @@ @")...))
	sp.launches = append(sp.launches, in)
	l.p.clock.launches = append(l.p.clock.launches, clockLaunch{from: l.r.index, to: sp.index})
	return sp, given
}

// spawnOf returns the routine of a go statement, and makes it the first
// time.
func (l *lowerer) spawnOf(s ast.Node, call *ast.CallExpr, node ast.Node, captured []capture, group string, inst *instance, replacement functionInstance) *spawn {
	// A go statement in generic code starts one routine for each instance
	// it is read with.
	key := ""
	if inst != nil {
		key = inst.key
	} else if len(replacement.args) > 0 {
		key = "stub " + strconv.Itoa(len(l.spawns)+1)
	}
	for _, sp := range l.spawns {
		if sp.stmt == s && sp.node == node && sp.replacement.same(replacement) && (replacement.origin != nil || sp.key == key) {
			sp.tentative = sp.tentative && l.trying > 0
			return sp
		}
	}
	name := "go " + types.ExprString(call.Fun)
	if _, ok := node.(*ast.FuncLit); ok {
		name = "go func"
	}
	if key != "" {
		name += "[" + key + "]"
	}
	p := l.position(s.Pos())
	name += fmt.Sprintf(" at %s:%d", baseName(p.Filename), p.Line)
	// Goroutines are told apart by name, and one line may hold two go
	// statements.
	taken := func(sp *spawn) bool { return sp.name == name }
	for n, first := 2, name; slices.ContainsFunc(l.spawns, taken); n++ {
		name = fmt.Sprintf("%s (%d)", first, n)
	}
	sp := &spawn{stmt: s, node: node, captured: captured, index: l.callers + 1 + len(l.spawns), name: name, tentative: l.trying > 0, group: group, inst: inst, key: key, replacement: replacement}
	for n := 1; n <= goroutinesPerGo; n++ {
		sp.goroutines = append(sp.goroutines, name+" #"+strconv.Itoa(n))
	}
	l.spawns = append(l.spawns, sp)
	return sp
}

func baseName(file string) string {
	if i := strings.LastIndexAny(file, `/\`); i >= 0 {
		return file[i+1:]
	}
	return file
}

// goroutine builds the routine of a go statement. A goroutine starts with
// its receiver, its parameters and the variables it captured given, and
// ends when its function returns.
func (l *lowerer) goroutine(sp *spawn) {
	refused, refusals, whole := len(l.refused), l.refusals, len(l.whole)
	defer func() {
		if l.fatalAdmission || !sp.tentative || l.refusals == refusals {
			return
		}
		// Code an interface's method starts a goroutine on, which the
		// check cannot read, ends the check where the method starts it,
		// so a fake beside that type still runs.
		why := "code it cannot read"
		if len(l.refused) > refused {
			why = l.refused[refused].Pos.String() + ": " + l.refused[refused].Message
		}
		l.refused, l.refusals, l.whole = l.refused[:refused], refusals, l.whole[:whole]
		for _, in := range sp.launches {
			in.body = "GoHalt(s, " + quote("the goroutine started here runs code the check cannot read ("+why+"), at "+in.pos.String()) + ")"
		}
	}()
	// What a tentative goroutine's code starts is part of the same attempt.
	if sp.tentative {
		l.trying++
		defer func() { l.trying-- }()
	}
	l.routine(sp.index, sp.name)
	l.r.instances = sp.goroutines
	defer l.finish()
	name, sig, body := l.signature(sp.node)
	if sp.inst != nil {
		// A generic body is read with the go statement's types.
		sig = sp.inst.sig
		defer l.useTypes(sp.inst.info)()
	}
	defer l.lowering(name)()
	if sig == nil || body == nil {
		l.refuse(sp.stmt.Pos(), "the type check did not resolve what this go statement starts")
		return
	}
	f := l.enter(name, sp.node)
	if stmt, ok := sp.stmt.(*ast.GoStmt); ok {
		f.call = stmt.Call
		l.runsBody(stmt.Call, sp.node)
	}
	params, captured, ok := l.parameters(sp.stmt.Pos(), sig)
	if !ok {
		return
	}
	for _, c := range sp.captured {
		params = append(params, l.bindCapture(c))
	}
	// A goroutine WaitGroup.Go starts is given the object that holds the
	// WaitGroup.
	group := ""
	if sp.group != "" {
		group = l.localWith("group", `""`)
		params = append(params, group)
	}
	// A goroutine time.AfterFunc starts is given the timer.
	timer := ""
	if sp.timer {
		timer = l.localWith("timer", `""`)
		params = append(params, timer)
	}
	l.r.starts = params
	start := l.syncStep(sp.stmt.Pos(), l.stopAt(sp.stmt, "start", "starts"), "", tla.Transition("2"))
	if timer != "" {
		// The timer expires in the start step, and the function runs from
		// a step of its own after it, as Go's runtime starts it on a
		// goroutine once the timer fired: between the two, Stop already
		// reports false while the function has changed nothing.
		l.syncStep(sp.stmt.Pos(), l.stopAt(sp.stmt, "AfterFunc.run", "runs"), "", tla.Transition("3"))
	}

	l.routineBody(sp.stmt.Pos(), captured, body)
	// One WaitGroup.Go started calls Done when its function returns.
	if group != "" {
		path := ".h[" + read(group) + "]" + sp.group
		kept := ""
		if sp.errField != "" && len(f.results) == 1 {
			// The first error a function of the group returns is kept.
			errPath := ".h[" + read(group) + "]" + sp.errField
			kept = ", !" + errPath + " = IF GoTypeOf(@) = \"\" THEN " + read(f.results[0]) + " ELSE @"
		}
		updated := tla.Transition(l.next(), "!"+path+" = count"+kept)
		effect := "LET count == s" + path + " - 1 IN IF count < 0 THEN GoPanic(s, " + quote("sync: negative WaitGroup counter") + ") ELSE " + updated
		l.syncStep(body.Rbrace, l.stopAt(sp.stmt, "WaitGroup.Done", "Done"), "", effect)
	}
	// A goroutine that has returned keeps nothing.
	l.emit(body.Rbrace, tla.Transition("0", l.r.resetFrame(f, nil)))
	if timer != "" {
		// It runs the function only where the timer is still armed, and
		// disarms it; a timer Stop disarmed runs nothing. Written once the
		// body has laid out the frame it leaves.
		armed := ".h[" + read(timer) + "].armed"
		start.body = tla.If("s"+armed, tla.Transition("2", "!"+armed+" = FALSE"), tla.Transition("0", l.r.resetFrame(f, nil)))
	}
	f.endPC = len(l.r.instrs)
}

// captures checks the variables a literal captures where the value is
// made. Each variable lives in an object of its own, which the closure
// or goroutine gets.
func (l *lowerer) captures(lit *ast.FuncLit) ([]capture, bool) {
	vars := l.closureVars(lit)
	ok := true
	for _, c := range vars {
		v, id := c.v, c.use
		// A named result is given its value by a return, which writes its
		// slot.
		if l.result(v) {
			l.refuse(id.Pos(), "the goroutine uses %s, a named result of the function that starts it, which a scenario check does not share with a goroutine: use a variable of its own", id.Name)
			ok = false
		} else if why, unshared := l.unshared[v]; unshared {
			l.refuse(id.Pos(), "the goroutine uses %s, %s, which a scenario check does not share with a goroutine yet: copy it into a variable of its own, declared with := or var, and use that", id.Name, why)
			ok = false
		}
	}
	return vars, ok
}

// result reports a named result of the function being read.
func (l *lowerer) result(v *types.Var) bool {
	var results *ast.FieldList
	switch f := l.f.node.(type) {
	case *ast.FuncDecl:
		results = f.Type.Results
	case *ast.FuncLit:
		results = f.Type.Results
	}
	return results != nil && v.Pos() >= results.Pos() && v.Pos() < results.End()
}
