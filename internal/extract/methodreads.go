package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strconv"
	"strings"

	"go.kenn.io/go2tla/internal/process"
	"go.kenn.io/go2tla/internal/tla"
)

// A library given a value of a type of the module where it takes an
// interface with methods may call those methods, as sort.Sort calls Swap
// and errors.Is may call Error. The policy does not run them, so each one
// must only read: a method that stores into a variable of a package, or
// through a pointer, or calls what the check cannot follow, would change
// what the scenario holds where the model sees no change.

// methodsWrite says why fn, a function of a library outside the module,
// given e at index, may change what the check holds through a method of
// e's type it may call, or "".
func (l *lowerer) methodsWrite(call *ast.CallExpr, fn *types.Func, e ast.Expr, index int) string {
	if fn == nil || fn.Pkg() == nil || l.inModule(fn.Pkg().Path()) {
		return ""
	}
	pt := paramType(l.calledSig(call, fn), index)
	if pt == nil {
		return ""
	}
	iface, ok := pt.Underlying().(*types.Interface)
	if !ok {
		return ""
	}
	t := l.info.TypeOf(e)
	if t == nil || types.IsInterface(t) || l.info.value(e).IsNil() {
		return ""
	}
	// A library that keeps the value calls its methods later, as slog.New
	// calls a handler's Handle. They must only read too, but may pass the
	// call on to an interface the value holds, as a handler wraps a
	// handler, where every type of the package that implements it reads.
	kept := l.keeps(fn, e, index)
	if kept {
		if quietKeepers[fn.Pkg().Path()] {
			return ""
		}
	} else if w := ruleFor(writerKey(fn)); index == 0 && w.fill == fillFromReader {
		// A writer that reads from a reader of the package refuses it
		// already, with what it does instead (see readFrom).
		base := t
		if p, ok := t.Underlying().(*types.Pointer); ok {
			base = p.Elem()
		}
		named, isNamed := types.Unalias(base).(*types.Named)
		if m, read := lookup(t, l.pkg.Pkg, "Read").(*types.Func); isNamed && named.Obj().Pkg() == l.pkg.Pkg || read && m.Pkg() == l.pkg.Pkg {
			return ""
		}
	}
	proof := methodReader{l: l, forwarding: kept}
	m, method, why, optional := proof.check(t, iface)
	if why == "" {
		return ""
	}
	what := "a " + types.TypeString(t, l.qualify) + ", whose " + m + " "
	if method == nil {
		return what + why
	}
	description := l.calleeName(fn) + " may call"
	if optional {
		description += ", as a library calls " + m + " on a value that has it"
	} else {
		description += " as " + types.TypeString(pt, l.qualify)
	}
	return what + description + ", and " + l.calleeName(method) + " " + why + ", which the check does not follow"
}

// A library that retains a value may forward calls to interfaces it
// holds. Keep that permission and the recursion guard local to the proof.
type methodReader struct {
	l          *lowerer
	b          *body // set while reading a concrete method
	forwarding bool
	seen       map[string]bool
	depth      int
}

// At the root, required and optional methods are independent proofs.
// Nested calls share the enclosing proof's cycle guard and depth limit.
func (r methodReader) check(t types.Type, iface *types.Interface) (name string, method *types.Func, why string, optional bool) {
	root := r.seen == nil
	if root {
		r.seen = map[string]bool{}
	}
	if m, fn, why := r.requiredMethods(t, iface); why != "" {
		return m, fn, why, false
	}
	if root {
		clear(r.seen)
	}
	m, fn, why := r.optionalMethods(t, map[types.Type]bool{})
	return m, fn, why, true
}

// quietKeepers are the packages whose later calls of a value they keep
// the model already takes to do nothing: a log/slog call writes nothing
// more, and neither does a call of the OpenTelemetry SDK, so the
// handlers and processors they keep never run in the model, and are not
// judged.
var quietKeepers = map[string]bool{
	"log/slog":                            true,
	"go.opentelemetry.io/otel/sdk/log":    true,
	"go.opentelemetry.io/otel/sdk/trace":  true,
	"go.opentelemetry.io/otel/sdk/metric": true,
}

// optionalMethodNames lists methods a library calls on a value it is given
// where the value has one, whatever its parameter's type: io.WriteString
// calls WriteString, the fmt functions String, Error, Format and
// GoString, encoding/json MarshalJSON and MarshalText, and errors.Is and
// errors.As an error's own Is and As, and Unwrap as they walk its chain,
// io.Copy WriteTo on its source and ReadFrom on its destination, and
// database/sql Value on a driver.Valuer it is given as an argument.
var optionalMethodNames = []string{"WriteString", "String", "Error", "Format", "GoString", "MarshalJSON", "MarshalText", "MarshalJSONTo", "AppendText", "IsZero", "Is", "As", "Unwrap", "WriteTo", "ReadFrom", "Value"}

// Methods are declared on named types or promoted from embedded fields.
// Skip the optional lookups for plain data, including elements of containers.
func mayHaveMethods(t types.Type) bool {
	t = types.Unalias(t)
	if ptr, ok := t.(*types.Pointer); ok {
		t = types.Unalias(ptr.Elem())
	}
	if n, ok := t.(*types.Named); ok && n.NumMethods() != 0 {
		return true
	}
	switch u := t.Underlying().(type) {
	case *types.Interface:
		return true
	case *types.Struct:
		for f := range u.Fields() {
			if f.Embedded() {
				return true
			}
		}
	}
	return false
}

// Libraries such as encoding/json and fmt can call optional methods
// on the value and on its fields and elements. Only a pointer passed
// as such makes its pointer methods available.
func (r methodReader) optionalMethods(t types.Type, visited map[types.Type]bool) (string, *types.Func, string) {
	if visited[t] {
		return "", nil, ""
	}
	visited[t] = true
	if mayHaveMethods(t) {
		_, isPointer := t.Underlying().(*types.Pointer)
		for _, name := range optionalMethodNames {
			obj, _, _ := types.LookupFieldOrMethod(t, isPointer, nil, name)
			method, ok := obj.(*types.Func)
			if !ok {
				continue
			}
			if m, f, why := r.checkMethod(method); why != "" {
				return m, f, why
			}
		}
	}
	// A library can inspect a channel itself without receiving its contents.
	if _, channel := t.Underlying().(*types.Chan); channel {
		return "", nil, ""
	}
	var name, why string
	var fn *types.Func
	anyComponent(t.Underlying(), nil, func(part types.Type) bool {
		if types.IsInterface(part) {
			return false
		}
		name, fn, why = r.optionalMethods(part, visited)
		return why != ""
	})
	return name, fn, why
}

// requiredMethods says how a method iface names, on a value of type t, may
// change what the check holds: the method's name, the method where it has
// one of the module, and why; or "" for why where each only reads. Each
// method is judged where it is declared, so a struct of no name that gets
// a method of the module from a field is judged as well.
func (r methodReader) requiredMethods(t types.Type, iface *types.Interface) (string, *types.Func, string) {
	for m := range iface.Methods() {
		method, ok := lookup(t, m.Pkg(), m.Name()).(*types.Func)
		if !ok {
			return m.Name(), nil, "the check cannot find"
		}
		if name, f, why := r.checkMethod(method); why != "" {
			return name, f, why
		}
	}
	return "", nil, ""
}

// methodSource distinguishes dispatch through an interface from a
// concrete method declared in the module. A promoted method belongs to
// its declaring receiver, regardless of the type that embeds it.
func (s *moduleSource) methodSource(m *types.Func) (iface types.Type, local bool) {
	if recv := m.Signature().Recv(); recv != nil && types.IsInterface(recv.Type()) {
		return recv.Type(), false
	}
	return nil, m.Pkg() != nil && s.within(m.Pkg().Path())
}

// checkMethod judges one method a library may call on a value: one of an
// interface the value embeds runs whatever the interface holds, one of a
// library is the policy's, and one of the module must only read.
func (r methodReader) checkMethod(method *types.Func) (string, *types.Func, string) {
	l := r.l
	iface, local := l.module().methodSource(method)
	if iface != nil {
		if r.forwarding {
			if why := r.implementersRead(iface); why != "" {
				return method.Name(), nil, "it gets from an interface it holds, which " + why
			}
			return "", nil, ""
		}
		return method.Name(), nil, "it gets from an interface it holds, which may hold anything, and the check does not follow"
	}
	if !local {
		return "", nil, ""
	}
	if why := r.onlyReads(method); why != "" {
		return method.Name(), method, why
	}
	return "", nil, ""
}

// onlyReads says how fn may change what the check holds, or "" where it
// only reads, judged on its body with the types of its package:
//
//   - it stores only into places reached from a variable of its own, a
//     parameter, the receiver, a result or a local, through no pointer,
//     slice, map or embedded pointer;
//   - it appends, or gives to an append function such as
//     strconv.AppendInt, only a slice it makes there: nil, a literal or
//     make, grown in place;
//   - it calls a library's method only where the method is known to
//     read, or on a value it makes there that holds only what it made, or
//     one a library makes of values, given only values or slices it made;
//   - it does not receive, send, select, start a goroutine, make a
//     function literal, or range over a channel or a function;
//   - it calls only conversions, built-ins that change nothing, functions
//     of libraries outside the module that are no listed writer, given no
//     interface or func, and a value of the module only where each method
//     the library may call on it reads in turn, and functions of the
//     module that only read in turn, up to six calls deep.
//
// Recursive calls share the verdict of the body already being checked.
func (r methodReader) onlyReads(fn *types.Func) string {
	l := r.l
	fn = fn.Origin()
	sig := fn.Signature()
	if recv := sig.Recv(); recv != nil && types.IsInterface(recv.Type()) {
		// A context's methods read, as the policy takes them everywhere.
		if isContext(recv.Type()) {
			return ""
		}
		if r.forwarding {
			if fn.Pkg() != nil && !l.inModule(fn.Pkg().Path()) {
				if why := l.libraryWrites(fn); why != "" {
					return why
				}
			}
			if why := r.implementersRead(recv.Type()); why != "" {
				return "calls " + fn.Name() + " on an interface, which " + why
			}
			return ""
		}
		return "calls " + fn.Name() + " on an interface, which may hold anything"
	}
	if fn.Pkg() == nil {
		return ""
	}
	if !l.inModule(fn.Pkg().Path()) {
		return l.libraryWrites(fn)
	}
	if sig.TypeParams().Len() > 0 || sig.RecvTypeParams().Len() > 0 {
		return "is generic, which the check does not read here"
	}
	key := fn.FullName()
	if r.seen[key] {
		return ""
	}
	if r.depth > 6 {
		return "calls more than six functions deep"
	}
	r.seen[key] = true
	b, why := l.bodyOf(fn)
	if b == nil {
		return why
	}
	r.depth++
	r.b = b
	return r.walk()
}

// libraryWrites says how a function of a library outside the module may
// write, as the policy reads such calls: a listed writer into what it is
// given or is called on, or a sync or sync/atomic operation; or "".
func (l *lowerer) libraryWrites(fn *types.Func) string {
	switch fn.Pkg().Path() {
	case "sync", "sync/atomic":
		return "calls " + l.calleeName(fn)
	}
	w := ruleFor(writerKey(fn))
	for i := -1; i < fn.Signature().Params().Len(); i++ {
		if w.at(i) {
			return "calls " + l.calleeName(fn) + ", which writes into what it is given"
		}
	}
	return ""
}

func (r *methodReader) at(n ast.Node) string {
	return " at " + sourceLine(r.b.fset, n)
}

func (r *methodReader) walk() string {
	for n := range ast.Preorder(r.b.decl.Body) {
		switch x := n.(type) {
		case *ast.AssignStmt, *ast.IncDecStmt:
			if a, ok := n.(*ast.AssignStmt); ok && a.Tok == token.DEFINE {
				continue
			}
			for _, lhs := range process.Targets(n) {
				if !r.own(lhs) {
					return "stores into " + types.ExprString(lhs) + r.at(n)
				}
			}
		case *ast.UnaryExpr:
			if x.Op == token.ARROW {
				return "receives from a channel" + r.at(x)
			}
		case *ast.SendStmt:
			return "sends on a channel" + r.at(x)
		case *ast.GoStmt:
			return "starts a goroutine" + r.at(x)
		case *ast.SelectStmt:
			return "selects" + r.at(x)
		case *ast.FuncLit:
			return "makes a function literal" + r.at(x)
		case *ast.RangeStmt:
			if x.Tok == token.ASSIGN {
				// Report the value before the key if both are writes.
				for _, e := range slices.Backward(process.Targets(x)) {
					if !r.own(e) {
						return "stores into " + types.ExprString(e) + r.at(x)
					}
				}
			}
			switch r.b.info.TypeOf(x.X).Underlying().(type) {
			case *types.Chan:
				return "receives from a channel" + r.at(x)
			case *types.Signature:
				return "ranges over a function" + r.at(x)
			}
		case *ast.CallExpr:
			if why := r.call(x); why != "" {
				return why
			}
		}
	}
	return ""
}

// own reports a place the function owns: one reached from a variable of
// its own, through no pointer, slice, map or embedded pointer. A variable
// of a package is no variable of its own.
func (r *methodReader) own(e ast.Expr) bool {
	if isBlank(ast.Unparen(e)) {
		return true
	}
	// The place's variable, and the steps through a pointer, a slice, a
	// map or an embedded pointer to it, as the write test counts them.
	v, steps := r.b.placeSteps(e)
	return steps == 0 && r.b.local(v)
}

// fresh reports a slice append or a reader may write into without
// reaching what another holds: nil, a literal, make, a conversion of one,
// or a local the method only ever sets to one of those or to an append to
// itself, and whose address it never takes. For a receiver, deep also
// checks the contents of literals for references to shared storage.
func (r *methodReader) fresh(e ast.Expr, deep bool) bool {
	e = ast.Unparen(e)
	if !deep && r.b.info.value(e).IsNil() {
		return true
	}
	if x, ok := e.(*ast.Ident); ok {
		return r.freshLocal(x, deep)
	}
	return r.freshExpr(e, deep)
}

// freshExpr reports an expression that makes a slice: nil, a literal,
// make, or a conversion of one. A name is not one.
// Where deep is set, a literal is new only where
// each element it holds is a value of no reference, nil, or new in turn:
// http.Request{Header: w.h} holds the map w.h does, which a method called
// on it may write. A slice literal's array is new either way.
func (r *methodReader) freshExpr(e ast.Expr, deep bool) bool {
	e = ast.Unparen(e)
	if r.b.info.value(e).IsNil() {
		return true
	}
	switch x := e.(type) {
	case *ast.CompositeLit:
		if !deep {
			return true
		}
		for _, elt := range x.Elts {
			if kv, isKV := elt.(*ast.KeyValueExpr); isKV {
				elt = kv.Value
			}
			if !valueOnly(r.b.info.TypeOf(elt)) && !r.freshExpr(elt, true) {
				return false
			}
		}
		return true
	case *ast.CallExpr:
		if r.b.info.value(x.Fun).IsType() && len(x.Args) == 1 {
			// A conversion of a string, as []byte("prefix"), makes a new
			// array.
			if isString(r.b.info.TypeOf(x.Args[0])) {
				return true
			}
			return r.freshExpr(x.Args[0], deep)
		}
		return builtinName(r.b.info.base, x.Fun) == "make"
	}
	return false
}

// For xs..., the library sees each element, not the slice itself.
func argumentType(call *ast.CallExpr, i int, t types.Type) (types.Type, bool) {
	if call.Ellipsis.IsValid() && i == len(call.Args)-1 {
		if s, ok := t.Underlying().(*types.Slice); ok {
			return s.Elem(), true
		}
	}
	return t, false
}

// valuesGiven checks what a library call can retain. On a receiver the
// method made, nil and freshly allocated slices are safe too.
func (r *methodReader) valuesGiven(c *ast.CallExpr, allowFresh bool) bool {
	for i, arg := range c.Args {
		t, _ := argumentType(c, i, r.b.info.TypeOf(arg))
		if !valueOnly(t) && !(allowFresh && r.fresh(arg, false)) {
			return false
		}
	}
	return true
}

// madeOfValues reports a call of a library given only values that hold no
// reference, as strings.NewReplacer(args...) of a []string: what it gives
// back cannot hold what the caller holds.
func (r *methodReader) madeOfValues(e ast.Expr) bool {
	c, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok || r.b.info.value(c.Fun).IsType() {
		return false
	}
	fn, _ := packageObject(r.b.info.base, unindexed(c.Fun)).(*types.Func)
	if fn == nil || fn.Pkg() == nil || r.l.inModule(fn.Pkg().Path()) {
		return false
	}
	return r.valuesGiven(c, false)
}

// harmlessBuiltins change nothing they are given.
var harmlessBuiltins = map[string]bool{"len": true, "cap": true, "append": true, "make": true, "new": true, "min": true, "max": true, "complex": true, "real": true, "imag": true}

// call says how a call in the body may change what the check holds, or
// "".
func (r *methodReader) call(c *ast.CallExpr) string {
	fun := unindexed(c.Fun)
	if r.b.info.value(fun).IsType() {
		return "" // a conversion
	}
	target, _ := callTarget(r.b.info.base, c.Fun)
	if obj, ok := target.(*types.Builtin); ok {
		// append writes into the array of what it is given where it has
		// room, which may be shared.
		if obj.Name() == "append" && len(c.Args) > 0 && !r.fresh(c.Args[0], false) {
			return "appends to " + types.ExprString(c.Args[0]) + ", whose array may be shared" + r.at(c)
		}
		if harmlessBuiltins[obj.Name()] {
			return ""
		}
		return "calls " + obj.Name() + r.at(c)
	}
	callee, _ := target.(*types.Func)
	if callee == nil {
		return "calls " + types.ExprString(fun) + ", a function value" + r.at(c)
	}
	library := callee.Pkg() == nil || !r.l.inModule(callee.Pkg().Path())
	// A kept value may pass a call on to an interface it holds: the types
	// of the package that may take the call are judged where the
	// interface is, and those that may take each interface it passes
	// along with it are judged here (see implementersRead).
	recv := callee.Signature().Recv()
	passesOn := r.forwarding && recv != nil && types.IsInterface(recv.Type()) && !isContext(recv.Type())
	if library || passesOn {
		if why := r.given(callee, c, passesOn); why != "" {
			return why
		}
	}
	// A library method may write what it is called on, as http.Header.Set
	// writes the map a field holds, unless it is known to read, writes
	// only a copy, or is a handle's whose state the model does not follow.
	if sel, isSel := fun.(*ast.SelectorExpr); isSel && library && recv != nil && !types.IsInterface(recv.Type()) {
		if !libraryMethodReads(callee, r.b.info.TypeOf(sel.X), sel.X) && !opaqueHandle(recv.Type()) && !((r.fresh(sel.X, true) || r.madeOfValues(sel.X)) && r.valuesGiven(c, true)) {
			return "calls " + r.l.calleeName(callee) + " on " + types.ExprString(sel.X) + ", which it may write" + r.at(c)
		}
	}
	why := r.onlyReads(callee)
	if why == "" {
		return ""
	}
	if library {
		return why + r.at(c)
	}
	return "calls " + r.l.calleeName(callee) + r.at(c) + ", which " + why
}

// given says how what a library is given may change what the check
// holds: an interface or a func, which it may call, or a value of the
// module whose methods it may call as an interface, unless they read.
func (r *methodReader) given(callee *types.Func, c *ast.CallExpr, passesOn bool) string {
	// A library that keeps what it is given, and whose later calls the
	// model takes to do nothing, is left alone, as at a call the scenario
	// makes (see quietKeepers).
	if callee.Pkg() != nil && quietKeepers[callee.Pkg().Path()] && r.l.retains(callee) {
		return ""
	}
	sig := callableSig(r.b.info.TypeOf(c.Fun))
	w := ruleFor(writerKey(callee))
	for i, arg := range c.Args {
		t := r.b.info.TypeOf(arg)
		if t == nil || r.b.info.value(arg).IsNil() {
			continue
		}
		// What another call returns, passed on whole, and the elements of
		// a slice passed as xs..., are what the library is given.
		tuple, _ := t.(*types.Tuple)
		t, spread := argumentType(c, i, t)
		// A result passed on whole is never a slice made by this method.
		// Only a direct argument can be a private destination for a write.
		indirect := tuple.Len() > 0 || spread
		if !indirect && r.l.sliceWriter(callee, t, i) && !r.fresh(arg, false) {
			return "gives " + types.ExprString(arg) + " to " + r.l.calleeName(callee) + ", which may write into it, as what it gives back may share it" + r.at(c)
		}
		for k := range max(1, tuple.Len()) {
			value := t
			if tuple.Len() > 0 {
				value = tuple.At(k).Type()
			}
			describe := func() string {
				if indirect {
					return "gives what " + types.ExprString(arg) + " holds"
				}
				return "gives " + types.ExprString(arg)
			}
			if w.fillsInto(callee, value, i+k) && (indirect || !r.fresh(arg, false)) {
				return describe() + " to " + r.l.calleeName(callee) + ", which fills it" + r.at(c)
			}
			if isContext(value) {
				continue
			}
			switch value.Underlying().(type) {
			case *types.Interface:
				// Forwarding is safe only when every possible implementation reads.
				why := "may hold anything"
				if passesOn {
					why = r.implementersRead(value)
					if why == "" {
						continue
					}
				}
				return describe() + ", an interface that " + why + ", to " + r.l.calleeName(callee) + r.at(c)
			case *types.Signature:
				return describe() + ", a func, to " + r.l.calleeName(callee) + r.at(c)
			}
			if sig != nil && (!spread || sig.Variadic()) {
				if why := r.judgeGiven(callee, c, arg, value, paramType(sig, i+k)); why != "" {
					return why
				}
			}
		}
	}
	return ""
}

// judgedAtRun reports an interface that a check which follows library source
// judges by the value it holds where the call runs. The type of an any says
// nothing about what the call can reach through it (see judgeRuns).
func (l *lowerer) judgedAtRun(call *ast.CallExpr, fn *types.Func, index int) bool {
	if l.plan == nil || fn.Pkg() == nil || l.inModule(fn.Pkg().Path()) || ruleFor(writerKey(fn)).kind != unlisted {
		return false
	}
	e := call.Args[index]
	t := l.info.TypeOf(e)
	held, expanded := argumentType(call, index, t)
	pt := paramType(l.calledSig(call, fn), index)
	return !expanded && !l.info.value(e).IsNil() && types.IsInterface(held) && pt != nil && types.IsInterface(pt) && !fills(fn, t, index) && !scansInto(fn, index) && !l.keeps(fn, e, index)
}

// guardMethods ends the check where a library outside the module is given
// an interface that holds a value whose methods, which the library may
// call, do not only read. The type the interface holds is known only as
// the model runs, so the check stops there with the type, the method and
// what to do. A slice of interfaces spread into the call, as the arguments
// of a query are, is judged by each element it has where the call runs.
func (l *lowerer) guardMethods(call *ast.CallExpr, fn *types.Func, w libraryRule) {
	if fn == nil || fn.Pkg() == nil || l.inModule(fn.Pkg().Path()) {
		return
	}
	sig := l.calledSig(call, fn)
	for i, e := range call.Args {
		if i == 0 && w.fill == fillFromReader {
			continue // readFrom guards the reader
		}
		tv := l.info.value(e)
		if tv.IsNil() || tv.Type == nil {
			continue
		}
		held, expanded := argumentType(call, i, tv.Type)
		if !types.IsInterface(held) {
			continue
		}
		pt := paramType(sig, i)
		if pt == nil || !types.IsInterface(pt) {
			continue
		}
		// What a library keeps is judged as at a value given as itself,
		// unless the library's later calls do nothing in the model.
		kept := l.keeps(fn, e, i)
		if kept && quietKeepers[fn.Pkg().Path()] {
			continue
		}
		runs := l.libraryRuns(call, fn, pt, held, kept)
		value, at := l.readOnce(e), "at "+l.position(call.Pos()).String()+", "+types.ExprString(e)
		if !expanded {
			says := runs + "(" + value + ")"
			l.check(says+" # \"\"", "GoHalt(s, "+quote(at+" holds ")+" \\o "+says+")")
			continue
		}
		// The library is given each element the slice has where the call
		// runs, whatever put it there. The first that writes is named.
		given := "LET given == " + elementsOf(value) + " IN "
		writes := runs + "(given[k]) # \"\""
		l.check("("+given+"\\E k \\in DOMAIN given : "+writes+")",
			"("+given+"LET first == CHOOSE k \\in DOMAIN given : "+writes+" /\\ \\A j \\in 1..(k - 1) : "+runs+"(given[j]) = \"\""+
				" IN GoHalt(s, "+quote(at+"[")+" \\o ToString(first - 1) \\o "+quote("] holds ")+" \\o "+runs+"(given[first])))")
	}
}

// readOnce reads an operand that the policy reads again for what it makes
// (see makeArgs). One that makes something, as a literal does, is kept in a
// slot both read, so the call makes it once, as Go does.
func (l *lowerer) readOnce(e ast.Expr) string {
	value := l.expr(e)
	if _, saved := l.temps[e]; saved || !makes(l, e) {
		return value
	}
	zero := l.zero(l.info.TypeOf(e))
	key := l.temporary("given", zero)
	l.emit(e.Pos(), tla.Transition(l.next(), write(key)+" = "+value))
	l.saveTemp(e, key)
	l.wipe = append(l.wipe, write(key)+" = "+zero)
	return read(key)
}

// libraryRun is a library call given an interface: the operator name gives
// what the check says where the interface holds a value with a method that
// does not only read, or that may keep what another package was given, and
// "" where it holds another.
type libraryRun struct {
	name, callee, remedy string
	// param is the parameter's type and held the operand's.
	param, held types.Type
	kept        bool
	// reaches is set where the check does not take the library to only read
	// what the value leads to.
	reaches bool
	// begins is set where the library runs the methods of what a method of the
	// value gives back too (see begun).
	begins bool
}

// libraryRuns gives the operator for the interface held that the call gives
// to the parameter pt of fn. Which types the program puts in an interface
// is known only once it is all read, so judgeRuns writes it then.
func (l *lowerer) libraryRuns(call *ast.CallExpr, fn *types.Func, pt, held types.Type, kept bool) string {
	run := libraryRun{callee: l.calleeName(fn), param: pt, held: held, kept: kept}
	_, run.begins = runsOnce[writerKey(fn)]
	run.reaches = l.plan != nil && ruleFor(writerKey(fn)).kind == unlisted
	run.remedy = "add a stub for it, " + quote(run.callee) + ", to the scenario's Stubs"
	if l.calledSig(call, fn).Variadic() {
		run.remedy = "call " + run.callee + " from a function of the package with fixed parameters and give that function a stub"
	}
	for _, r := range l.runs {
		if r.callee == run.callee && r.kept == kept && types.Identical(r.param, pt) && types.Identical(r.held, held) {
			return r.name
		}
	}
	run.name = "GoRuns" + strconv.Itoa(len(l.runs)+1)
	l.runs = append(l.runs, run)
	return run.name
}

// judgeRuns writes the operators libraryRuns named. Each judges every type
// the program puts in an interface, of whichever package, that the
// interface the library is given may hold.
func (l *lowerer) judgeRuns() {
	// A context keeps values of any type.
	shared := []string{quote(wrapSite), quote(joinSite), quote(wrapsSite)}
	for _, box := range l.p.boxes {
		if !box.library && l.reaches(box.typ, nil) != "" {
			shared = append(shared, quote(box.name))
		}
	}
	for _, run := range l.runs {
		iface := run.param.Underlying().(*types.Interface)
		var says []string
		if run.reaches {
			says = append(says, "GoTypeOf(x) \\in "+contextTypes+" /\\ \\E i \\in DOMAIN GoValueOf(x) : GoTypeOf(GoValueOf(x)[i].value) \\in {"+strings.Join(shared, ", ")+"} -> "+
				quote("a context with a value that reaches what the scenario shares. The check does not know what "+run.callee+" changes. "+strings.ToUpper(run.remedy[:1])+run.remedy[1:]))
		}
		for _, box := range l.p.boxes {
			if run.reaches && (box.name == wrapSite || box.name == joinSite || box.name == wrapsSite) {
				says = append(says, "GoTypeOf(x) = "+quote(box.name)+" -> "+quote("an error that wraps others, which may reach values the scenario shares. The check does not know what "+run.callee+" changes. "+strings.ToUpper(run.remedy[:1])+run.remedy[1:]))
				continue
			}
			if box.library || !types.AssignableTo(box.typ, run.held) || !types.Implements(box.typ, iface) {
				continue
			}
			if run.reaches && l.reaches(box.typ, nil) != "" {
				says = append(says, "GoTypeOf(x) = "+quote(box.name)+" -> "+quote("a value of type "+types.TypeString(box.typ, l.qualify)+", which reaches values the scenario shares. The check does not know what "+run.callee+" changes. Pass a copy, or "+run.remedy))
				continue
			}
			proof := methodReader{l: l, forwarding: run.kept}
			m, method, why, _ := proof.check(box.typ, iface)
			if why == "" && run.begins {
				if why := l.begun(box.typ, iface); why != "" {
					says = append(says, "GoTypeOf(x) = "+quote(box.name)+" -> "+quote("a value of type "+types.TypeString(box.typ, l.qualify)+"; "+why+". "+run.callee+" may run that, and the check does not. "+strings.ToUpper(run.remedy[:1])+run.remedy[1:]))
				}
			}
			if why == "" {
				continue
			}
			ran := "its " + m
			if method != nil {
				ran = l.calleeName(method)
			}
			says = append(says, "GoTypeOf(x) = "+quote(box.name)+" -> "+quote("a value of type "+types.TypeString(box.typ, l.qualify)+". "+run.callee+" may run "+ran+", which "+why+". The check does not run it there. Pass a value whose methods only read, or "+run.remedy))
		}
		other := `""`
		if says != nil {
			other = "CASE " + strings.Join(append(says, `OTHER -> ""`), " [] ")
		}
		kept := "a value another package of the module made, which may keep a pointer it was given. " + run.callee + " may run a method that writes through it, and the check does not know its type. Give the function that made it a stub, or " + run.remedy
		l.p.runs = append(l.p.runs, run.name+"(x) == IF "+keptTest+"(x) THEN "+quote(kept)+" ELSE "+other)
	}
}

// freshLocal reports a local of the body that holds only slices the body
// made: each value it is set to is fresh, or an append to itself, and the
// body never takes its address.
func (r *methodReader) freshLocal(id *ast.Ident, deep bool) bool {
	v, ok := r.b.info.use(id).(*types.Var)
	if !ok || v.IsField() || v.Pos() < r.b.decl.Body.Pos() || v.Pos() >= r.b.decl.Body.End() {
		return false
	}
	// A type switch can declare its variable without an explicit store.
	declared := false
	valid := r.b.explicitStores(v, func(bind process.Binding) bool {
		if !r.b.info.names(bind.Dst, v) {
			// A store into a field or element can bring in shared storage.
			if !deep || bind.Src == nil {
				return true
			}
			root, _ := r.b.placeSteps(bind.Dst)
			return root != v || bind.Result < 0 && (valueOnly(r.b.info.TypeOf(bind.Src)) || r.freshExpr(bind.Src, true))
		}
		if id, named := bind.Dst.(*ast.Ident); named && r.b.info.def(id) == v {
			declared = true
		}
		if bind.Result >= 0 {
			return false
		}
		if bind.Src == nil {
			return true
		}
		// A grower can reuse the same buffer, as in buf = append(buf, b).
		if call, ok := ast.Unparen(bind.Src).(*ast.CallExpr); ok && r.b.info.names(grown(r.b.info.base, call), v) {
			return true
		}
		return r.freshExpr(bind.Src, deep)
	})
	return valid && declared
}

// judgeGiven judges a value of type t given to a library where it takes
// pt: where pt is an interface, the methods it names and the optional
// methods of t must only read.
func (r *methodReader) judgeGiven(callee *types.Func, c *ast.CallExpr, arg ast.Expr, t, pt types.Type) string {
	if pt == nil {
		return ""
	}
	iface, ok := pt.Underlying().(*types.Interface)
	if !ok || types.IsInterface(t) {
		return ""
	}
	m, method, why, _ := r.check(t, iface)
	if why == "" {
		return ""
	}
	prefix := "gives " + types.ExprString(arg) + " to " + r.l.calleeName(callee) + r.at(c)
	if method == nil {
		return prefix + ", whose " + m + " " + why
	}
	return prefix + ", which may call " + r.l.calleeName(method) + ", which " + why
}

// implementersRead says how a value of the interface type t, called on by
// a value a library keeps, may change what the check holds, or "": each
// type of the module that implements it and the package can reach must only
// read, as a type of a library does under the policy. t may come from another package's view
// of the interface, so the package's own view of it is found by name.
func (r methodReader) implementersRead(t types.Type) string {
	l := r.l
	named, ok := types.Unalias(t).(*types.Named)
	if !ok || named.Obj().Pkg() == nil {
		return "may hold anything, and the check does not follow"
	}
	// The package's own view of the interface is found by its name, which
	// does not carry type arguments.
	if named.TypeArgs().Len() > 0 || named.TypeParams().Len() > 0 {
		return "is generic, which the check does not follow"
	}
	// An implementer judged already, as a wrapper that embeds the
	// interface it implements, is being read.
	key := "implementers of " + named.Obj().Pkg().Path() + "." + named.Obj().Name()
	if r.seen[key] {
		return ""
	}
	r.seen[key] = true
	pkg := importedFrom(l.pkg.Pkg, named.Obj().Pkg().Path())
	if pkg == nil {
		return "the check cannot find from the package, and does not follow"
	}
	tn, ok := pkg.Scope().Lookup(named.Obj().Name()).(*types.TypeName)
	if !ok {
		return "the check cannot find from the package, and does not follow"
	}
	iface, ok := tn.Type().Underlying().(*types.Interface)
	if !ok {
		return "may hold anything, and the check does not follow"
	}
	// The scenario itself is a candidate even without a go.mod.
	within := func(path string) bool { return path == l.pkg.Pkg.Path() || l.inModule(path) }
	r.depth = 0
	for pkg := range reachablePackages(within, l.pkg.Pkg) {
		for impl := range concreteTypes(pkg) {
			// A generic type may implement it once instantiated, which the
			// check does not read here.
			if impl.TypeParams().Len() > 0 {
				if implementsByName(impl, iface) {
					return "may hold a " + impl.Obj().Name() + " of some type, which is generic, and the check does not follow"
				}
				continue
			}
			for _, it := range []types.Type{impl, types.NewPointer(impl)} {
				if !types.Implements(it, iface) {
					continue
				}
				// Each implementer is judged on its own: its methods are not
				// calls made from the one that forwards.
				if m, method, why := r.requiredMethods(it, iface); why != "" {
					if method == nil {
						return "may hold a " + types.TypeString(it, l.qualify) + ", whose " + m + " " + why
					}
					return "may hold a " + types.TypeString(it, l.qualify) + ", and " + l.calleeName(method) + " " + why
				}
			}
		}
	}
	return ""
}

// implementsByName reports a generic type that has a method of each name
// iface names, which it may implement once instantiated.
func implementsByName(t *types.Named, iface *types.Interface) bool {
	ptr := types.NewPointer(t)
	for m := range iface.Methods() {
		f, ok := lookup(ptr, m.Pkg(), m.Name()).(*types.Func)
		if !ok {
			return false
		}
		// A method with another count of parameters or results cannot
		// match, whatever the type arguments.
		want, got := m.Signature(), f.Signature()
		if want.Params().Len() != got.Params().Len() || want.Results().Len() != got.Results().Len() || want.Variadic() != got.Variadic() {
			return false
		}
	}
	return true
}
