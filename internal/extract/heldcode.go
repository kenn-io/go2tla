package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strings"
)

// A slotHold is what an interface a call is given may hold: dyn, a
// concrete type that goes in, or nil where the test cannot bound it.
type slotHold struct {
	iface types.Type
	dyn   types.Type
	at    ast.Expr
	// carried is how far the value is from the root, or 0 where it holds
	// none of it.
	carried int
	// static is the interface the value has where the test cannot bound
	// it, as error for a call's result given as any, which its types
	// bound.
	static types.Type
}

// heldCode reports a call of a library, given what the test tracks, of
// type t, that runs no code of the module that
// writes it through an interface it is given: a func the interface
// holds, which the library may assert and call, or a method of a type of
// the module it holds, which the library may call as the interface's, or,
// for an any, as one of the interfaces a library asserts to (see
// assertedMethods). What each interface holds is bounded by what the
// function puts in it (see slots).
// A method the policy knows to read its receiver, as
// http.Request's UserAgent, calls nothing the receiver holds.
//
// The tracked value itself, where it is an interface, outside judges as
// given (see givenAsInterface); skip is it.
func (r *typedReader) heldCode(call *ast.CallExpr, sig *types.Signature, w libraryRule, skip ast.Expr, t types.Type) bool {
	var holds []slotHold
	if sel, ok := unindexed(call.Fun).(*ast.SelectorExpr); ok && w.kind != readsReceiver {
		if s := r.b.info.base.Selections[sel]; s != nil && s.Kind() == types.MethodVal {
			as := receiverType(s)
			if len(s.Index()) > 1 {
				// A promoted method gets the embedded value; the test does
				// not project the wrapper's literal onto it, so it judges
				// the whole wrapper.
				as = r.b.info.TypeOf(sel.X)
			}
			r.slots(sel.X, as, &holds, map[seenKey]bool{})
		}
	}
	for i, e := range call.Args {
		as := paramType(sig, i)
		if call.Ellipsis.IsValid() && i == len(call.Args)-1 && sig.Variadic() {
			as = sig.Params().At(sig.Params().Len() - 1).Type()
		}
		if e == skip && types.IsInterface(r.b.info.TypeOf(e)) {
			// What the tracked interface holds where the function puts it
			// there is judged; where it cannot tell, outside has judged it
			// as given.
			var own []slotHold
			r.slots(e, as, &own, map[seenKey]bool{})
			for _, h := range own {
				if h.dyn != nil {
					holds = append(holds, h)
				}
			}
			continue
		}
		r.slots(e, as, &holds, map[seenKey]bool{})
	}
	for _, h := range holds {
		if !r.judgeHeld(call, h, t) {
			return false
		}
	}
	return true
}

// slots adds what each interface e holds as a value of type as may hold:
// e itself, where as is an interface, an element or a field of a literal,
// what the function sets a local to, or what a conversion or an append
// is made of.
func (r *typedReader) slots(e ast.Expr, as types.Type, out *[]slotHold, seen map[seenKey]bool) {
	if as == nil || e == nil {
		return
	}
	e = ast.Unparen(e)
	if r.b.info.value(e).IsNil() {
		return
	}
	if tp, ok := types.Unalias(as).(*types.TypeParam); ok {
		// A type parameter whose constraint names methods is given to
		// the library as that interface; one with none, the library
		// cannot call.
		it, isIface := tp.Constraint().Underlying().(*types.Interface)
		if !isIface || it.NumMethods() == 0 {
			return
		}
		as = tp.Constraint()
	}
	if types.IsInterface(as) {
		st := r.b.info.TypeOf(e)
		if st != nil && !types.IsInterface(st) {
			*out = append(*out, slotHold{iface: as, dyn: st, at: e, carried: r.depth(e)})
			r.slots(e, st, out, seen)
			return
		}
		if r.contents(e, as, out, seen) {
			return
		}
		*out = append(*out, slotHold{iface: as, at: e, static: st})
		return
	}
	// Ask for concrete contents only if the type holds an interface.
	// If they are unknown, each reachable interface needs its own slot.
	first := true
	visitInterfaces(as, func(it types.Type) bool {
		if first {
			first = false
			if r.contents(e, as, out, seen) {
				return true
			}
		}
		*out = append(*out, slotHold{iface: it, at: e})
		return false
	})
}

// contents adds the slots of what e is made of, and reports whether the
// test could tell: a literal's elements and fields, a conversion's or an
// append's operands, what a pointer points to, or every value the
// function sets a local to.
func (r *typedReader) contents(e ast.Expr, as types.Type, out *[]slotHold, seen map[seenKey]bool) bool {
	switch x := e.(type) {
	case *ast.CompositeLit:
		lt := r.b.info.TypeOf(x)
		if lt == nil {
			return false
		}
		switch u := lt.Underlying().(type) {
		case *types.Struct:
			for k, el := range x.Elts {
				if field, value := literalField(r.b.info, u, k, el); field != nil {
					r.slots(value, field.Type(), out, seen)
				}
			}
		case *types.Slice, *types.Array:
			elem := u.(interface{ Elem() types.Type }).Elem()
			for _, el := range x.Elts {
				if kv, ok := el.(*ast.KeyValueExpr); ok {
					el = kv.Value
				}
				r.slots(el, elem, out, seen)
			}
		case *types.Map:
			for _, el := range x.Elts {
				if kv, ok := el.(*ast.KeyValueExpr); ok {
					r.slots(kv.Key, u.Key(), out, seen)
					r.slots(kv.Value, u.Elem(), out, seen)
				}
			}
		}
		return true
	case *ast.UnaryExpr:
		if p, ok := as.Underlying().(*types.Pointer); ok && x.Op == token.AND {
			r.slots(x.X, p.Elem(), out, seen)
			return true
		}
	case *ast.CallExpr:
		if tv := r.b.info.value(x.Fun); tv.IsType() && len(x.Args) == 1 {
			r.slots(x.Args[0], as, out, seen)
			return true
		}
		if len(x.Args) > 0 && builtinName(r.b.info.base, x.Fun) == "append" {
			r.slots(x.Args[0], as, out, seen)
			elem := as
			if s, ok := as.Underlying().(*types.Slice); ok && !x.Ellipsis.IsValid() {
				elem = s.Elem()
			}
			for _, a := range x.Args[1:] {
				r.slots(a, elem, out, seen)
			}
			return true
		}
	case *ast.Ident:
		v, ok := r.b.info.use(x).(*types.Var)
		if !ok {
			return false
		}
		key := seenKey{v, types.TypeString(as, nil)}
		if seen[key] {
			return true
		}
		values, ok := r.valuesOf(v)
		if !ok {
			return false
		}
		seen[key] = true
		for _, val := range values {
			// What the call takes the value as decides what the library
			// may call on it, as an any given a Stringer may be asserted
			// to a Writer.
			into := val.as
			if types.IsInterface(as) && types.IsInterface(into) {
				into = as
			}
			r.slots(val.e, into, out, seen)
		}
		return true
	}
	return false
}

// A seenKey is a local and what a call takes it as: one local given as
// two interfaces is judged as each.
type seenKey struct {
	v  *types.Var
	as string
}

type setValue struct {
	e  ast.Expr
	as types.Type
}

// valuesOf gives the one value the function declares v, a local of its
// own, with, and what it takes it as. It reports false where v may hold
// what the test does not see: where the function mentions v anywhere but
// in that declaration and as a plain read, which is an argument of a call
// of a library, the receiver of a library's method, or &v given to a
// library whose other operands carry no code of the module, which stores
// into it only values of its own, as json.Unmarshal(data, &v) does. A
// store, an append, a copy, an alias, a slice of it or a conversion of
// it leaves v unbounded.
func (r *typedReader) valuesOf(v *types.Var) ([]setValue, bool) {
	var values []setValue
	declared, ok := false, true
	ast.PreorderStack(r.b.decl.Body, nil, func(n ast.Node, stack []ast.Node) bool {
		if !ok {
			return false
		}
		if id, isID := n.(*ast.Ident); isID {
			switch {
			case r.b.info.def(id) == v:
				if declared {
					ok = false
				}
				declared = true
				value, set := declaredWith(id, stack[len(stack)-1])
				if !set {
					ok = false
				} else if value != nil {
					values = append(values, setValue{value, v.Type()})
				}
			case r.b.info.use(id) == v:
				if extra, isAppend := r.selfAppend(id, v, stack); isAppend {
					values = append(values, extra...)
					break
				}
				if assign, isAssign := stack[len(stack)-1].(*ast.AssignStmt); isAssign && len(assign.Lhs) == 1 && assign.Lhs[0] == ast.Expr(id) && len(assign.Rhs) == 1 {
					// The target of rs = append(rs, x), whose operands the
					// append's own mention gives.
					if call, isCall := ast.Unparen(assign.Rhs[0]).(*ast.CallExpr); isCall && len(call.Args) > 0 {
						first, _ := ast.Unparen(call.Args[0]).(*ast.Ident)
						if r.b.info.use(first) == v && builtinName(r.b.info.base, call.Fun) == "append" {
							break
						}
					}
				}
				if !r.plainRead(id, stack) {
					ok = false
				}
			}
		}
		return true
	})
	return values, ok && declared
}

// plainRead reports a mention of a local, id, whose ancestors are stack,
// that reads it whole into a library: an argument of a call of a function
// or a method of a library, the receiver of a library's method, or &id
// given to a library whose other operands carry no code of the module.
func (r *typedReader) plainRead(id *ast.Ident, stack []ast.Node) bool {
	if len(stack) == 0 {
		return false
	}
	var e ast.Expr = id
	parent := stack[len(stack)-1]
	if u, isUnary := parent.(*ast.UnaryExpr); isUnary && u.Op == token.AND && len(stack) > 1 {
		e, parent = u, stack[len(stack)-2]
		call, isCall := parent.(*ast.CallExpr)
		return isCall && r.libraryFunc(call) != nil && r.othersInert(call, e)
	}
	switch p := parent.(type) {
	case *ast.BinaryExpr:
		// A comparison with nil reads it.
		return (p.Op == token.EQL || p.Op == token.NEQ) && (r.b.info.value(p.X).IsNil() || r.b.info.value(p.Y).IsNil())
	case *ast.CallExpr:
		for k, a := range p.Args {
			if a != e {
				continue
			}
			fn := r.libraryFunc(p)
			if fn == nil {
				return false
			}
			// A library that writes into what it is given, as
			// slices.Replace(xs, 0, 1, v) does, may put another operand
			// there.
			if w := ruleFor(writerKey(fn)); w.at(k) || w.fill != noFill {
				return r.othersInert(p, e)
			}
			return true
		}
	case *ast.SelectorExpr:
		if p.X == e && len(stack) > 1 {
			if call, isCall := stack[len(stack)-2].(*ast.CallExpr); isCall && call.Fun == ast.Expr(p) {
				return r.libraryFunc(call) != nil
			}
		}
	}
	return false
}

// libraryFunc resolves the function or method only for calls outside the module.
func (r *typedReader) libraryFunc(call *ast.CallExpr) *types.Func {
	fn, _ := r.b.info.use(referencedName(unindexed(call.Fun))).(*types.Func)
	if fn == nil || fn.Pkg() == nil || r.c.within(fn.Pkg().Path()) {
		return nil
	}
	return fn
}

// othersInert reports a call whose operands but e, the receiver included,
// carry no code of the module.
func (r *typedReader) othersInert(call *ast.CallExpr, e ast.Expr) bool {
	for _, o := range call.Args {
		if o != e && r.carriesModule(r.b.info.TypeOf(o)) {
			return false
		}
	}
	if sel, isSel := unindexed(call.Fun).(*ast.SelectorExpr); isSel {
		if s := r.b.info.base.Selections[sel]; s != nil && r.carriesModule(r.b.info.TypeOf(sel.X)) {
			return false
		}
	}
	return true
}

// visitInterfaces stops if visit accepts an interface reachable by a library.
func visitInterfaces(t types.Type, visit func(types.Type) bool) bool {
	return anyReachable(t, visibleField, func(t types.Type) bool {
		_, param := types.Unalias(t).(*types.TypeParam)
		return !param && types.IsInterface(t) && visit(t)
	})
}

// assertedMethods are the methods a library calls on what it is given as
// any where the value has them, by a type assertion to an interface of
// its own: io's Writer, Reader, WriterTo and ReaderFrom, fmt's Stringer,
// GoStringer and Formatter, the JSON and text marshalers, error, and
// database/sql's driver.Valuer and Scanner.
var assertedMethods = []string{"Write", "Read", "WriteTo", "ReadFrom", "String", "GoString", "Format", "MarshalJSON", "UnmarshalJSON", "MarshalText", "UnmarshalText", "Error", "Value", "Scan"}

// judgeHeld reports an interface whose content runs no code of the module
// that writes what the call shares, of type t. It names what does in r.why where it fails.
func (r *typedReader) judgeHeld(call *ast.CallExpr, h slotHold, t types.Type) bool {
	if h.dyn == nil {
		return r.openSlot(call, h, t)
	}
	if r.holdsFunc(h.dyn, map[types.Type]bool{}) {
		r.why = certified{}.passedTo(types.ExprString(call.Fun) + ", given " + types.ExprString(h.at) + ", a func it may call through " + types.TypeString(h.iface, nil))
		return false
	}
	return !r.anyModuleType(h.dyn, map[types.Type]bool{}, func(mt types.Type) bool {
		carried := h.carried
		if carried > 0 && !types.Identical(mt, h.dyn) {
			// A contained element may be a step nearer to the root.
			carried = 1
		}
		return !r.methodsRead(call, mt, h.iface, t, carried)
	})
}

// anyModuleType visits the receivers a library can reach, stopping at
// the first match. For a pointer to a named type, check the pointer's
// methods and then the contents of the named value.
func (r *typedReader) anyModuleType(t types.Type, seen map[types.Type]bool, match func(types.Type) bool) bool {
	if t == nil || seen[t] {
		return false
	}
	seen[t] = true
	u := t.Underlying()
	of := t
	if p, ok := u.(*types.Pointer); ok {
		of = p.Elem()
	}
	if named, ok := types.Unalias(of).(*types.Named); ok && named.Obj().Pkg() != nil {
		if !r.c.within(named.Obj().Pkg().Path()) {
			return false
		}
		if match(t) {
			return true
		}
		u = named.Underlying()
		if _, ptr := u.(*types.Pointer); ptr {
			return false
		}
	} else {
		// An unnamed struct may promote a method from an embedded field.
		for sel := range types.NewMethodSet(t).Methods() {
			if m := sel.Obj(); m.Pkg() != nil && r.c.within(m.Pkg().Path()) {
				return match(t)
			}
		}
	}
	if _, channel := u.(*types.Chan); channel {
		return false
	}
	return anyComponent(u, visibleField, func(part types.Type) bool {
		return r.anyModuleType(part, seen, match)
	})
}

// methodsRead reports a value of mt, a type of the module, held as iface,
// each of whose methods a library may call writes nothing the call
// shares: no parameter that may get what the test tracks, and its
// receiver where the value holds the root, carried steps from it.
func (r *typedReader) methodsRead(call *ast.CallExpr, mt, iface types.Type, t types.Type, carried int) bool {
	var names []string
	if it, ok := iface.Underlying().(*types.Interface); ok && it.NumMethods() > 0 {
		for m := range it.Methods() {
			names = append(names, m.Name())
		}
	} else {
		names = assertedMethods
	}
	// The methods an interface holding a value of mt can call: those of
	// its method set, not a pointer's.
	ms := types.NewMethodSet(mt)
	for _, name := range names {
		var m *types.Func
		for sel := range ms.Methods() {
			if f, isFunc := sel.Obj().(*types.Func); isFunc && f.Name() == name {
				m = f
			}
		}
		if m == nil || m.Pkg() == nil || !r.c.within(m.Pkg().Path()) {
			continue
		}
		params := m.Signature().Params()
		for k := range params.Len() {
			if !mayAliasRoot(params.At(k).Type(), t) {
				continue
			}
			// The library may give the method a part of what it shares,
			// as an element of a slice of slices: the test takes the
			// nearest.
			if result := r.c.writeFunc(m, k, 1); !result.ok {
				r.why = result.passedTo(types.ExprString(call.Fun) + ", which may call " + types.TypeString(mt, nil) + "." + name)
				return false
			}
		}
		if carried > 0 {
			// A method with a value receiver, held as a pointer, gets
			// what the pointer points to, a step nearer the root.
			at := carried
			if _, isPtr := mt.Underlying().(*types.Pointer); isPtr && at > 1 {
				if _, ptrRecv := m.Signature().Recv().Type().(*types.Pointer); !ptrRecv {
					at--
				}
			}
			if result := r.c.writeFunc(m, -1, at); !result.ok {
				r.why = result.passedTo(types.ExprString(call.Fun) + ", which may call " + types.TypeString(mt, nil) + "." + name)
				return false
			}
		}
	}
	return true
}

// openSlot reports an interface the test cannot bound that runs no code
// of the module that writes what the call shares. An any may hold
// anything. Another interface is judged by every type of the module the
// load sees that implements it.
func (r *typedReader) openSlot(call *ast.CallExpr, h slotHold, t types.Type) bool {
	it, ok := h.iface.Underlying().(*types.Interface)
	if !ok {
		return true
	}
	// The types that may be there are those that implement the
	// interface the value has, where it names methods, as error does,
	// else those that implement the one the call takes it as.
	bound := it
	if h.static != nil {
		if sit, ok := h.static.Underlying().(*types.Interface); ok && sit.NumMethods() > 0 {
			bound = sit
		}
	}
	if bound.NumMethods() == 0 {
		r.why = certified{}.passedTo(types.ExprString(call.Fun) + ", given " + types.ExprString(h.at) + ", an any the check cannot tell the contents of")
		return false
	}
	for _, pkg := range r.modulePackages() {
		for named := range concreteTypes(pkg) {
			if named.TypeParams().Len() > 0 {
				if implementsByName(named, bound) {
					r.why = certified{}.passedTo(types.ExprString(call.Fun) + ", given " + types.ExprString(h.at) + ", which a generic type of the module may implement")
					return false
				}
				continue
			}
			// The pointer includes the value's methods. Source and export
			// data may give different identities to the same signature.
			ptr := types.NewPointer(named)
			if types.Implements(named, bound) || types.Implements(ptr, bound) || implementsByName(named, bound) {
				if !r.methodsRead(call, ptr, h.iface, t, 0) {
					return false
				}
			}
		}
	}
	return true
}

// modulePackages gives the packages of the module the load reaches from
// the package read and the function's own, in a stable order.
func (r *typedReader) modulePackages() []*types.Package {
	var out []*types.Package
	for p := range reachablePackages(r.c.within, r.c.l.pkg.Pkg, r.b.pkg) {
		out = append(out, p)
	}
	slices.SortStableFunc(out, func(a, b *types.Package) int { return strings.Compare(a.Path(), b.Path()) })
	return out
}

// carriesModule reports a type whose values may hold code of the module a
// library could store elsewhere: a type of the module, a func, or an
// interface, at any depth another package can reach.
func (r *typedReader) carriesModule(t types.Type) bool {
	return t == nil || anyReachable(t, visibleField, func(t types.Type) bool {
		switch t.Underlying().(type) {
		case *types.Interface, *types.Signature:
			return true
		}
		named, ok := types.Unalias(t).(*types.Named)
		return ok && named.Obj().Pkg() != nil && r.c.within(named.Obj().Pkg().Path())
	})
}

// selfAppend gives, for a mention of v, id, that is the first operand of
// an append the function assigns back to v alone, as
// rs = append(rs, x), what the append adds, and reports whether it is
// one.
func (r *typedReader) selfAppend(id *ast.Ident, v *types.Var, stack []ast.Node) ([]setValue, bool) {
	if len(stack) < 2 {
		return nil, false
	}
	call, isCall := stack[len(stack)-1].(*ast.CallExpr)
	if !isCall || len(call.Args) == 0 || call.Args[0] != ast.Expr(id) {
		return nil, false
	}
	if builtinName(r.b.info.base, call.Fun) != "append" {
		return nil, false
	}
	assign, isAssign := stack[len(stack)-2].(*ast.AssignStmt)
	if !isAssign || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 || assign.Rhs[0] != ast.Expr(call) {
		return nil, false
	}
	if lhs, isID := ast.Unparen(assign.Lhs[0]).(*ast.Ident); !isID || r.b.info.use(lhs) != v {
		return nil, false
	}
	elem := v.Type()
	if s, isSlice := v.Type().Underlying().(*types.Slice); isSlice && !call.Ellipsis.IsValid() {
		elem = s.Elem()
	}
	var out []setValue
	for _, a := range call.Args[1:] {
		out = append(out, setValue{a, elem})
	}
	return out, true
}
