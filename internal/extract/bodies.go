package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"maps"

	"go.kenn.io/go2tla/internal/process"
)

// A body and its caller share a file set and package graph. Each AST
// must be interpreted with the type information of its own package.
type body struct {
	decl *ast.FuncDecl
	info typeView
	pkg  *types.Package
	fset *token.FileSet
	// fn is the function in the types of pkg.
	fn *types.Func
}

type bodyResult struct {
	body *body
	why  string
}

// bodyOf gives the body of fn, a function of the module, or why the check
// cannot read it.
func (l *lowerer) bodyOf(fn *types.Func) (*body, string) {
	fn = fn.Origin()
	if b, ok := l.bodies[fn]; ok {
		return b.body, b.why
	}
	b, why := l.readBody(fn)
	if l.bodies == nil {
		l.bodies = make(map[*types.Func]bodyResult)
	}
	l.bodies[fn] = bodyResult{b, why}
	return b, why
}

func (l *lowerer) readBody(fn *types.Func) (*body, string) {
	if fn.Pkg() == l.home.Pkg {
		decl := l.home.decls[fn]
		if decl == nil || decl.Body == nil {
			return nil, "has no body the check reads"
		}
		// The body is cached, and the caller may be reading another package
		// or an instance of a generic function.
		return &body{decl: decl, info: typeView{base: l.home.Info}, pkg: l.home.Pkg, fset: l.home.Fset, fn: fn}, ""
	}
	files, info := l.packageSyntax(fn.Pkg())
	if files == nil {
		return nil, "is in a package whose source the check does not load"
	}
	for _, f := range files {
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Body != nil && info.base.Defs[fd.Name] == fn {
				return &body{decl: fd, info: info, pkg: fn.Pkg(), fset: l.pkg.Fset, fn: fn}, ""
			}
		}
	}
	return nil, "has no body the check reads"
}

func (l *lowerer) fsetOf(pkg *types.Package) *token.FileSet {
	if pkg != l.home.Pkg && l.home.Imported != nil {
		return l.pkg.Imported
	}
	return l.pkg.Fset
}

// reach is the shortest path through pointers, slices, maps and channels
// to the memory of the parameter being checked. A value needs at least
// one step. A location can be in that memory already (depth zero).
type reach struct {
	depth int
	ok    bool
}

func (r *reach) include(other reach) {
	if other.ok && (!r.ok || other.depth < r.depth) {
		*r = other
	}
}

// value returns the path from a value at this offset. Reading a location
// has offset zero, taking its address adds a step and indexing removes one.
func (r reach) value(k int) reach {
	if r.ok {
		r.depth = max(r.depth+k, 1)
	}
	return r
}

// step follows k indirections to a location.
func (r reach) step(k int) reach {
	r.depth = max(r.depth-k, 0)
	return r
}

// rootsFrom follows one parameter or receiver. Each store can only
// shorten a path, so iteration stops when no variable gets closer.
// A store into an element or field adds the steps to that place, as
// r.items = append(r.items, c) gives r a path to c of depth three.
func (b *body) rootsFrom(root *types.Var, depth int) map[*types.Var]reach {
	held := map[*types.Var]reach{root: {depth, true}}
	add := func(v *types.Var, r reach) bool {
		if v == nil || !r.ok {
			return false
		}
		if old := held[v]; old.ok && old.depth <= r.depth {
			return false
		}
		held[v] = r
		return true
	}
	// A store through a pointer to a local, as p.items = ... after
	// p := &r, is a store into that local's storage too, a step nearer.
	into := b.addresses()
	// through follows a store k steps past v into each local v points
	// into, and on through a pointer to a pointer, a step nearer each time,
	// so it ends, also where a local points into itself.
	var through func(v *types.Var, k int, r reach) bool
	through = func(v *types.Var, k int, r reach) bool {
		grew := false
		for w := range into[v] {
			if k > 0 {
				grew = add(w, r.value(k-1)) || grew
				grew = through(w, k-1, r) || grew
			}
		}
		return grew
	}
	// addTo stores r at the place e. With elems set, r is what copy or
	// append puts in e's elements, a step past e: through them it reaches
	// a local e points into, as copy((*p)[:], ...) after p := &r writes
	// r's array.
	addTo := func(e ast.Expr, r reach, elems bool) bool {
		if !r.ok {
			return false
		}
		v, k := b.placeSteps(e)
		grew := add(v, r.value(k))
		if elems {
			return through(v, k+1, r.value(-1)) || grew
		}
		return through(v, k, r) || grew
	}
	for grew := true; grew; {
		grew = false
		ast.Inspect(b.decl.Body, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.AssignStmt, *ast.ValueSpec:
				for bind := range process.Bindings(x) {
					if isBlank(bind.Dst) {
						continue
					}
					if bind.Result >= 0 {
						grew = addTo(bind.Dst, b.carriesAt(bind.Src, bind.Result, held), false) || grew
					} else {
						grew = addTo(bind.Dst, b.carries(bind.Src, held), false) || grew
					}
				}
			case *ast.RangeStmt:
				from := b.elements(x.X, held)
				for _, e := range []ast.Expr{x.Key, x.Value} {
					if e == nil || valueOnly(b.info.TypeOf(e)) {
						continue
					}
					if id, ok := e.(*ast.Ident); ok && x.Tok == token.DEFINE {
						v, _ := b.info.def(id).(*types.Var)
						grew = add(v, from) || grew
					} else {
						grew = addTo(e, from, false) || grew
					}
				}
			case *ast.TypeSwitchStmt:
				var switched ast.Expr
				switch s := x.Assign.(type) {
				case *ast.AssignStmt:
					switched = s.Rhs[0].(*ast.TypeAssertExpr).X
				case *ast.ExprStmt:
					switched = s.X.(*ast.TypeAssertExpr).X
				}
				from := b.carries(switched, held)
				for _, clause := range x.Body.List {
					if v, ok := b.info.base.Implicits[clause].(*types.Var); ok && !valueOnly(v.Type()) {
						grew = add(v, from) || grew
					}
				}
			case *ast.SendStmt:
				// The value goes into the channel's buffer, a step from it.
				grew = addTo(x.Chan, b.carries(x.Value, held).value(1), false) || grew
			case *ast.CallExpr:
				var input reach
				for _, arg := range x.Args {
					lit, ok := ast.Unparen(arg).(*ast.FuncLit)
					if !ok {
						continue
					}
					if !input.ok {
						input = b.callbackInput(x, held)
						if !input.ok {
							break
						}
					}
					for _, id := range process.NamedFields(lit.Type.Params) {
						if v, ok := b.info.def(id).(*types.Var); ok && !valueOnly(v.Type()) {
							grew = add(v, input) || grew
						}
					}
				}
				// copy(dst, src), and append(dst, x...), put what they are
				// given into dst's array, a step from dst, which append fills
				// in place where it has room: dst holds the elements' roots
				// where they can hold a reference.
				if id, ok := ast.Unparen(x.Fun).(*ast.Ident); ok && len(x.Args) >= 2 {
					if bi, ok := b.info.use(id).(*types.Builtin); ok && (bi.Name() == "copy" && len(x.Args) == 2 || bi.Name() == "append") && !valueOnly(elemOf(coreOf(b.info.TypeOf(x.Args[0])))) {
						for k, arg := range x.Args[1:] {
							spread := bi.Name() == "copy" || x.Ellipsis.IsValid() && k == len(x.Args)-2
							grew = addTo(x.Args[0], b.appended(arg, spread, held), true) || grew
						}
					}
				}
			}
			return true
		})
	}
	return held
}

// callbackInput finds what the call can pass to any of its closures:
// the receiver, another operand or one of its elements, as in
// slices.ContainsFunc(xs, func(c *Counter) bool { ... }).
func (b *body) callbackInput(call *ast.CallExpr, held map[*types.Var]reach) reach {
	var input reach
	if sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr); ok {
		if s := b.info.base.Selections[sel]; s != nil && s.Kind() == types.MethodVal {
			input = b.carries(sel.X, held)
		}
	}
	for _, arg := range call.Args {
		if _, lit := ast.Unparen(arg).(*ast.FuncLit); lit {
			continue
		}
		path := b.carries(arg, held)
		switch coreOf(b.info.TypeOf(arg)).Underlying().(type) {
		case *types.Slice, *types.Map, *types.Chan:
			// Their elements are one step closer. An array's are inline.
			path = path.value(-1)
		}
		input.include(path)
	}
	return input
}

// propagateAliases follows one-to-one assignments and declarations until
// a pass adds no aliases. A later store can affect an earlier one in a loop.
func (b *body) propagateAliases(note func(lhs, rhs ast.Expr) bool) {
	for grew := true; grew; {
		grew = false
		ast.Inspect(b.decl.Body, func(n ast.Node) bool {
			switch n.(type) {
			case *ast.AssignStmt, *ast.ValueSpec:
				for bind := range process.Bindings(n) {
					if bind.Src != nil && bind.Result < 0 {
						grew = note(bind.Dst, bind.Src) || grew
					}
				}
			}
			return true
		})
	}
}

func localVar(v *types.Var) bool {
	return v != nil && !v.IsField() && v.Pkg() != nil && v.Parent() != v.Pkg().Scope()
}

// packageAliases gives the locals of b set to storage of a variable of a
// package, as dst := pending or dst := pending[1:], or to such a local:
// what goes into theirs goes into the package's.
func (b *body) packageAliases() map[*types.Var]bool {
	shared := map[*types.Var]bool{}
	b.propagateAliases(func(dst, rhs ast.Expr) bool {
		lhs, steps := b.placeSteps(dst)
		if steps != 0 || !localVar(lhs) || shared[lhs] || valueOnly(lhs.Type()) {
			return false
		}
		v, _ := b.placeSteps(rhs)
		if v == nil || !(v.Pkg() != nil && v.Parent() == v.Pkg().Scope() || shared[v]) {
			return false
		}
		shared[lhs] = true
		return true
	})
	return shared
}

// addresses gives, for each local of b set to the address of another
// local, or of a field or an element that local holds by value, as
// p := &r or p := &r.items, the locals it points into; and for a local set
// to such a one, as q := p, the same.
func (b *body) addresses() map[*types.Var]map[*types.Var]bool {
	into := map[*types.Var]map[*types.Var]bool{}
	b.propagateAliases(func(dst, rhs ast.Expr) bool {
		var targets map[*types.Var]bool
		var address *types.Var
		switch x := ast.Unparen(rhs).(type) {
		case *ast.UnaryExpr:
			if x.Op == token.AND {
				if v, k := b.placeSteps(x.X); k == 0 && localVar(v) {
					address = v
				}
			}
		case *ast.Ident:
			if len(into) != 0 {
				v, _ := b.info.use(x).(*types.Var)
				targets = into[v]
			}
		}
		if address == nil && len(targets) == 0 {
			return false
		}
		// h.scratch = &tmp does not make h point into tmp.
		id, ok := ast.Unparen(dst).(*ast.Ident)
		if !ok {
			return false
		}
		lhs, _ := b.info.ObjectOf(id).(*types.Var)
		if !localVar(lhs) {
			return false
		}
		known := into[lhs]
		if known == nil {
			known = make(map[*types.Var]bool)
			into[lhs] = known
		}
		before := len(known)
		if address != nil {
			known[address] = true
		} else {
			maps.Copy(known, targets)
		}
		return len(known) != before
	})
	return into
}

// appended gives the depth, from the slice it goes into, of what append or
// copy puts in its array: the value one step on, or the elements of a
// slice spread or copied, each one step from the slice as they were from
// theirs.
func (b *body) appended(arg ast.Expr, spread bool, held map[*types.Var]reach) reach {
	if spread {
		return b.elements(arg, held).value(1)
	}
	return b.carries(arg, held).value(1)
}

// An array holds its elements directly, unlike a slice or pointer to an array.
func (b *body) isArray(e ast.Expr) bool {
	t := b.info.TypeOf(e)
	if t == nil {
		return false
	}
	_, ok := coreOf(t).Underlying().(*types.Array)
	return ok
}

// elements gives the depth of an element of e, a slice, an array, a map,
// a pointer to an array or a channel, as a range binds them.
func (b *body) elements(e ast.Expr, held map[*types.Var]reach) reach {
	if b.isArray(e) {
		// An array's elements are its value.
		return b.carries(e, held)
	}
	return b.carries(e, held).value(-1)
}

// carries returns the shortest path from the value of e to the parameter.
func (b *body) carries(e ast.Expr, held map[*types.Var]reach) reach {
	if e == nil {
		return reach{}
	}
	t := b.info.TypeOf(e)
	if valueOnly(t) {
		return reach{}
	}
	var r reach
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident, *ast.IndexExpr, *ast.StarExpr:
		return b.loc(x, held).value(0)
	case *ast.SelectorExpr:
		sel := b.info.base.Selections[x]
		if sel == nil || sel.Kind() == types.FieldVal {
			return b.loc(x, held).value(0)
		}
		if sel.Kind() == types.MethodVal {
			// A method value with a pointer receiver also holds the
			// address of its receiver. A method expression holds nothing.
			r = b.carries(x.X, held)
			if _, ptr := sel.Obj().Type().(*types.Signature).Recv().Type().(*types.Pointer); ptr {
				r.include(b.loc(x.X, held).value(1))
			}
		}
	case *ast.IndexListExpr:
		return b.carries(x.X, held)
	case *ast.SliceExpr:
		if b.isArray(x.X) {
			// A slice of an array points into the array.
			return b.loc(x.X, held).value(1)
		}
		return b.carries(x.X, held)
	case *ast.UnaryExpr:
		switch x.Op {
		case token.AND:
			// &c.N points into c's memory even when c.N is a number.
			return b.loc(x.X, held).value(1)
		case token.ARROW:
			return b.elements(x.X, held)
		}
	case *ast.TypeAssertExpr:
		return b.carries(x.X, held)
	case *ast.CompositeLit:
		// A literal of a type parameter is of its constraint's core type.
		// A slice or a map holds its elements a step away; a struct or an
		// array, in its value.
		far := 0
		switch coreOf(t).Underlying().(type) {
		case *types.Slice, *types.Map:
			far = 1
		}
		_, isMap := coreOf(t).Underlying().(*types.Map)
		for _, elt := range x.Elts {
			if kv, ok := elt.(*ast.KeyValueExpr); ok {
				if isMap {
					r.include(b.carries(kv.Key, held).value(far))
				}
				elt = kv.Value
			}
			r.include(b.carries(elt, held).value(far))
		}
	case *ast.FuncLit:
		ast.Inspect(x.Body, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok {
				if v, ok := b.info.use(id).(*types.Var); ok && !v.IsField() && !(x.Pos() <= v.Pos() && v.Pos() < x.End()) {
					r.include(held[v])
				}
			}
			return true
		})
	case *ast.CallExpr:
		return b.carriesAt(x, 0, held)
	}
	return r
}

// loc gives the depth of the location e names: a variable's
// own, a field of a struct value its struct's, and one reached through a
// pointer, a slice, a map or an embedded pointer the depth of the value
// it is reached from less the steps. A value that names no location, as
// a call's result, is a location of its own, at its depth.
func (b *body) loc(e ast.Expr, held map[*types.Var]reach) reach {
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident:
		if v, ok := b.info.ObjectOf(x).(*types.Var); ok {
			return held[v]
		}
	case *ast.SelectorExpr:
		sel := b.info.base.Selections[x]
		if sel == nil {
			// A variable of another package, as pkg.V.
			if v, ok := b.info.use(x.Sel).(*types.Var); ok {
				return held[v]
			}
			return reach{}
		}
		switch sel.Kind() {
		case types.MethodVal:
			return b.carries(x, held)
		case types.MethodExpr:
			return reach{}
		}
		_, steps := selectionPath(b.info.TypeOf(x.X), sel.Index())
		return b.loc(x.X, held).step(steps)
	case *ast.IndexExpr:
		if b.isArray(x.X) {
			return b.loc(x.X, held)
		}
		return b.carries(x.X, held).step(1)
	case *ast.StarExpr:
		return b.carries(x.X, held).step(1)
	default:
		return b.carries(e, held)
	}
	return reach{}
}

// selectionPath follows the embedded fields of a field or method
// selection and counts implicit dereferences along the way.
func selectionPath(t types.Type, path []int) (types.Type, int) {
	steps := 0
	for _, index := range path {
		if p, ok := coreOf(t).Underlying().(*types.Pointer); ok {
			steps++
			t = p.Elem()
		}
		f := process.StructField(coreOf(t), index)
		if f == nil {
			break
		}
		t = f.Type()
	}
	return t, steps
}

// place reports the starting variable and whether a store may reach
// memory outside its value.
func (b *body) place(e ast.Expr) (*types.Var, bool) {
	v, _, indirect := b.placePath(e)
	return v, indirect
}

// local reports a variable the function declares: a parameter, a result,
// or a name its body or a closure in it declares, not one of a package.
func (b *body) local(v *types.Var) bool {
	return v != nil && !v.IsField() && v.Parent() != nil && v.Parent() != v.Pkg().Scope() && b.decl.Pos() <= v.Pos() && v.Pos() < b.decl.End()
}

// placeSteps counts the steps from the variable's value to the place.
func (b *body) placeSteps(e ast.Expr) (*types.Var, int) {
	v, steps, _ := b.placePath(e)
	return v, steps
}

// Indirection is distinct from net depth. For example, slicing an array
// and indexing the slice cancel in depth, but the path still uses a slice.
func (b *body) placePath(e ast.Expr) (*types.Var, int, bool) {
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident:
		v, _ := b.info.ObjectOf(x).(*types.Var)
		if v != nil && v.IsField() {
			return nil, 0, true
		}
		return v, 0, false
	case *ast.SelectorExpr:
		sel := b.info.base.Selections[x]
		if sel == nil {
			v, ok := b.info.use(x.Sel).(*types.Var)
			return v, 0, !ok
		}
		if sel.Kind() != types.FieldVal {
			return nil, 0, true
		}
		v, k, indirect := b.placePath(x.X)
		_, steps := selectionPath(b.info.TypeOf(x.X), sel.Index())
		return v, k + steps, indirect || sel.Indirect()
	case *ast.IndexExpr:
		v, k, indirect := b.placePath(x.X)
		if !b.isArray(x.X) {
			return v, k + 1, true
		}
		// Depth uses the core type, but the read test treats indexing
		// a type parameter as indirect even with an array constraint.
		_, array := b.info.TypeOf(x.X).Underlying().(*types.Array)
		return v, k, indirect || !array
	case *ast.StarExpr:
		v, k, _ := b.placePath(x.X)
		return v, k + 1, true
	case *ast.SliceExpr:
		v, k, _ := b.placePath(x.X)
		if b.isArray(x.X) {
			k--
		}
		return v, k, true
	case *ast.TypeAssertExpr:
		v, k, _ := b.placePath(x.X)
		return v, k, true
	}
	return nil, 0, true
}

// carriesAt traces the result at index of e: of a call
// that gives several, a comma-ok form's first, or e's own where it gives
// one. A call's result that may hold a part of an operand holds it at
// depth 1, as first(r) may give back an element r holds three steps away.
func (b *body) carriesAt(e ast.Expr, index int, held map[*types.Var]reach) reach {
	e = ast.Unparen(e)
	call, ok := e.(*ast.CallExpr)
	if !ok {
		if index == 0 {
			return b.carries(e, held)
		}
		return reach{}
	}
	if b.info.value(call.Fun).IsType() {
		if len(call.Args) != 1 || index != 0 {
			return reach{}
		}
		// A conversion of a slice to an array value copies the slice's
		// elements into the array, as [1]*Counter(cs) holds what cs[0]
		// points to a step closer than cs; one to a pointer to an array
		// shares the slice's array.
		if _, toArray := coreOf(b.info.TypeOf(call)).Underlying().(*types.Array); toArray {
			if _, fromSlice := coreOf(b.info.TypeOf(call.Args[0])).Underlying().(*types.Slice); fromSlice {
				return b.elements(call.Args[0], held)
			}
		}
		return b.carries(call.Args[0], held)
	}
	var result types.Type
	switch t := b.info.TypeOf(call).(type) {
	case *types.Tuple:
		if index >= t.Len() {
			return reach{}
		}
		result = t.At(index).Type()
	default:
		if index > 0 {
			return reach{}
		}
		result = t
	}
	if result == nil || valueOnly(result) {
		return reach{}
	}
	var r reach
	target, from := callTarget(b.info.base, call.Fun)
	if bi, ok := target.(*types.Builtin); ok {
		switch bi.Name() {
		case "new":
			// new(v) points at a copy of v.
			for _, arg := range call.Args {
				r.include(b.carries(arg, held).value(1))
			}
		case "append":
			// The slice it appends to, and the values it appends where
			// they can hold a reference, a step from the slice.
			if len(call.Args) > 0 {
				r.include(b.carries(call.Args[0], held))
			}
			if !valueOnly(elemOf(coreOf(result))) {
				for k, arg := range call.Args[1:] {
					r.include(b.appended(arg, call.Ellipsis.IsValid() && k == len(call.Args)-2, held))
				}
			}
		}
		return r
	}
	callee, _ := target.(*types.Func)
	key := ""
	if callee != nil && callee.Pkg() != nil {
		key = writerKey(callee)
	}
	kind := ruleFor(key).kind
	if kind == freshResult {
		// Its results hold only memory it allocates.
		return reach{}
	}
	aliases := func(arg ast.Expr) bool {
		at := b.info.TypeOf(arg)
		if at != nil {
			at = coreOf(at)
		}
		if kind == shallowCopy && at != nil {
			// A clone is new memory holding copies of the elements: a
			// clone of values shares none of them, and one of pointers
			// holds what they point to a step past its own array.
			if elemsAlias(at, at) {
				r.include(b.elements(arg, held).value(1))
			}
			return false
		}
		return mayAliasRoot(result, at) && b.carries(arg, held).ok
	}
	if from != nil && aliases(from) {
		return reach{1, true}
	}
	for _, arg := range call.Args {
		if aliases(arg) {
			return reach{1, true}
		}
	}
	return r
}

// mayAliasRoot reports a result of type result that may hold a part of a
// value of type arg: as mayAlias says, and also where result holds a type
// parameter or an unsafe.Pointer, which may be anything.
func mayAliasRoot(result, arg types.Type) bool {
	if arg == nil || holdsAny(result) {
		return true
	}
	if _, fn := arg.Underlying().(*types.Signature); fn {
		// A func value, as a closure, gives back what it captured.
		return true
	}
	if holdsAny(arg) {
		// A type parameter's value is judged by its constraint's type;
		// one whose types differ may be anything.
		if arg = coreOf(arg); holdsAny(arg) {
			return true
		}
	}
	return mayAlias(result, arg)
}

// anyComponent visits the types reached through one indirection, element,
// key or field, stopping on a match. A nil filter includes private fields.
// Callers decide when to unwrap named types and how to handle cycles.
func anyComponent(t types.Type, field func(*types.Var) bool, match func(types.Type) bool) bool {
	switch u := t.(type) {
	case *types.Pointer:
		return match(u.Elem())
	case *types.Slice:
		return match(u.Elem())
	case *types.Array:
		return match(u.Elem())
	case *types.Chan:
		return match(u.Elem())
	case *types.Map:
		return match(u.Key()) || match(u.Elem())
	case *types.Struct:
		for f := range u.Fields() {
			if (field == nil || field(f)) && match(f.Type()) {
				return true
			}
		}
	}
	return false
}

// anyReachable tests the root and its contents. Visit each named
// type once, preserving names for the predicate before following storage.
func anyReachable(root types.Type, field func(*types.Var) bool, match func(types.Type) bool) bool {
	seen := map[types.Type]bool{}
	var visit func(types.Type) bool
	visit = func(t types.Type) bool {
		switch t.(type) {
		case nil:
			return false
		case *types.Basic:
			return match(t)
		case *types.Pointer, *types.Slice, *types.Array, *types.Chan:
			// Anonymous single-element types cannot introduce a cycle.
		default:
			if seen[t] {
				return false
			}
			seen[t] = true
		}
		return match(t) || anyComponent(t.Underlying(), field, visit)
	}
	return visit(root)
}

// A library can name exported fields and fields promoted through embeds.
func visibleField(f *types.Var) bool { return f.Exported() || f.Embedded() }

// holdsAny reports a type that holds a type parameter or an
// unsafe.Pointer.
func holdsAny(t types.Type) bool {
	return anyReachable(t, nil, func(t types.Type) bool {
		if _, ok := types.Unalias(t).(*types.TypeParam); ok {
			return true
		}
		b, ok := t.Underlying().(*types.Basic)
		return ok && b.Kind() == types.UnsafePointer
	})
}

// explicitStores checks every assignment and declaration in the body.
// A range binding also supplies a value on every iteration. Neither it
// nor stores through an escaped address have a single explicit source.
func (b *body) explicitStores(v *types.Var, accept func(process.Binding) bool) bool {
	for n := range ast.Preorder(b.decl.Body) {
		switch x := n.(type) {
		case *ast.AssignStmt, *ast.ValueSpec:
			for bind := range process.Bindings(n) {
				if !accept(bind) {
					return false
				}
			}
		case *ast.UnaryExpr:
			if x.Op == token.AND && b.info.names(x.X, v) {
				return false
			}
		case *ast.RangeStmt:
			if b.info.names(x.Key, v) || b.info.names(x.Value, v) {
				return false
			}
		}
	}
	return true
}

// singleAssignment gives the one value the body assigns to v, or nil
// if its address escapes or another assignment can change it. A fresh
// reader must be initialized at its declaration. A local function value
// may also be set by one direct assignment after a bare declaration.
func (b *body) singleAssignment(v *types.Var, atDeclaration bool) ast.Expr {
	var value ast.Expr
	ok := b.explicitStores(v, func(bind process.Binding) bool {
		id, ok := ast.Unparen(bind.Dst).(*ast.Ident)
		if !ok || id.Name != v.Name() || b.info.ObjectOf(id) != v {
			return true
		}
		if value != nil || bind.Result >= 0 || atDeclaration && b.info.def(id) != v {
			return false
		}
		value = bind.Src // nil for a bare declaration before f = g
		return true
	})
	if !ok {
		return nil
	}
	return value
}
