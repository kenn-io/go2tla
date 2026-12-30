package extract

import (
	"go/ast"
	"go/types"
	"slices"
	"strings"
)

// A stub is a Go function of the test that stands in for a call the check
// cannot read: a function or method of another package, or a method of an
// interface no type of the package implements. The check reads the stub
// in place of the call, as it reads any function of the package. It takes
// what the call is made on, for a method, and then the call's arguments,
// and returns what the call returns.

// Stub names a stub by the call it stands in for, as a message names the
// call: "time.Now", "time.Time.Unix" or "Store.Get".
type Stub struct {
	Name string
	Func ast.Node
}

// stubFor gives the stub for the callee fn, or nil. It keeps the name it
// asked under, for misnamedStubs.
func (l *lowerer) stubFor(fn *types.Func) ast.Node {
	if len(l.stubs) == 0 {
		return nil
	}
	name := l.calleeName(fn)
	if !unresolved(fn) {
		l.asked[name] = true
	}
	return l.stubs[name]
}

// Discovery and execution must follow the same replacement. Discovery
// can inspect calls that never run, so only execution validates bindings.
func (l *lowerer) stubKey(fn *types.Func, target functionInstance) string {
	if name := l.instanceName(fn, target); l.stubs[name] != nil {
		return name
	}
	return l.calleeName(fn)
}

func (l *lowerer) hasInstanceStub(fn *types.Func) bool { return len(l.instanceStubs(fn)) > 0 }

// instanceStubs lists the stubs for any instance of fn, however their names
// spell the package that declares it.
func (l *lowerer) instanceStubs(fn *types.Func) []string {
	var keys []string
	for key := range l.stubs {
		if strings.Contains(key, "[") && l.namesInstanceOf(key, fn) {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	return keys
}

// namesInstanceOf reports whether the stub key is for fn or an instance of
// it.
func (l *lowerer) namesInstanceOf(key string, fn *types.Func) bool {
	if named, ok := l.stubInstances[key]; ok {
		// Another type check of the package has its own objects.
		return named.origin.FullName() == fn.Origin().FullName()
	}
	name, short := bare(key), bare(l.shortName(fn))
	p := fn.Pkg()
	if p == nil || p == l.home.Pkg {
		return name == short
	}
	if name == p.Path()+"."+strings.TrimPrefix(short, p.Name()+".") {
		return true
	}
	// The import path of a standard package is a short name too, which is
	// that package's where the code calls it (see resolveStubs).
	path, _, _ := strings.Cut(name, ".")
	return name == short && (p.Path() == path || !l.stubOwners[name][path])
}

// refuseUnrun refuses the stub for fn, whose call the check has given a meaning
// of its own, as it does for a lock or an atomic. The stub did not run, and
// the check would say nothing of it.
func (l *lowerer) refuseUnrun(call *ast.CallExpr, fn *types.Func) {
	name := l.stubKey(fn, l.functionInstance(call.Fun, fn))
	if l.stubs[name] != nil {
		l.asked[name] = true
		l.refuse(call.Pos(), "the stub for %s would not run: the check gives %s a meaning of its own. Remove the stub, or %s", name, name, stubTheCaller)
	}
}

// A stub for a particular instance takes precedence over a bare name.
// A bare name can stand for only one instance, even when two instances
// have identical signatures.
func (l *lowerer) callStub(call *ast.CallExpr, fn *types.Func) ast.Node {
	if len(l.stubs) == 0 {
		return nil
	}
	return l.instanceStub(call, fn, l.functionInstance(call.Fun, fn))
}

func (l *lowerer) instanceStub(call *ast.CallExpr, fn *types.Func, target functionInstance) ast.Node {
	if len(l.stubs) == 0 || len(target.args) == 0 {
		return l.stubFor(fn)
	}
	name := l.stubKey(fn, target)
	stub := l.stubs[name]
	l.asked[name] = true
	if stub == nil {
		// A shared map can contain unused instances, but a call of the
		// same declaration must not silently fall back to sampled results.
		if l.hasInstanceStub(fn) {
			l.refuse(call.Pos(), "no stub matches %s: a stub for another instance does not stand in for it, so add one under this name", l.instanceName(fn, target))
		}
	} else {
		if l.stubTargets == nil {
			l.stubTargets = map[string]functionInstance{}
		}
		if prior, ok := l.stubTargets[name]; ok && !prior.same(target) {
			l.refuse(call.Pos(), "%s", severalInstances(name, l.fullName(fn, prior), l.fullName(fn, target)))
		}
		l.stubTargets[name] = target
	}
	return stub
}

// severalInstances refuses a name for two instances. Types that functions
// declare have no path to tell them apart.
func severalInstances(name, first, second string) string {
	if first == second {
		return "the stub for " + name + " names more than one instance, whose type arguments have one name: give one of the types another name"
	}
	return "the stub for " + name + " names more than one instance: give each a stub of its own, named " + quote(first) + " and " + quote(second)
}

// stubbed runs a stub in place of a call. held supplies the receiver
// when it was already evaluated, as in interface dispatch.
func (l *lowerer) stubbed(call *ast.CallExpr, fn *types.Func, node ast.Node, held string) {
	name := l.calleeName(fn)
	sig, want := l.checkStub(call, fn, node)
	if sig == nil {
		return
	}
	if slices.Contains(l.stubbing, name) {
		l.refuse(call.Pos(), "the stub for %s reaches %s again, and a scenario check does not read a stub that reaches itself", name, name)
		return
	}
	args, ok := l.passing(call, want)
	if !ok {
		return
	}
	// A function the stub is given is followed from the argument that names
	// it, which one of another call's results does not have.
	if inner := args.inner; inner != nil {
		for v := range want.Params().Variables() {
			if _, callback := v.Type().Underlying().(*types.Signature); callback {
				l.refuse(call.Pos(), "the stub for %s is given a function among the results of %s, which a scenario check does not follow into a stub yet: give the results names first, and pass those", name, types.ExprString(inner.Fun))
				return
			}
		}
	}
	// Where the stub uses a parameter only to reach what it points at, that
	// parameter is another name for the place whose address the call takes, as
	// one of a function of the package is (see receiverAt).
	target := inlineTarget{name: "stub " + name, node: node, sig: sig}
	offset := sig.Params().Len() - want.Params().Len()
	placed := map[*types.Var]place{}
	share := func(i int, e ast.Expr) bool {
		if l.deferring != nil && l.deferring.call == call {
			return false // e may name another place than it did at the defer
		}
		p, ok := l.stubPlace(sig.Params().At(i), node, e)
		if ok {
			if target.aliases == nil {
				target.aliases = map[*types.Var]place{}
			}
			target.aliases[sig.Params().At(i)] = p
		}
		return ok
	}
	if want.Recv() != nil && held == "" {
		if fun, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr); ok && l.takesAddress(fun) && share(0, fun.X) {
			held = `""`
		} else if held, ok = l.callReceiver(call, nil); !ok {
			return
		}
	}
	if args.inner == nil {
		for i, arg := range call.Args {
			if e := l.addressed(arg); e != nil && share(offset+i, e) {
				placed[want.Params().At(i)] = target.aliases[sig.Params().At(offset+i)]
			}
		}
	}
	passed := args.fixedValues(l, held, placed)
	// Bind after reading all arguments. A method stub takes the receiver first.
	for i, arg := range call.Args {
		if _, callback := want.Params().At(i).Type().Underlying().(*types.Signature); callback {
			defer l.bindCallback(sig.Params().At(offset+i), arg, true)()
		}
	}
	l.stubbing = append(l.stubbing, name)
	defer l.atHome()()
	// A stub is the scenario's own code, also where a followed body calls
	// it. What it samples counts as a sample there (see checkOrigins).
	defer func(depth int) { l.treeDepth = depth }(l.treeDepth)
	l.treeDepth = 0
	l.enterCall(call, target, passed)
	l.stubbing = l.stubbing[:len(l.stubbing)-1]
}

// atHome reads what follows in the scenario's package. A stub is written
// there, also one that stands in for a call in a followed body, whose
// arguments are read before it in the types of that body.
func (l *lowerer) atHome() func() {
	if l.info.base == l.home.Info {
		return func() {}
	}
	return l.useTypes(typeView{base: l.home.Info})
}

// checkStub resolves both sides of the replacement. The stub takes the
// receiver as its first parameter and returns exactly what fn returns.
func (l *lowerer) checkStub(call *ast.CallExpr, fn *types.Func, node ast.Node) (sig, want *types.Signature) {
	name := l.calleeName(fn)
	if f, ok := node.(*ast.FuncDecl); ok && f.Recv != nil {
		l.refuse(call.Pos(), "the stub for %s is a method, and a stub is a function: write a function that calls it", name)
		return nil, nil
	}
	restore := l.atHome()
	_, sig, body := l.signature(node)
	restore()
	if body == nil || sig == nil {
		l.refuse(call.Pos(), "the stub for %s is no function the check can read", name)
		return nil, nil
	}
	want = l.stubSig(call, fn)
	if want.Variadic() {
		l.refuse(call.Pos(), "%s takes a variable number of arguments, which a stub cannot stand in for: call it from a function of the package with fixed parameters, and give that function a stub", name)
		return nil, nil
	}
	params := taken(want)
	if sig.Variadic() || !types.Identical(sig.Params(), params) || !types.Identical(sig.Results(), want.Results()) {
		var spelled []string
		for p := range params.Variables() {
			spelled = append(spelled, types.TypeString(p.Type(), l.nameable))
		}
		l.refuse(call.Pos(), "the stub for %s must take (%s) and return what %s returns", name, strings.Join(spelled, ", "), name)
		return nil, nil
	}
	return sig, want
}

// takesAddress reports a method call written on a value of which Go takes the
// address for a pointer receiver, where the value itself has the method.
func (l *lowerer) takesAddress(fun *ast.SelectorExpr) bool {
	sel := l.selection(fun)
	if sel == nil || sel.Kind() != types.MethodVal || len(sel.Index()) != 1 {
		return false
	}
	if _, wants := receiverOf(sel.Obj().Type().(*types.Signature).Recv()); !wants {
		return false
	}
	_, pointer := l.info.TypeOf(fun.X).Underlying().(*types.Pointer)
	return !pointer
}

// stubPlace gives the place of e, whose address a call takes, where a stub can
// use param as another name for it.
func (l *lowerer) stubPlace(param *types.Var, node ast.Node, e ast.Expr) (place, bool) {
	x := ast.Unparen(e)
	if len(l.guards) > 0 || !l.placeable(x) {
		return place{}, false
	}
	restore := l.atHome()
	ok := l.aliasable(param, frameBody(node), map[*types.Var]bool{})
	restore()
	if !ok {
		return place{}, false
	}
	if p, ok := l.aliasOf(x); ok {
		return p, true
	}
	return l.frozen(x)
}

// placeable reports a value whose address can name its place: a field, an
// element of a slice, or a local variable that has no object of its own.
func (l *lowerer) placeable(x ast.Expr) bool {
	if l.callIn([]ast.Expr{x}) != nil {
		return false
	}
	id, ok := x.(*ast.Ident)
	if !ok {
		return l.aliasTarget(x)
	}
	v, ok := l.info.use(id).(*types.Var)
	return ok && !l.escapes(v) && v.Pkg() != nil && v.Parent() != v.Pkg().Scope()
}

// advice says how to get past a call the check refuses: a stub, where one can
// stand in for the call, and otherwise one for a function around it.
func (l *lowerer) advice(call *ast.CallExpr, fn *types.Func) string {
	sig := l.calledSig(call, fn)
	if sig.Variadic() {
		return "call it from a function of the package with fixed parameters, and give that function a stub"
	}
	around := "call it from a function of the package, and give that function a stub"
	want := l.stubSig(call, fn)
	for _, tuple := range []*types.Tuple{taken(want), want.Results()} {
		for v := range tuple.Variables() {
			if !l.spelled(v.Type()) {
				return around
			}
		}
	}
	if fun, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr); ok {
		if sel := l.selection(fun); sel != nil && sel.Kind() == types.MethodVal {
			_, wants := receiverOf(sel.Obj().Type().(*types.Signature).Recv())
			_, pointer := l.info.TypeOf(fun.X).Underlying().(*types.Pointer)
			if wants && !pointer && !types.IsInterface(l.info.TypeOf(fun.X)) && (len(sel.Index()) != 1 || !l.placeable(ast.Unparen(fun.X))) {
				if id, ok := ast.Unparen(fun.X).(*ast.Ident); !ok || len(sel.Index()) != 1 || !l.ownsObject(id) {
					return around
				}
			}
		}
	}
	return "add a stub for it, " + quote(l.calleeName(fn)) + ", to the scenario's Stubs"
}

// ownsObject reports a variable that lives in an object of its own.
func (l *lowerer) ownsObject(id *ast.Ident) bool {
	v, ok := l.info.use(id).(*types.Var)
	return ok && l.escapes(v)
}

// spelled reports a type a test of the package can write, which one that names
// a type another package does not export is not.
func (l *lowerer) spelled(t types.Type) bool {
	ok := true
	seen := map[types.Type]bool{}
	var walk func(t types.Type)
	walk = func(t types.Type) {
		t = types.Unalias(t)
		if seen[t] {
			return
		}
		seen[t] = true
		switch t := t.(type) {
		case *types.Named:
			obj := t.Obj()
			ok = ok && (obj.Exported() || obj.Pkg() == nil || obj.Pkg() == l.home.Pkg)
			for arg := range t.TypeArgs().Types() {
				walk(arg)
			}
		case *types.Pointer:
			walk(t.Elem())
		case *types.Slice:
			walk(t.Elem())
		case *types.Array:
			walk(t.Elem())
		case *types.Chan:
			walk(t.Elem())
		case *types.Map:
			walk(t.Key())
			walk(t.Elem())
		case *types.Signature:
			for v := range t.Params().Variables() {
				walk(v.Type())
			}
			for v := range t.Results().Variables() {
				walk(v.Type())
			}
		}
	}
	walk(t)
	return ok
}

// stubSig is the signature a stub for fn must have at this call: a generic
// function's with the call's type arguments put in.
func (l *lowerer) stubSig(call *ast.CallExpr, fn *types.Func) *types.Signature {
	if fn.Signature().TypeParams().Len() > 0 {
		return l.calledSig(call, fn)
	}
	return fn.Signature()
}

// seam gives a call through a variable of another package that holds a
// function, where a stub stands in for that variable, as a function of the
// variable's name and type: files.OpenFile for
// var OpenFile = func(...) in package files. It gives nil for any
// other call.
func (l *lowerer) seam(call *ast.CallExpr) *types.Func {
	fun, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return nil
	}
	v, ok := l.info.use(fun.Sel).(*types.Var)
	if !ok {
		return nil
	}
	return l.seamOf(v)
}

// variableFunc gives an imported function variable the identity used by
// both stub name validation and calls. A stored method is already bound.
func variableFunc(v *types.Var) *types.Func {
	sig := callableSig(v.Type())
	if sig == nil {
		return nil
	}
	if sig.Recv() != nil {
		sig = types.NewSignatureType(nil, nil, nil, sig.Params(), sig.Results(), sig.Variadic())
	}
	return types.NewFunc(v.Pos(), v.Pkg(), v.Name(), sig)
}

// seamOf gives the function a stub for v stands in for, where v is a
// package variable of another package that holds a function and the
// scenario stubs it, as seam does for a call of it, or nil.
func (l *lowerer) seamOf(v *types.Var) *types.Func {
	if len(l.stubs) == 0 || v.Pkg() == nil || v.Pkg() == l.home.Pkg || v.Parent() != v.Pkg().Scope() {
		return nil
	}
	if fn, ok := l.seams[v]; ok {
		return fn
	}
	fn := variableFunc(v)
	if fn == nil || l.stubFor(fn) == nil {
		return nil
	}
	if l.seams == nil {
		l.seams = map[*types.Var]*types.Func{}
	}
	l.seams[v] = fn
	return fn
}
