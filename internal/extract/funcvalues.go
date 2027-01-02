package extract

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/types"
	"slices"
	"strconv"
	"strings"
)

// A function value is a tuple of the function's name, "" for nil, and what
// the value carries with it, as in <<"(x.num).show", 1>>. A
// function literal carries the objects of the variables it captures,
// which live in objects of their own as a goroutine's do; a method value
// carries the value its method is called on; a function carries nothing.
//
// A call through a value runs, at run time, the function the value names:
// one branch for each function the code sets the value to, found from
// where it sets it (see sources), as a call on an interface has one for
// each type. Where the check cannot follow where the value came from, the
// call is refused, naming it. A function of another package used as a value is
// called as a call of it is, through a stub, a call the check reads
// exactly, or the outside call policy.

// nilFunc is the nil function value.
var nilFunc = funcValue("", nil)

// noopName names the function the outside call policy makes up for a
// func() another package returns: one that does nothing, as a release
// whose work the check does not follow.
const noopName = "a function of another package that does nothing"

// noopFunc is the value of that function.
var noopFunc = funcValue(noopName, nil)

// funcValue writes a function value.
func funcValue(name string, env []string) string {
	return "<<" + strings.Join(append([]string{quote(name)}, env...), ", ") + ">>"
}

// boundFunc reads the name of the function a value holds.
func boundFunc(value string) string { return value + "[1]" }

// funcCapture reads the ith value in the environment given to funcValue,
// counted from zero. The name comes before them.
func funcCapture(value string, i int) string {
	return value + "[" + strconv.Itoa(i+2) + "]"
}

// literalName names a function literal by its place.
func (l *lowerer) literalName(lit *ast.FuncLit, inst *instance) string {
	name := "func literal at " + l.position(lit.Pos()).String()
	if inst != nil {
		name += "[" + inst.key + "]"
	}
	return name
}

// candidate is a function the program uses as a value.
type candidate struct {
	name string
	// fn is the function or method, or nil for a literal.
	fn     *types.Func
	target functionInstance
	// method is set for a method value, which carries its receiver.
	method bool
	// expr is set for a method expression, which takes it first; see
	// methodexprs.go.
	expr bool
	lit  *ast.FuncLit
	inst *instance
	sig  *types.Signature
	// sealed is set for a method value of an object another package makes
	// from constants alone, as runner.NewLocal().Busy:
	// no code of the package reaches the object but through the value, so
	// a call through it is a call outside the package on what it is given.
	sealed bool
	// maker is the function of another package that gave one the check knows
	// nothing of, and remedy how to get past it.
	maker    *types.Func
	remedy   string
	fromStub bool
	// element is set where the value may come out of a slice. The check looks
	// only at the literals that list its functions, so the value may hold
	// another of this name, from a store or an append.
	element bool
	// cancels is set where one of the functions of this name may be the cancel
	// of a context, which keeps the cause it is given.
	cancels bool
	// once is the call of sync.OnceFunc, OnceValue or OnceValues that
	// made the function, or nil.
	once *ast.CallExpr
}

// valueSig is the signature a value of the candidate has: a method
// value's has no receiver.
func (c candidate) valueSig() *types.Signature {
	if c.method {
		return types.NewSignatureType(nil, nil, nil, c.sig.Params(), c.sig.Results(), c.sig.Variadic())
	}
	return c.sig
}

// Both the stored value and each possible source use the same tag.
// Neither the signature nor the printed type names identify an instance.
func (l *lowerer) functionCandidate(e ast.Expr, fn *types.Func) candidate {
	c := candidate{name: fn.FullName(), fn: fn, sig: fn.Signature()}
	if !generic(fn) {
		return c
	}
	// A selection inside a generic body still names the original
	// receiver. Resolve it on the substituted receiver before binding.
	if sel, ok := e.(*ast.SelectorExpr); ok && fn.Signature().Recv() != nil {
		obj, _, _ := types.LookupFieldOrMethod(l.info.TypeOf(sel.X), true, l.pkg.Pkg, fn.Name())
		if method, ok := obj.(*types.Func); ok {
			fn, c.fn, c.sig = method, method, method.Signature()
		}
	}
	c.target = l.functionInstance(e, fn)
	if fn.Signature().Recv() == nil {
		if sig := callableSig(l.info.TypeOf(e)); sig != nil {
			c.sig = sig
		}
	}
	i := slices.IndexFunc(l.valueInstances, c.target.same)
	if i < 0 {
		i = len(l.valueInstances)
		l.valueInstances = append(l.valueInstances, c.target)
	}
	c.name = fn.Origin().FullName() + "#" + strconv.Itoa(i)
	return c
}

func (l *lowerer) indexedFunction(e ast.Expr) *types.Func {
	switch e.(type) {
	case *ast.IndexExpr, *ast.IndexListExpr:
		if fn := l.functionOf(unindexed(e)); fn != nil && fn.Signature().TypeParams().Len() > 0 {
			return fn
		}
	}
	return nil
}

// methodValue reads a method value x.m: the method's name and the value
// it is called on, which Go reads where the method value is made.
func (l *lowerer) methodValue(x *ast.SelectorExpr, sel *types.Selection) string {
	fn, _ := sel.Obj().(*types.Func)
	if fn == nil || len(sel.Index()) > 1 {
		l.refuse(x.Pos(), "%s is a method value reached through an embedded field, which a scenario check does not read yet", types.ExprString(x))
		return nilFunc
	}
	if types.IsInterface(fn.Signature().Recv().Type()) {
		l.refuse(x.Pos(), "%s is a method value of an interface, which a scenario check does not read yet: use a function literal that calls the method", types.ExprString(x))
		return nilFunc
	}
	_, wantsPointer := fn.Signature().Recv().Type().(*types.Pointer)
	_, isPointer := l.info.TypeOf(x.X).Underlying().(*types.Pointer)
	if f := selectedField(l.pkg.Info, x.X); wantsPointer && !isPointer && f != nil && l.inCell(f) && atomicOps[fn.Name()] && fn.Pkg() != nil && fn.Pkg().Path() == "sync/atomic" {
		// A typed atomic's operation made on a field that lives in a cell
		// carries the cell (see atomicvalues.go).
		cell, ok := l.fieldCellAddress(x, ast.Unparen(x.X).(*ast.SelectorExpr))
		if !ok {
			return nilFunc
		}
		return funcValue(l.functionCandidate(x, fn).name, []string{cell})
	}
	if wantsPointer != isPointer {
		l.refuse(x.Pos(), "%s is a method value that takes the address of what it is made on, or copies what it points to, which a scenario check does not read yet", types.ExprString(x))
		return nilFunc
	}
	// Go keeps a nil pointer in the value; the method may never read it.
	return funcValue(l.functionCandidate(x, fn).name, []string{l.numeric(x.X)})
}

// literalValue reads a function literal used as a value: its name, and
// the objects of the variables it captures.
func (l *lowerer) literalValue(lit *ast.FuncLit) string {
	captured, ok := l.captures(lit)
	if !ok {
		return nilFunc
	}
	env, ok := l.appendCaptures(nil, captured)
	if !ok {
		return nilFunc
	}
	return funcValue(l.literalName(lit, l.literalInstance(lit)), env)
}

// callValue lowers a call through a value that holds a function.
func (l *lowerer) callValue(call *ast.CallExpr) {
	t := l.info.TypeOf(call.Fun)
	if t == nil {
		l.refuse(call.Pos(), "the type check did not resolve what %s calls", types.ExprString(call.Fun))
		return
	}
	sig, _ := t.Underlying().(*types.Signature)
	text := types.ExprString(call.Fun)
	if sig == nil || sig.Variadic() || len(call.Args) != sig.Params().Len() {
		l.refuse(call.Pos(), "a scenario check does not read this call's arguments yet: it passes a variable number of them, or the results of another call")
		return
	}
	// The functions the value can hold, from where the code set it.
	l.throughSlice = false
	found, why := l.sources(call.Fun, map[types.Object]bool{})
	if why != "" {
		l.refuse(call.Pos(), "%s is a call through a value that holds a function, and the check cannot tell which function it runs: %s", text, why)
		return
	}
	var cands []candidate
	for _, c := range found {
		if !types.Identical(c.valueSig(), sig) {
			continue
		}
		if l.throughSlice {
			// One it found on a way without a slice may still be the name of
			// one that came out of a slice. So a method of an object only the
			// value holds ends the check: an element may hold the same method
			// of an object the scenario shares.
			c.element, c.sealed = true, false
		}
		// One method may come from a sealed object in one place and from
		// one the scenario holds in another: it is sealed only where every
		// place it comes from is.
		c.cancels = onlyKeeps(c.maker) || c.element && takesCause(sig)
		if i := slices.IndexFunc(cands, func(o candidate) bool { return o.name == c.name }); i >= 0 {
			cands[i].sealed = cands[i].sealed && c.sealed
			cands[i].fromStub = cands[i].fromStub || c.fromStub
			cands[i].cancels = cands[i].cancels || c.cancels
			if onlyKeeps(cands[i].maker) {
				cands[i].maker, cands[i].remedy = c.maker, c.remedy
			}
			continue
		}
		cands = append(cands, c)
	}
	// Where the code sets the value to no function, as an optional hook a
	// caller outside the package may set, it is nil in every run the check
	// explores: the call stops the program, as Go's does, and code that
	// checks for nil first never makes it. A value set where the check did
	// not see ends the check below.
	defer l.argumentsFirst(call)()
	value := l.heldCallee(call, call.Fun)
	l.checkNil(call.Pos(), boundFunc(value))
	outs := l.resultSlots(sig.Results())
	end := l.label()
	for _, c := range cands {
		body := l.candidateBody(c)
		next := l.when(call.Pos(), l.markedCallee(body, c.name, boundFunc(value)+" = "+quote(c.name)))
		delete(l.results, call)
		// A function that is already running, or a method of another
		// package, ends the check where the value holds it, and only there.
		if why := l.unrunnable(c); why != "" {
			l.emit(call.Pos(), "GoHalt(s, "+quote("the value holds "+c.name+", "+why+", at "+l.position(call.Pos()).String())+")")
			l.mark(next)
			continue
		}
		if why := l.judgeUnknown(call, c); why != "" {
			// The value may hold another function where the call runs, or none.
			l.emit(call.Pos(), "GoHalt(s, "+quote(why+", at "+l.position(call.Pos()).String())+")")
			l.mark(next)
			continue
		}
		if why := l.tryCallee(call, body, func() { l.runCandidate(call, c, value, sig) }); why != "" {
			l.emit(call.Pos(), "GoHalt(s, "+quote("the value holds "+c.name+", which the check cannot read ("+why+"), at "+l.position(call.Pos()).String())+")")
			l.mark(next)
			continue
		}
		l.copyResults(call, outs)
		l.jump(call.Pos(), end)
		l.mark(next)
	}
	unseen := "the value holds a function the check did not see the package make, at " + l.position(call.Pos()).String()
	if l.fromSlice(call.Fun) {
		unseen += ": " + listIt
	}
	l.emit(call.Pos(), "GoHalt(s, "+quote(unseen)+")")
	l.mark(end)
	l.setResults(call, outs...)
}

// listIt is what a message says to do where a slice holds a function the check
// does not know.
const listIt = "the check knows a function a slice holds only where a slice literal lists the function itself, so list it there, or call it by its name"

// fromSlice reports an element of a slice, or a variable that is set to one,
// as a range over a slice sets its variable.
func (l *lowerer) fromSlice(e ast.Expr) bool {
	element := func(e ast.Expr) bool {
		x, ok := ast.Unparen(e).(*ast.IndexExpr)
		return ok && l.sliceOf(x.X) != nil
	}
	if id, ok := ast.Unparen(e).(*ast.Ident); ok {
		if v, ok := l.info.use(id).(*types.Var); ok {
			return slices.ContainsFunc(l.pkg.sets().sets[cmp.Or(l.variableOrigins[v], v)], func(s setSite) bool { return s.over || element(s.value) })
		}
	}
	return element(e)
}

// onlyKeeps reports a function of package context. The cancel function one gives
// keeps the cause it is given, and changes nothing.
func onlyKeeps(maker *types.Func) bool {
	return maker != nil && packagePath(maker.Pkg()) == "context"
}

// takesCause reports the signature of a cancel that is given a cause.
func takesCause(sig *types.Signature) bool {
	return sig.Params().Len() == 1 && isError(sig.Params().At(0).Type()) && sig.Results().Len() == 0
}

// judgeUnknown says why a call of a function another package gave cannot be
// taken to do nothing, or gives "": it is given memory the package reads, or a
// function, or an interface that may hold either. Nothing says what its body
// does with that.
func (l *lowerer) judgeUnknown(call *ast.CallExpr, c candidate) string {
	if c.name != noopName || c.maker == nil || onlyKeeps(c.maker) && !c.element {
		return ""
	}
	who := l.calleeName(c.maker) + " is outside the package the check reads, and gave the function that " + types.ExprString(call.Fun) + " calls"
	if onlyKeeps(c.maker) {
		who = types.ExprString(call.Fun) + " may come out of a slice, which may hold a function another package gave that no slice literal lists"
	}
	for i, arg := range call.Args {
		mem := l.memory(arg, false)
		l.memoryUse().narrow(&mem)
		t := l.info.TypeOf(arg)
		remedy := c.remedy
		if mem.Code {
			// The check does not follow a function into one a stub gives.
			remedy = "call it from a function of the package, and give that function a stub"
		}
		if len(mem.Cells) > 0 || mem.Code || mem.Hidden && !isContext(t) {
			return fmt.Sprintf("%s, which may change what it is given, %s, a %s: %s", who, types.ExprString(arg), types.TypeString(t, l.qualify), remedy)
		}
		// A value that leads to no memory may still have a method that writes a
		// package variable.
		iface, _ := c.valueSig().Params().At(i).Type().Underlying().(*types.Interface)
		if iface == nil || types.IsInterface(t) || l.info.value(arg).IsNil() {
			continue
		}
		if m, _, why, _ := (methodReader{l: l}).check(t, iface); why != "" {
			return fmt.Sprintf("%s, which may run the %s of what it is given, %s, a %s, which %s: %s", who, m, types.ExprString(arg), types.TypeString(t, l.qualify), why, remedy)
		}
	}
	return ""
}

// runCandidate runs one function a call through a value may run.
func (l *lowerer) runCandidate(call *ast.CallExpr, c candidate, value string, sig *types.Signature) {
	receiver := ""
	if c.method {
		receiver = funcCapture(value, 0)
	}
	var stub ast.Node
	if c.fn != nil {
		if c.target.origin != nil {
			stub = l.instanceStub(call, c.fn, c.target)
		} else {
			stub = l.stubFor(c.fn)
		}
	}
	switch {
	case c.once != nil:
		l.runOnce(call, c, value)
	case l.callsOnFirst(c):
		l.callOnFirst(call, c.fn, c.sig.Params().At(0).Type())
	case c.fn != nil && stub == nil && l.plan != nil && l.selectBody(call, c.fn, c.target.args, l.pkg.decls[c.fn.Origin()]):
		l.followValue(call, c)
	case c.name == noopName:
		l.approximate(call)
		// Go evaluates what the call passes, and the function does
		// nothing with it. What makes something is made here, as nothing
		// else consumes it.
		for _, arg := range call.Args {
			if c.cancels {
				l.causeGiven(arg)
			}
			if makes(l, arg) {
				l.carry(arg)
			} else {
				l.evaluate(arg)
			}
		}
		if c.sig.Results().Len() > 0 {
			l.choose(call, c.sig.Results(), nil, nil)
			break
		}
		l.update(call.Pos())
	case c.atomicType(l) != nil:
		l.approximate(call)
		l.refuseUnrun(call, c.fn)
		l.runAtomicValue(call, c, value)
	case stub != nil:
		// A stub stands in for the function, as for a direct call.
		l.stubbed(call, c.fn, stub, receiver)
	case c.sealed:
		// What the call is given follows the policy for calls outside the
		// package; the object it is made on reaches nothing of the
		// scenario's.
		if why := l.unguessable(call, c.fn, nil, false); why != "" {
			l.refuse(call.Pos(), "%s", why)
			return
		}
		l.evaluateOperands(call, nil)
		l.fill(call, c.fn)
		l.guess(call, c.fn, nil, l.keptResults(call, c.fn, nil, ""))
	case c.lit != nil:
		l.literals = append(l.literals, c.lit)
		defer func() { l.literals = l.literals[:len(l.literals)-1] }()
		args := fixedArgs(call, sig).fixedValues(l, receiver, nil)
		if c.inst != nil {
			defer l.useTypes(c.inst.info)()
		}
		l.enterCall(call, inlineTarget{
			name: c.name, node: c.lit, sig: c.sig,
			bound: l.closureVars(c.lit), value: value,
		}, args)
	case !l.pkg.hasBody(c.fn):
		// A stub invoking an imported callback needs the callback's real
		// result too. Do not silently substitute a sample for that result.
		if !c.method && (c.target.origin != nil || c.fromStub) {
			if !emptyContext(c.fn) {
				l.approximate(call)
			}
			l.evaluateOperands(call, nil)
			if !l.known(call, c.fn, nil, nil) {
				l.refuse(call.Pos(), "give %s a stub to run it as a callback", l.instanceName(c.fn, c.target))
			}
			return
		}
		l.outside(call, c.fn, nil, nil)
	default:
		decl := l.pkg.decls[c.fn.Origin()]
		argv := fixedArgs(call, sig).fixedValues(l, receiver, nil)
		sig := c.fn.Signature()
		if c.target.origin != nil {
			inst, why := l.specialize(l.info, c.fn, decl, c.target.args)
			if why != "" {
				l.refuse(call.Pos(), "%s %s", c.name, why)
				return
			}
			defer l.useTypes(inst.info)()
			sig = inst.sig
			for i, arg := range call.Args {
				param := sig.Params().At(i)
				if _, ok := param.Type().Underlying().(*types.Signature); ok {
					defer l.bindCallback(param, arg, false)()
				}
			}
		}
		l.enterCall(call, l.declaredTarget(c.fn, decl, sig), argv)
	}
}

// unrunnable says why a call through a value cannot run the candidate, or
// "": it is already running, or it is a method of another package.
func (l *lowerer) unrunnable(c candidate) string {
	switch {
	case c.lit != nil && slices.Contains(l.literals, c.lit), c.fn != nil && slices.Contains(l.active, c.fn.Origin()):
		return "which is already running, and a scenario check does not read a function that reaches itself"
	case c.fn != nil && c.method && (!c.sealed || answersTime(c.fn) || writesTime(c.fn)) && l.stubFor(c.fn) == nil && c.atomicType(l) == nil && !l.pkg.hasBody(c.fn):
		return "a method of another package, which a scenario check does not call through a value yet"
	}
	return ""
}

// A capture pairs a variable with its first use in a function literal.
type capture struct {
	v   *types.Var
	use *ast.Ident
}

// closureVars lists the variables a literal captures in order of first
// use. Both making a closure and calling it need this same order.
func (l *lowerer) closureVars(lit *ast.FuncLit) []capture {
	var vars []capture
	seen := map[*types.Var]bool{}
	ast.Inspect(lit.Body, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if !ok {
			return true
		}
		v, ok := l.info.use(id).(*types.Var)
		if !ok || !l.escapes(v) || v.Pos() >= lit.Pos() && v.Pos() < lit.End() || seen[v] {
			return true
		}
		seen[v] = true
		vars = append(vars, capture{v, id})
		return true
	})
	return vars
}

// appendCaptures passes the objects in the order the literal will bind
// them, whether the literal runs in the caller or in a new goroutine.
func (l *lowerer) appendCaptures(args []string, captured []capture) ([]string, bool) {
	for _, c := range captured {
		key, ok := l.slot(c.use, c.v)
		if !ok {
			return nil, false
		}
		args = append(args, read(key))
	}
	return args, true
}

func (l *lowerer) bindCapture(c capture) string {
	return l.f.bind(c.v, l.localWith(c.v.Name(), `""`))
}

// throughValue reports a call through a value that holds a function: a
// variable, a field or another expression of a function type, not a
// function, a method or a function literal.
func (l *lowerer) throughValue(call *ast.CallExpr) bool {
	fun := ast.Unparen(call.Fun)
	t := l.info.TypeOf(fun)
	if t == nil {
		return false
	}
	if _, ok := t.Underlying().(*types.Signature); !ok {
		return false
	}
	switch x := fun.(type) {
	case *ast.FuncLit:
		return false
	case *ast.Ident:
		_, isVar := l.info.use(x).(*types.Var)
		return isVar
	case *ast.SelectorExpr:
		if sel := l.selection(x); sel != nil {
			return sel.Kind() == types.FieldVal
		}
		_, isFunc := l.info.use(x.Sel).(*types.Func)
		return !isFunc
	}
	return true
}

// sealedMethod gives the method of a method value made on an object a
// function of another package makes from constants alone, or reports
// false: the method is a concrete one of another package, not a method of
// an interface the package's own type may implement, and not one of a
// package the model gives a meaning of its own.
func (l *lowerer) sealedMethod(x *ast.SelectorExpr) (*types.Func, bool) {
	sel := l.selection(x)
	if sel == nil || sel.Kind() != types.MethodVal {
		return nil, false
	}
	fn, _ := sel.Obj().(*types.Func)
	if fn == nil || fn.Pkg() == nil || fn.Pkg() == l.pkg.Pkg || syncFamily(fn.Pkg()) || types.IsInterface(fn.Signature().Recv().Type()) {
		return nil, false
	}
	call, ok := ast.Unparen(x.X).(*ast.CallExpr)
	if !ok {
		return nil, false
	}
	// The maker is a function, not a method, whose receiver might hold the
	// scenario's values and pass them on.
	maker := l.functionOf(call.Fun)
	// A stub for the maker makes the object in the scenario's place, and
	// may make nil.
	if maker == nil || maker.Pkg() == nil || maker.Pkg() == l.pkg.Pkg || syncFamily(maker.Pkg()) || maker.Signature().Recv() != nil || l.stubFor(maker) != nil {
		return nil, false
	}
	// A stub for the method would be given the object, which the value
	// does not carry.
	if l.stubFor(fn) != nil {
		return nil, false
	}
	for _, arg := range call.Args {
		if l.info.value(arg).Value == nil {
			return nil, false
		}
	}
	return fn, true
}

// sources finds the functions a value of a function type can hold, from
// where the package's code sets it: a function, a method value or a
// literal written there; the assignments to a variable or a field and the
// struct literals that set a field; the arguments the callers of a
// function pass a parameter; the returns of a function the value is the
// result of; and the literals that list the elements of a slice it is taken
// from. It says why where it cannot follow one, beside the functions it
// found. For a slice it finds the functions the elements can be.
func (l *lowerer) sources(e ast.Expr, seen map[types.Object]bool) ([]candidate, string) {
	e = ast.Unparen(e)
	if tv := l.info.value(e); tv.IsNil() {
		return nil, ""
	}
	if fn := l.indexedFunction(e); fn != nil {
		return []candidate{l.functionCandidate(e, fn)}, ""
	}
	switch x := e.(type) {
	case *ast.FuncLit:
		if instances := l.literalInstances[x]; len(instances) > 0 {
			var found []candidate
			for _, inst := range instances {
				found = append(found, candidate{name: l.literalName(x, inst), lit: x, sig: inst.sig, inst: inst})
			}
			return found, ""
		}
		sig, _ := l.info.TypeOf(x).(*types.Signature)
		return []candidate{{name: l.literalName(x, nil), lit: x, sig: sig}}, ""
	case *ast.Ident:
		switch obj := l.info.use(x).(type) {
		case *types.Func:
			return []candidate{l.functionCandidate(x, obj)}, ""
		case *types.Var:
			return l.setTo(obj, seen)
		}
	case *ast.SelectorExpr:
		if sel := l.selection(x); sel != nil {
			fn, _ := sel.Obj().(*types.Func)
			switch {
			case sel.Kind() == types.MethodVal && fn != nil:
				_, sealed := l.sealedMethod(x)
				c := l.functionCandidate(x, fn)
				c.method, c.sealed = true, sealed
				return []candidate{c}, ""
			case sel.Kind() == types.FieldVal:
				v, _ := sel.Obj().(*types.Var)
				return l.setTo(v, seen)
			case sel.Kind() == types.MethodExpr:
				return l.methodExprCandidate(x, sel), ""
			}
		} else if fn, ok := l.info.use(x.Sel).(*types.Func); ok {
			return []candidate{l.functionCandidate(x, fn)}, ""
		}
	case *ast.CallExpr:
		// A conversion to a named function type keeps the function.
		if l.info.value(x.Fun).IsType() && len(x.Args) == 1 {
			return l.sources(x.Args[0], seen)
		}
		return l.returned(x, 0, seen)
	case *ast.IndexExpr:
		if l.sliceOf(x.X) != nil {
			found, why := l.elements(x.X, seen)
			if why != "" {
				why += ". " + strings.ToUpper(listIt[:1]) + listIt[1:]
			}
			return found, why
		}
	case *ast.SliceExpr:
		if l.sliceOf(x.X) != nil {
			return l.sources(x.X, seen)
		}
	case *ast.CompositeLit:
		if l.sliceOf(x) == nil {
			break
		}
		var all []candidate
		why := ""
		for _, elt := range x.Elts {
			found, w := l.sources(elt, seen)
			all, why = append(all, found...), cmp.Or(why, w)
		}
		return all, why
	}
	return nil, types.ExprString(e) + " gives it, which the check does not follow"
}

// elements finds the functions the elements of the slice e can be: what the
// slice's literals list. It does not look for a store in an element, an append
// or a write through another slice of the array. The call runs the function the
// model's array holds at that moment, and ends the check where no literal lists
// it.
func (l *lowerer) elements(e ast.Expr, seen map[types.Object]bool) ([]candidate, string) {
	l.throughSlice = true
	return l.sources(e, seen)
}

// returned finds the functions the nth result of a call of a function of
// the package can be: what its returns give in that place.
func (l *lowerer) returned(x *ast.CallExpr, at int, seen map[types.Object]bool) ([]candidate, string) {
	fn := l.functionOf(unindexed(x.Fun))
	if fn == nil {
		fn = l.seam(x)
	}
	if fun, ok := ast.Unparen(x.Fun).(*ast.SelectorExpr); ok {
		if sel := l.selection(fun); sel != nil && sel.Kind() == types.MethodVal {
			fn, _ = sel.Obj().(*types.Func)
		}
	}
	// A method of an interface returns what the types of the package that
	// implement it return, as release, err := s.locker.Acquire(ctx).
	if fn != nil && fn.Signature().Recv() != nil && types.IsInterface(fn.Signature().Recv().Type()) {
		iface, _ := fn.Signature().Recv().Type().Underlying().(*types.Interface)
		impls := l.implementers(iface, fn.Name())
		if len(impls) == 0 {
			return nil, types.ExprString(x) + " gives it, and no type of the package implements " + fn.Name()
		}
		// As for a call on the interface, an implementation the check
		// cannot read keeps no other from running: it gives no function
		// here, and a value that comes from it ends the check where it is
		// called.
		var all []candidate
		for _, impl := range impls {
			if impl.decl == nil || impl.decl.Body == nil || impl.promoted {
				continue
			}
			if found, why := l.returnsOf(x, impl.method, at, seen, false); why == "" {
				all = append(all, found...)
			}
		}
		return all, ""
	}
	if found, ok := l.onceCandidate(x, fn); ok {
		return found, ""
	}
	return l.returnsOf(x, fn, at, seen, true)
}

// returnsOf finds what the returns of fn, a function of the package, give
// in the result's place at. Where stubbed is set and a stub stands in for
// fn, the call runs the stub, so its returns are read instead; a call that
// dispatches through an interface runs the method's own body.
func (l *lowerer) returnsOf(x *ast.CallExpr, fn *types.Func, at int, seen map[types.Object]bool, stubbed bool) ([]candidate, string) {
	var stub ast.Node
	if fn != nil && stubbed {
		stub = l.callStub(x, fn)
	}
	if fn != nil && stub == nil && !l.pkg.hasBody(fn) && at < fn.Signature().Results().Len() && l.noop(fn.Signature().Results().At(at).Type()) {
		// The policy makes up a function of another package that
		// returns nothing as one that does nothing.
		sig := fn.Signature().Results().At(at).Type().Underlying().(*types.Signature)
		return []candidate{{name: noopName, sig: sig, maker: fn, remedy: l.advice(x, fn)}}, ""
	}
	// A stub's returns give what the call gives.
	var body *ast.BlockStmt
	if stub != nil {
		_, _, body = l.signature(stub)
	} else if fn != nil && l.pkg.decls[fn.Origin()] != nil {
		decl := l.pkg.decls[fn.Origin()]
		body = decl.Body
		if generic(fn) {
			inst, why := l.instantiate(x, fn, decl)
			if why != "" {
				return nil, fn.Name() + " " + why
			}
			defer l.useTypes(inst.info)()
		}
	}
	if fn == nil || body == nil || at >= fn.Signature().Results().Len() {
		return nil, types.ExprString(x) + " gives it, and the check follows a function only out of a function of the package or a stub"
	}
	if seen[fn] {
		return nil, ""
	}
	// Marked only while its returns are read, so another of its results
	// is read too.
	seen[fn] = true
	defer delete(seen, fn)
	var all []candidate
	why := ""
	// As in setTo, a return the check cannot follow hides no other.
	gives := func(found []candidate, w string) { all, why = append(all, found...), cmp.Or(why, w) }
	ast.Inspect(body, func(n ast.Node) bool {
		if _, lit := n.(*ast.FuncLit); lit {
			return false
		}
		ret, ok := n.(*ast.ReturnStmt)
		if !ok {
			return true
		}
		// return inner() passes on what another call gives.
		if inner, ok := singleCall(ret.Results); ok && fn.Signature().Results().Len() > 1 {
			gives(l.returned(inner, at, seen))
		} else if len(ret.Results) != fn.Signature().Results().Len() {
			gives(nil, types.ExprString(x)+" returns its results without naming them, which the check does not follow")
		} else {
			gives(l.sources(ret.Results[at], seen))
		}
		return true
	})
	return all, why
}

type callbackArg struct {
	expr     ast.Expr
	fromStub bool
}

func (l *lowerer) bindCallback(param *types.Var, arg ast.Expr, fromStub bool) func() {
	if l.callbackArgs == nil {
		l.callbackArgs = make(map[*types.Var]callbackArg)
	}
	previous := l.callbackArgs[param]
	l.callbackArgs[param] = callbackArg{arg, fromStub}
	return func() { l.callbackArgs[param] = previous }
}

// setTo finds the functions a variable or a field is set to anywhere in
// the package, and, for a parameter, what the callers of its function
// pass it.
func (l *lowerer) setTo(v *types.Var, seen map[types.Object]bool) ([]candidate, string) {
	if v == nil || seen[v] {
		return nil, ""
	}
	seen[v] = true
	var all []candidate
	var why string
	arg := l.callbackArgs[v]
	index := l.pkg.sets()
	source := cmp.Or(l.variableOrigins[v], v)
	if arg.expr != nil {
		all, why = l.sources(arg.expr, seen)
	}
	// Assignments in a test cannot replace a seam of the production package.
	global := source.Parent() == source.Pkg().Scope() && !strings.HasSuffix(l.pkg.Fset.Position(source.Pos()).Filename, "_test.go")
	// A place the check cannot follow hides none of the functions the others
	// give: a loop over a slice runs those, and stops at the rest.
	gives := func(found []candidate, w string) { all, why = append(all, found...), cmp.Or(why, w) }
	for _, s := range index.sets[source] {
		if global && s.test || s.argument && arg.expr != nil {
			continue
		}
		if s.over {
			// Where the check cannot follow the slice, a call in the loop
			// ends the check where it is made. A loop over a slice that is
			// empty in every run makes none.
			found, _ := l.elements(s.value, seen)
			all = append(all, found...)
		} else if s.result < 0 {
			gives(l.sources(s.value, seen))
		} else if inner, ok := ast.Unparen(s.value).(*ast.CallExpr); ok {
			gives(l.returned(inner, s.result, seen))
		} else {
			gives(nil, "it is set from "+types.ExprString(s.value)+", which the check does not follow")
		}
	}
	if arg.expr == nil && index.literal[source] && why == "" {
		why = v.Name() + " is a parameter of a function literal, whose callers the check does not follow"
	}
	// Copies of a stub parameter still need the real callback result,
	// including when the stub reassigns the parameter.
	if arg.fromStub {
		for i := range all {
			all[i].fromStub = true
		}
	}
	return all, why
}

// singleCall gives the call a list of one call is.
func singleCall(exprs []ast.Expr) (*ast.CallExpr, bool) {
	if len(exprs) != 1 {
		return nil, false
	}
	c, ok := ast.Unparen(exprs[0]).(*ast.CallExpr)
	return c, ok
}

// noop reports a function type the outside call policy makes up as one
// that does nothing: it returns nothing, or booleans, integers, strings
// and errors, which it makes up as it makes up a call's results, as the
// stop function context.AfterFunc gives returns a bool.
func (l *lowerer) noop(t types.Type) bool {
	sig, ok := t.Underlying().(*types.Signature)
	if !ok {
		return false
	}
	for v := range sig.Results().Variables() {
		switch k, _ := l.kindOf(v.Type()); {
		case k == boolean, k == integer, k == duration, k == text, isError(v.Type()):
		default:
			return false
		}
	}
	return true
}
