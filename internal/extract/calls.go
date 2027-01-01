package extract

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"slices"
	"strconv"
	"strings"

	"go.kenn.io/go2tla/internal/tla"
)

// signature returns the signature of a scenario function, a declaration or
// a function literal.
func (l *lowerer) signature(node ast.Node) (name string, sig *types.Signature, body *ast.BlockStmt) {
	switch fn := node.(type) {
	case *ast.FuncDecl:
		if obj, ok := l.info.def(fn.Name).(*types.Func); ok {
			return l.calleeName(obj), obj.Signature(), fn.Body
		}
	case *ast.FuncLit:
		if sig, ok := l.info.TypeOf(fn).(*types.Signature); ok {
			return "function literal", sig, fn.Body
		}
	}
	return "", nil, nil
}

// frameBody is the body of the function a frame runs.
func frameBody(node ast.Node) *ast.BlockStmt {
	switch f := node.(type) {
	case *ast.FuncDecl:
		return f.Body
	case *ast.FuncLit:
		return f.Body
	}
	return nil
}

// receiverOf gives the type a method is declared on, and whether its
// receiver is a pointer to it. A declaration may spell its receiver through
// an alias: with type P = *T, func (p P) m() has a pointer receiver.
func receiverOf(recv *types.Var) (of types.Type, pointer bool) {
	of = types.Unalias(recv.Type())
	if at, ok := of.(*types.Pointer); ok {
		return at.Elem(), true
	}
	return of, false
}

// taken lists what a function takes when it is called: its receiver, if it
// has one, and then its parameters.
func taken(sig *types.Signature) *types.Tuple {
	if recv := sig.Recv(); recv != nil {
		params := make([]*types.Var, 1, sig.Params().Len()+1)
		params[0] = recv
		return types.NewTuple(slices.AppendSeq(params, sig.Params().Variables())...)
	}
	return sig.Params()
}

// parameters lays out the frame. The caller fills the input slots before
// moving captured variables into objects of their own.
func (l *lowerer) parameters(pos token.Pos, sig *types.Signature) (params []string, captured []*types.Var, ok bool) {
	ok = true
	bind := func(v *types.Var, what string) string {
		desc := what + " " + v.Name()
		if !l.held(pos, v.Type(), desc) || l.copies(pos, v.Type(), desc) {
			ok = false
			return ""
		}
		key := l.f.bind(v, l.local(slotName(v.Name(), what), v.Type()))
		if l.escapes(v) {
			captured = append(captured, v)
		}
		return key
	}
	// A variable number of parameters is a slice, which the caller makes.
	if recv := sig.Recv(); recv != nil {
		params = append(params, bind(recv, "parameter"))
	}
	for v := range sig.Params().Variables() {
		params = append(params, bind(v, "parameter"))
	}
	for v := range sig.Results().Variables() {
		key := bind(v, "result")
		// A named result that lives in an object of its own keeps the
		// object in its slot, and the caller reads another (see escapes.go).
		if key != "" && l.escapes(v) {
			if l.f.owned == nil {
				l.f.owned = map[int]*types.Var{}
			}
			l.f.owned[len(l.f.results)] = v
			key = l.local("result", v.Type())
		}
		l.f.results = append(l.f.results, key)
		l.f.returns = append(l.f.returns, v.Type())
	}
	if ok {
		l.f.exit = l.label()
	}
	return params, captured, ok
}

func slotName(name, fallback string) string {
	if name == "" || name == "_" {
		return fallback
	}
	return name
}

// setup builds routine 0 from the function that makes what the callers
// share, and returns the type of what it returns.
func (l *lowerer) setup(node ast.Node) types.Type {
	l.routine(0, "")
	defer l.finish()
	name, sig, body := l.signature(node)
	defer l.lowering(name)()
	if sig == nil || body == nil {
		l.refuse(node.Pos(), "the type check did not resolve Setup")
		return nil
	}
	if sig.Recv() != nil || sig.Params().Len() != 0 || sig.Results().Len() != 1 {
		l.refuse(node.Pos(), "Setup takes nothing and returns one value, what the callers share")
		return nil
	}
	f := l.enter(name, node)
	_, captured, ok := l.parameters(node.Pos(), sig)
	if !ok {
		return nil
	}
	l.r.result = f.results[0]
	// Go initializes the package before any of its code runs, Setup
	// included, so Setup is not yet running.
	l.initialize()
	l.routineBody(node.Pos(), captured, body)
	l.emit(body.Rbrace, tla.Transition("0"))
	f.endPC = len(l.r.instrs)
	return f.returns[0]
}

// caller builds the routine of one actor. It starts by taking what Setup
// returned as its parameter, and ends when its function returns.
func (l *lowerer) caller(index int, a Actor, shared types.Type) {
	l.routine(index, a.Name)
	defer l.finish()
	name, sig, body := l.signature(a.Func)
	defer l.lowering(name)()
	if sig == nil || body == nil {
		l.refuse(a.Func.Pos(), "the type check did not resolve the function of actor %q", a.Name)
		return
	}
	if shared == nil {
		return
	}
	// A method with no parameters takes its receiver, as (*T).method does.
	if in := taken(sig); in.Len() != 1 || !types.Identical(in.At(0).Type(), shared) {
		l.refuse(a.Func.Pos(), "the function of actor %q takes one value, what Setup returns, a %s", a.Name, types.TypeString(shared, l.qualify))
		return
	}
	f := l.enter(name, a.Func)
	params, captured, ok := l.parameters(a.Func.Pos(), sig)
	if !ok {
		return
	}
	start := l.stopAt(a.Func, "start", "starts")
	l.syncStep(a.Func.Pos(), start, "", tla.Transition("2", write(params[0])+" = goRoot"))
	l.routineBody(a.Func.Pos(), captured, body)
	// A caller that has returned keeps nothing: its locals are dead.
	l.emit(body.Rbrace, tla.Transition("0", l.r.resetFrame(f, nil)))
	f.endPC = len(l.r.instrs)
}

// routineBody runs a routine's entry function through its deferred calls.
// A call back into the entry function is recursive.
func (l *lowerer) routineBody(pos token.Pos, captured []*types.Var, body *ast.BlockStmt) {
	var origin *types.Func
	if decl, ok := l.f.node.(*ast.FuncDecl); ok {
		origin, _ = l.info.def(decl.Name).(*types.Func)
	}
	l.runFrame(pos, captured, body, origin)
}

// A frame stays active through its deferred calls. Both the body and the
// defers evaluate their own operands, leaving the caller's statement intact.
func (l *lowerer) runFrame(pos token.Pos, captured []*types.Var, body *ast.BlockStmt, origin *types.Func) {
	l.boxed(pos, captured)
	caller := l.statementValues
	l.statementValues = statementValues{}
	depth := len(l.active)
	if origin != nil {
		l.active = append(l.active, origin)
	}
	if l.treeDepth > 0 && l.treeDepth > l.plan.depth {
		l.fatalAdmission = true
		l.refuse(pos, "%s: expansion exceeds call depth %d", l.callPath(nil), l.plan.depth)
	} else if l.treeDepth == 0 || l.expanded <= l.plan.instructions {
		l.f.recovers = l.defersRecover(body)
		l.body(body)
	}
	l.mark(l.f.exit)
	l.unwind()
	l.active = l.active[:depth]
	l.statementValues = caller
}

// call selects how to run a call and leaves its result slots in l.results.
// It reports false for a conversion, which the caller reads as an expression.
func (l *lowerer) call(call *ast.CallExpr) bool {
	if _, made := l.results[call]; made {
		return true
	}
	if l.info.value(call.Fun).IsType() {
		return false
	}
	l.setResults(call)
	if l.openOrder(call) {
		return true
	}
	// Check the tree before any intercept can give the call a meaning.
	if l.treeDepth > 0 {
		l.treeCall(call)
		return true
	}
	if l.convertedSeconds(call) {
		l.refuseUnrun(call, l.functionOf(call.Fun))
		l.keepSeconds(call)
		return true
	}
	var fn *types.Func
	var receiver ast.Expr
	// embedded is the path of embedded fields from what a method is called
	// on to the field whose method it is.
	var embedded []int
	switch fun := ast.Unparen(call.Fun).(type) {
	case *ast.Ident:
		switch obj := l.info.use(fun).(type) {
		case *types.Func:
			fn = obj
		case *types.Builtin:
			switch obj.Name() {
			case "recover":
				l.recovered(call)
				return true
			case "panic":
				if l.inOnce {
					l.oncePanic = call.Pos()
				}
				l.raised(call)
				return true
			}
			if !l.changes(call, obj) {
				l.refuse(call.Pos(), "a scenario check does not read the built-in %s yet", obj.Name())
			}
			return true
		}
	case *ast.SelectorExpr:
		if sel := l.selection(fun); sel != nil {
			switch {
			case sel.Kind() == types.FieldVal:
				l.callValue(call)
				return true
			case sel.Kind() == types.MethodExpr:
				// In generic code both are those of the instance the body is
				// read with, which sel does not have.
				method, _ := l.info.use(fun.Sel).(*types.Func)
				l.callOnFirst(call, method, l.info.TypeOf(fun.X))
				return true
			}
			fn, receiver, embedded = sel.Obj().(*types.Func), fun.X, sel.Index()[:len(sel.Index())-1]
		} else if obj, ok := l.info.use(fun.Sel).(*types.Func); ok {
			fn = obj
		}
	case *ast.IndexExpr, *ast.IndexListExpr:
		// An explicit instantiation, as cmp.Compare[int](1, 2).
		fn = l.functionOf(unindexed(fun))
	case *ast.FuncLit:
		l.refuse(call.Pos(), "a scenario check does not read a function literal called in place yet")
		return true
	}
	if fn == nil {
		// A variable of another package that holds a function, a seam its
		// tests replace, runs the stub that stands in for it.
		if seam := l.seam(call); seam != nil {
			l.stubbed(call, seam, l.stubFor(seam), "")
			return true
		}
		l.callValue(call)
		return true
	}
	if recv := fn.Signature().Recv(); recv != nil && types.IsInterface(recv.Type()) {
		l.dispatch(call, fn, receiver, embedded)
		return true
	}
	if l.intrinsic(call, fn, receiver, embedded) {
		l.refuseUnrun(call, fn)
		if !exactSync(fn) {
			l.approximate(call)
		}
		return true
	}
	decl := l.pkg.decls[fn.Origin()]
	if l.plan != nil {
		fn = l.libraryMethodAt(call, fn)
		if args := l.calledArgs(call, fn); l.selectBody(call, fn, args, decl) {
			l.followBody(call, fn, args)
			return true
		}
	}
	if decl == nil || decl.Body == nil {
		l.outside(call, fn, receiver, embedded)
		return true
	}
	if stub := l.callStub(call, fn); stub != nil {
		l.stubbed(call, fn, stub, "")
		return true
	}
	inst, why := l.instantiate(call, fn, decl)
	if why != "" {
		l.refuse(call.Pos(), "%s %s", l.called(call, fn), why)
		return true
	}
	if slices.Contains(l.active, fn.Origin()) {
		l.refuse(call.Pos(), "%s is already running, and a scenario check does not read a function that reaches itself", l.called(call, fn))
		return true
	}
	l.walk(call, fn, decl, inst, nil)
	return true
}

// called names a call by what it runs, with how the code spells it when
// that differs: "time.Now", or "t.clock.Now (clock.Now)".
func (l *lowerer) called(call *ast.CallExpr, fn *types.Func) string {
	written, name := types.ExprString(call.Fun), l.calleeName(fn)
	if written == name {
		return name
	}
	return written + " (" + name + ")"
}

// calleeName names a function as Go does: time.Now, counter.add.
func (l *lowerer) calleeName(fn *types.Func) string {
	name := l.shortName(fn)
	p := fn.Pkg()
	full := func(name string) string { return p.Path() + "." + strings.TrimPrefix(name, p.Name()+".") }
	foreign := p != nil && p != l.home.Pkg
	// A type argument has several spellings: an alias, or an import path
	// where two packages of one name each declare one.
	if recv := fn.Signature().Recv(); recv != nil {
		if args := receiverTypeArgs(recv); len(args) > 0 {
			target := functionInstance{fn.Origin(), args}
			for key, named := range l.stubInstances {
				if named.same(target) {
					return key
				}
			}
			exact := l.fullName(fn, target)
			if l.stubs[exact] != nil {
				return exact
			}
			if foreign && l.stubs[full(exact)] != nil {
				return full(exact)
			}
			of, _ := receiverOf(recv)
			spelled := types.TypeString(of, l.nameable)
			name = withArguments(name, spelled[strings.IndexByte(spelled, '['):])
		}
	}
	if foreign && len(l.qualified) > 0 {
		if key := full(name); l.qualified[bare(key)] == p.Path() {
			return key
		}
	}
	return name
}

func (l *lowerer) shortName(fn *types.Func) string {
	name := fn.Name()
	if recv := fn.Signature().Recv(); recv != nil {
		t, _ := receiverOf(recv)
		return types.TypeString(t, l.qualify) + "." + name
	}
	if fn.Pkg() != nil && fn.Pkg() != l.home.Pkg {
		return fn.Pkg().Name() + "." + name
	}
	return name
}

// callReceiver reads a method receiver once. A deferred call already
// saved its receiver, and only a local method can alias the caller's place.
func (l *lowerer) callReceiver(call *ast.CallExpr, target *inlineTarget) (string, bool) {
	fun, _ := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if key, ok := l.temps[fun]; ok {
		return read(key), true
	}
	before := l.refusals
	value, _, ok := l.receiverAt(fun, target)
	if !ok && l.refusals == before {
		l.refuse(call.Pos(), "the type check did not resolve this call's receiver")
	}
	return value, l.refusals == before
}

// walk reads a call of a function of the package in place: it copies the
// receiver and the arguments into slots of the call's own, walks the body,
// and carries the results back. known holds the parameters of a followed
// body that keep a constant.
func (l *lowerer) walk(call *ast.CallExpr, fn *types.Func, decl *ast.FuncDecl, inst *instance, known map[*types.Var]constant.Value) {
	sig := fn.Signature()
	if inst != nil {
		sig = inst.sig
	}
	target := l.declaredTarget(fn, decl, sig)
	target.known = known
	var receiver string
	if sig.Recv() != nil {
		var ok bool
		if receiver, ok = l.callReceiver(call, &target); !ok {
			return
		}
	} else {
		l.bindAliases(call, &target)
	}
	args, ok := l.passing(call, sig)
	if !ok {
		return
	}
	passed, ok := args.read(l, receiver, target.aliases)
	if !ok {
		return
	}
	// A generic function's body is read with the types of this call.
	if inst != nil {
		defer l.useTypes(inst.info)()
	}
	// Evaluate operands in the caller. Only the callee and result transfer
	// need its type view and count towards the followed expansion.
	if inst == nil && l.followed[call] == decl {
		b, _ := l.bodyOf(fn)
		defer l.useTypes(b.info)()
	}
	l.enterCall(call, target, passed)
}

// inlineTarget is the function to inline after evaluating the arguments.
// The signature can be specialized even when the declaration is shared.
type inlineTarget struct {
	name   string
	node   ast.Node
	sig    *types.Signature
	origin *types.Func // recursion identity for a declared function
	// Bind directly to this signature's parameters. A nested call made
	// while reading the arguments has its own aliases.
	aliases map[*types.Var]place
	// A call through a closure also binds the objects in its environment.
	bound []capture
	value string
	// known holds the parameters a followed body never changes from the
	// constant this call gives them.
	known map[*types.Var]constant.Value
}

func (l *lowerer) declaredTarget(fn *types.Func, decl *ast.FuncDecl, sig *types.Signature) inlineTarget {
	return inlineTarget{name: l.calleeName(fn), node: decl, sig: sig, origin: fn.Origin()}
}

// enterCall puts the arguments in the callee's frame, runs it through
// its deferred calls, and carries its results back to the caller.
func (l *lowerer) enterCall(call *ast.CallExpr, target inlineTarget, passed []string) {
	if l.treeDepth > 0 || l.followed[call] == target.node {
		l.treeDepth++
		defer func() { l.treeDepth-- }()
	}
	defer l.lowering(target.name)()
	// The results come back in slots of the caller.
	caller := l.f
	var back []string
	for v := range target.sig.Results().Variables() {
		if !l.held(call.Pos(), v.Type(), "a result of "+target.name) {
			return
		}
		back = append(back, l.local("result", v.Type()))
	}
	callee := l.enter(target.name, target.node)
	if l.info.base == l.home.Info {
		l.runsBody(call, target.node)
	}
	callee.call, callee.followed, callee.known = call, l.treeDepth > 0, target.known
	// A function deferred where it is called: recover in it stops a panic.
	if d := l.deferring; d != nil && d.call == call {
		d.direct = callee
	}
	// Parameters given a place are other names for it there.
	callee.aliases = target.aliases
	slots, captured, ok := l.parameters(call.Pos(), target.sig)
	if !ok {
		l.f = caller
		return
	}
	clauses := make([]string, 0, len(slots)+len(target.bound))
	for i, key := range slots {
		clauses = append(clauses, write(key)+" = "+passed[i])
	}
	for i, c := range target.bound {
		key := l.bindCapture(c)
		clauses = append(clauses, write(key)+" = "+funcCapture(target.value, i))
	}
	l.emit(call.Pos(), tla.Transition(l.next(), clauses...))
	l.runFrame(call.Pos(), captured, frameBody(callee.node), target.origin)
	// Copy the results out and clear the frame so dead locals don't
	// distinguish otherwise identical states.
	l.emit(call.Rparen, tla.Transition(l.next(), l.r.resetFrame(callee, back)))
	callee.endPC = len(l.r.instrs)
	l.f = caller
	l.setResults(call, back...)
}

// receive reads what a method is called on, as the method gets it, and
// returns it with its type. A method with a pointer receiver gets the
// pointer. One with a value receiver gets a copy of the struct, and where
// the call is written on a pointer Go follows it for that copy, and stops
// the program when it is nil, though the method never reads its receiver.
// A method of an embedded field is called on that field: on a copy of a
// struct embedded by value, or on an embedded pointer as it is.
func (l *lowerer) receive(fun *ast.SelectorExpr) (string, types.Type, bool) {
	if fun == nil {
		return "", nil, false
	}
	sel := l.selection(fun)
	if sel == nil || sel.Kind() != types.MethodVal {
		return "", nil, false
	}
	of := types.Unalias(sel.Obj().Type().(*types.Signature).Recv().Type())
	_, wants := receiverOf(sel.Obj().Type().(*types.Signature).Recv())
	t, embedded := l.info.TypeOf(fun.X), sel.Index()[:len(sel.Index())-1]
	if p, ok := l.aliasOf(fun.X); ok && !wants && len(embedded) == 0 {
		return p.read(), of, true
	}
	if _, ok := t.Underlying().(*types.Pointer); ok && !l.held(fun.X.Pos(), t, types.ExprString(fun.X)) {
		return "", nil, false
	}
	value, t, ok := l.through(l.read(fun.X), t, embedded, fun.X.Pos(), fun)
	if !ok {
		return "", nil, false
	}
	pointer, isPointer := t.Underlying().(*types.Pointer)
	switch {
	case wants && isPointer:
		return value, of, true
	case wants && len(embedded) > 0:
		l.refuse(fun.Pos(), "%s calls a method with a pointer receiver that is promoted through a struct embedded by value, which takes the address of that struct, and a scenario check follows a pointer only to an object made by &T{...}", types.ExprString(fun))
		return "", nil, false
	case wants:
		l.refuse(fun.Pos(), "%s calls a method with a pointer receiver on a value, which takes its address, and a scenario check follows a pointer only to an object made by &T{...}", types.ExprString(fun))
		return "", nil, false
	case isPointer && l.cellPointer(t):
		l.checkCell(fun.X.Pos(), fun.X, value)
		value, t = l.cellPlace(value, pointer.Elem()).read(), pointer.Elem()
	case isPointer:
		l.checkNil(fun.X.Pos(), value)
		value, t = l.recordPlace(value, pointer.Elem()).read(), pointer.Elem()
	}
	if l.copies(fun.Pos(), t, "the receiver of "+types.ExprString(fun)) {
		return "", nil, false
	}
	return value, of, true
}

// syncOnElement refuses a sync operation on a value in an element of a
// slice, whose index the model would read where the operation runs, not
// where Go read it, and reports whether it did.
func (l *lowerer) syncOnElement(call *ast.CallExpr, p place) bool {
	if p.index != "" {
		l.refuse(call.Pos(), "%s is on a value in an element of a slice, which a scenario check does not read yet: hold it outside the slice, or in a struct the slice points to", types.ExprString(call.Fun))
	}
	return p.index != ""
}

// spread gives the call whose several results are all a call passes, as
// g() in f(g()), with their types, or nil.
func (info typeView) spread(args []ast.Expr) (*ast.CallExpr, *types.Tuple) {
	inner, ok := singleCall(args)
	if !ok {
		return nil, nil
	}
	results, ok := info.TypeOf(args[0]).(*types.Tuple)
	if !ok {
		return nil, nil
	}
	return inner, results
}

// callArgs describes the inputs after nested calls have run. In f(g())
// the slots left by g supply all of f's arguments. Keep the tuple intact
// until each value is converted to the corresponding parameter's type.
type callArgs struct {
	call         *ast.CallExpr
	params       *types.Tuple
	fixed, count int
	inner        *ast.CallExpr
	results      *types.Tuple
	keys         []string
}

// Function values and goroutines already require one argument per parameter.
func fixedArgs(call *ast.CallExpr, sig *types.Signature) callArgs {
	return callArgs{call: call, params: sig.Params(), fixed: sig.Params().Len(), count: len(call.Args)}
}

func (l *lowerer) passing(call *ast.CallExpr, sig *types.Signature) (callArgs, bool) {
	args := fixedArgs(call, sig)
	if inner, results := l.info.spread(call.Args); inner != nil {
		keys, made := l.results[inner]
		if !made || len(keys) != results.Len() {
			// A call the statement refused left nothing, and said why.
			if !made || l.refusals == l.began {
				l.refuse(call.Pos(), "a scenario check reads several values only from a call of a function it walks")
			}
			return args, false
		}
		args.inner, args.results = inner, results
		args.keys, args.count = keys, len(keys)
	}
	packed := sig.Variadic() && !call.Ellipsis.IsValid()
	if packed {
		args.fixed--
	}
	if args.count < args.fixed || !packed && args.count != args.fixed {
		l.refuse(call.Pos(), "the type check did not resolve this call's arguments")
		return args, false
	}
	return args, true
}

func (args callArgs) value(l *lowerer, i int, to types.Type) string {
	if args.inner != nil {
		return l.box(args.inner.Pos(), read(args.keys[i]), args.results.At(i).Type(), to)
	}
	return l.carried(args.call.Args[i], to)
}

// fixedValues passes the receiver first. An alias already denotes its place,
// so only a zero value goes in its slot.
func (args callArgs) fixedValues(l *lowerer, receiver string, aliases map[*types.Var]place) []string {
	var passed []string
	if receiver != "" {
		passed = make([]string, 1, args.params.Len()+1)
		passed[0] = receiver
	} else {
		passed = make([]string, 0, args.params.Len())
	}
	for i := range args.fixed {
		param := args.params.At(i)
		t := param.Type()
		if _, alias := aliases[param]; alias {
			passed = append(passed, l.zero(t))
		} else {
			passed = append(passed, args.value(l, i, t))
		}
	}
	return passed
}

// A variadic call without ... packs the remaining arguments in a fresh
// slice, or nil for none.
func (args callArgs) read(l *lowerer, receiver string, aliases map[*types.Var]place) ([]string, bool) {
	passed := args.fixedValues(l, receiver, aliases)
	call, fixed := args.call, args.fixed
	if fixed == args.params.Len() {
		return passed, true
	}
	st := args.params.At(fixed).Type()
	if args.count == fixed {
		return append(passed, nilSlice), true
	}
	if len(l.guards) > 0 {
		l.refuse(call.Pos(), "%s makes a slice of its arguments on the right of && or ||, which a scenario check does not read yet", types.ExprString(call.Fun))
		return nil, false
	}
	// Where the rest are another call's results, that call is where they are.
	at := call.Args[0].Pos()
	if len(call.Args) > fixed {
		at = call.Args[fixed].Pos()
	}
	elem := st.Underlying().(*types.Slice).Elem()
	if l.copies(at, elem, "the arguments of "+types.ExprString(call.Fun)) {
		return nil, false
	}
	elements := make([]string, args.count-fixed)
	for i := range elements {
		elements[i] = args.value(l, fixed+i, elem)
	}
	n := strconv.Itoa(len(elements))
	return append(passed, l.arrayAt(at, st, "<<"+strings.Join(elements, ", ")+">>", n, n)), true
}
