package extract

import (
	"bytes"
	"go/ast"
	"go/types"
	"iter"
	"slices"
	"strings"
)

// An instance shares the specialized types of a generic body. Each call
// supplies its own frame for locals and captured values.
type instance struct {
	info typeView
	sig  *types.Signature
	// key labels the type arguments the body is read with.
	key string
}

// A function instance is identified by its declaration and Go types. The
// spelling used in a scenario is only a lookup key: two distinct types
// can have the same printed name.
type functionInstance struct {
	origin *types.Func
	args   []types.Type
}

func (l *lowerer) functionInstance(fun ast.Expr, fn *types.Func) functionInstance {
	target := functionInstance{origin: fn.Origin()}
	if recv := fn.Signature().Recv(); recv != nil {
		target.args = receiverTypeArgs(recv)
		return target
	}
	if fn.Signature().TypeParams().Len() == 0 {
		return target
	}
	id := referencedName(unindexed(fun))
	for scope := l.info.local; scope != nil; scope = scope.parent {
		if args, ok := scope.args[id]; ok {
			target.args = args
			return target
		}
	}
	if inst, ok := l.info.base.Instances[id]; ok {
		target.args = slices.Collect(inst.TypeArgs.Types())
	}
	return target
}

func (a functionInstance) same(b functionInstance) bool {
	return a.origin == b.origin && slices.EqualFunc(a.args, b.args, types.Identical)
}

// Two packages of one name can each declare a type argument. A stub then
// names the argument by its import path, as a stub for a function does.
func (l *lowerer) instanceName(fn *types.Func, target functionInstance) string {
	name := l.calleeName(fn)
	if len(target.args) == 0 || fn.Signature().Recv() != nil {
		return name
	}
	spell := func(name string, q types.Qualifier) string {
		return name + "[" + typeArguments(slices.Values(target.args), q, ", ") + "]"
	}
	// A stub for another instance may spell the package with its path.
	for _, name := range []string{name, l.shortName(fn)} {
		for _, q := range []types.Qualifier{types.RelativeTo(l.home.Pkg), l.qualify} {
			if key := spell(name, q); l.stubs[key] != nil && l.namesInstanceOf(key, fn) {
				return key
			}
		}
	}
	return spell(name, l.nameable)
}

// fullName spells an instance with the import path of each type argument
// another package declares, whatever stubs the scenario gives.
func (l *lowerer) fullName(fn *types.Func, target functionInstance) string {
	name := l.shortName(fn)
	args := "[" + typeArguments(slices.Values(target.args), types.RelativeTo(l.home.Pkg), ", ") + "]"
	if fn.Signature().Recv() == nil {
		return name + args
	}
	return withArguments(name, args)
}

// withArguments gives a method's name with args in place of the type
// arguments of its receiver.
func withArguments(name, args string) string {
	return name[:strings.IndexByte(name, '[')] + args + name[strings.LastIndexByte(name, ']')+1:]
}

func generic(fn *types.Func) bool {
	return fn.Signature().TypeParams().Len() > 0 || fn.Origin().Signature().RecvTypeParams().Len() > 0
}

// instantiate gives a generic call its specialized body. Ordinary calls
// read the declaration directly.
func (l *lowerer) instantiate(call *ast.CallExpr, fn *types.Func, decl *ast.FuncDecl) (*instance, string) {
	if !generic(fn) {
		return nil, ""
	}
	if fn.Origin().Signature().RecvTypeParams().Len() > 0 {
		return l.specialize(l.info, fn, decl, l.receiverArgs(call))
	}
	return l.specialize(l.info, fn, decl, l.functionInstance(call.Fun, fn).args)
}

// Keep just the most recent specialization. Nested calls can reach
// expressions in their caller, so the caller's Info must match too.
// Compare exact arguments to preserve aliases and source positions.
type specialization struct {
	parent typeView
	decl   *ast.FuncDecl
	args   []types.Type
	body   *instance
}

// specialize reads decl with args for its type parameters. view is what
// the names in decl mean: the caller's view for a function of the caller's
// package, and otherwise that of the package that declares it.
func (l *lowerer) specialize(view typeView, fn *types.Func, decl *ast.FuncDecl, args []types.Type) (*instance, string) {
	if last := l.last; last.decl == decl && last.parent == view && slices.Equal(last.args, args) {
		return last.body, ""
	}
	origin := fn.Origin().Signature()
	params := origin.TypeParams()
	if recv := origin.RecvTypeParams(); recv.Len() > 0 {
		params = recv
	}
	if len(args) != params.Len() {
		return nil, "is a generic function whose type arguments the check cannot find"
	}
	s := newSubstitution(params, args)
	info := view
	info.local = &typeScope{parent: view.local, Info: types.Info{
		Types:      make(map[ast.Expr]types.TypeAndValue),
		Defs:       make(map[*ast.Ident]types.Object),
		Uses:       make(map[*ast.Ident]types.Object),
		Selections: make(map[*ast.SelectorExpr]*types.Selection),
	}}
	var literals []*ast.FuncLit
	for n := range ast.Preorder(decl) {
		switch x := n.(type) {
		case *ast.FuncLit:
			literals = append(literals, x)
		case *ast.SelectorExpr:
			if sel := view.base.Selections[x]; sel != nil && throughParameter(sel.Recv()) {
				return nil, "is a generic function that reaches a field or a method through a type parameter, which a scenario check does not read yet"
			} else if sel != nil && sel.Kind() != types.FieldVal {
				// c.get for a c of type crate[E] is the method of the
				// instance this call makes, crate[event].get, which a stub
				// may stand in for.
				if on := s.of(sel.Recv()); on != sel.Recv() {
					if made, ok := types.LookupSelection(on, true, sel.Obj().Pkg(), x.Sel.Name); ok {
						info.local.Uses[x.Sel] = made.Obj()
						if sel.Kind() == types.MethodVal {
							info.local.Selections[x] = &made
						}
					}
				}
			}
		case *ast.Ident:
			if obj := view.def(x); obj != nil {
				info.local.Defs[x] = s.object(obj)
			}
			// The selector around a method's name has already resolved it.
			if obj := view.use(x); obj != nil && info.local.Uses[x] == nil {
				info.local.Uses[x] = s.object(obj)
			}
			if inst, ok := view.base.Instances[x]; ok {
				var args []types.Type
				for t := range inst.TypeArgs.Types() {
					args = append(args, s.of(t))
				}
				if info.local.args == nil {
					info.local.args = make(map[*ast.Ident][]types.Type)
				}
				info.local.args[x] = args
			}
		}
		e, ok := n.(ast.Expr)
		if !ok {
			continue
		}
		tv := view.value(e)
		if tv.Type == nil {
			continue
		}
		// Both f in f[T] and pkg.f in pkg.f[T] can still have
		// the declaration's signature. Use the selected instance.
		id, _ := e.(*ast.Ident)
		if sel, ok := e.(*ast.SelectorExpr); ok {
			id = sel.Sel
		}
		if inst, ok := view.base.Instances[id]; ok {
			tv.Type = inst.Type
		}
		tv.Type = s.of(tv.Type)
		if parameterIn(tv.Type) {
			return nil, "is a generic function with a struct or an interface type that names a type parameter, which a scenario check does not read yet"
		}
		info.local.Types[e] = tv
	}
	// The body declares the variables of the generic function, as the
	// origin's signature has them; an instantiated method's are copies.
	var recv *types.Var
	if r := origin.Recv(); r != nil {
		recv = s.variable(r)
	}
	sig := types.NewSignatureType(recv, nil, nil, s.tuple(origin.Params()), s.tuple(origin.Results()), origin.Variadic())
	// A variable the escape analysis found captured or unshared stays so.
	for old, v := range s.vars {
		if l.captured[old] {
			l.captured[v] = true
		}
		if l.variableOrigins == nil {
			l.variableOrigins = map[*types.Var]*types.Var{}
		}
		l.variableOrigins[v] = old
		if why, ok := l.unshared[old]; ok {
			l.unshared[v] = why
		}
	}
	inst := &instance{info: info, sig: sig, key: l.instanceLabel(args)}
	info.local.key = inst.key
	for _, lit := range literals {
		if l.literalInstances == nil {
			l.literalInstances = map[*ast.FuncLit][]*instance{}
		}
		body := *inst
		body.sig, _ = info.TypeOf(lit).(*types.Signature)
		l.literalInstances[lit] = append(l.literalInstances[lit], &body)
	}
	l.last = specialization{view, decl, args, inst}
	return inst, ""
}

// substitution replaces type parameters with type arguments. Its zero
// value resolves aliases for spelling a type argument instead.
type substitution struct {
	params *types.TypeParamList
	args   []types.Type
	vars   map[*types.Var]*types.Var
}

func newSubstitution(params *types.TypeParamList, args []types.Type) *substitution {
	return &substitution{params: params, args: args, vars: map[*types.Var]*types.Var{}}
}

// object gives the object o stands for in the instance: a new variable or
// field where its type names a type parameter, and o itself otherwise.
func (s *substitution) object(o types.Object) types.Object {
	if v, ok := o.(*types.Var); ok && (v.IsField() || v.Parent() == nil || v.Parent() != v.Pkg().Scope()) {
		return s.variable(v)
	}
	return o
}

// method selects fn on its receiver's concrete type, which names the stub
// that stands in for it. A plain function stays as it is.
func (s *substitution) method(fn *types.Func) *types.Func {
	recv := fn.Signature().Recv()
	if recv == nil {
		return fn
	}
	t := s.of(recv.Type())
	if t == recv.Type() {
		return fn
	}
	obj, _, _ := types.LookupFieldOrMethod(t, true, fn.Pkg(), fn.Name())
	if method, ok := obj.(*types.Func); ok {
		return method
	}
	return fn
}

// Each reference to a local or field must resolve to the same variable.
func (s *substitution) variable(v *types.Var) *types.Var {
	if _, basic := v.Type().(*types.Basic); basic {
		return v
	}
	if nv, ok := s.vars[v]; ok {
		return nv
	}
	t := s.of(v.Type())
	if t == v.Type() {
		return v
	}
	var nv *types.Var
	if v.IsField() {
		nv = types.NewField(v.Pos(), v.Pkg(), v.Name(), t, v.Embedded())
	} else {
		nv = types.NewParam(v.Pos(), v.Pkg(), v.Name(), t)
	}
	s.vars[v] = nv
	return nv
}

// of keeps the original type whenever all its components stay the same.
func (s *substitution) of(t types.Type) types.Type {
	if s.vars == nil {
		t = types.Unalias(t)
		if b, ok := t.(*types.Basic); ok && (b.Kind() == types.Byte || b.Kind() == types.Rune) {
			return types.Typ[b.Kind()]
		}
	} else if param, ok := t.(*types.TypeParam); ok {
		// A nested declaration may have a different parameter at this index.
		if i := param.Index(); i >= 0 && i < len(s.args) && s.params.At(i) == param {
			return s.args[i]
		}
		return t
	}
	switch u := t.(type) {
	case *types.Alias:
		base := types.Unalias(u)
		if to := s.of(base); to != base {
			return to
		}
	case *types.Pointer:
		if e := s.of(u.Elem()); e != u.Elem() {
			return types.NewPointer(e)
		}
	case *types.Slice:
		if e := s.of(u.Elem()); e != u.Elem() {
			return types.NewSlice(e)
		}
	case *types.Array:
		if e := s.of(u.Elem()); e != u.Elem() {
			return types.NewArray(e, u.Len())
		}
	case *types.Map:
		k, e := s.of(u.Key()), s.of(u.Elem())
		if k != u.Key() || e != u.Elem() {
			return types.NewMap(k, e)
		}
	case *types.Chan:
		if e := s.of(u.Elem()); e != u.Elem() {
			return types.NewChan(u.Dir(), e)
		}
	case *types.Signature:
		if s.vars != nil {
			params, results := s.tuple(u.Params()), s.tuple(u.Results())
			if params != u.Params() || results != u.Results() {
				return types.NewSignatureType(nil, nil, nil, params, results, u.Variadic())
			}
		}
	case *types.Tuple:
		if s.vars != nil {
			return s.tuple(u)
		}
	case *types.Named:
		args := u.TypeArgs()
		var updated []types.Type
		for i := range args.Len() {
			if a := s.of(args.At(i)); a != args.At(i) {
				if updated == nil {
					updated = slices.Collect(args.Types())
				}
				updated[i] = a
			}
		}
		if updated != nil {
			inst, _ := types.Instantiate(nil, u.Origin(), updated, false)
			return inst
		}
	}
	return t
}

// As in go/types, copy the list only when a substitution changes it.
func (s *substitution) tuple(t *types.Tuple) *types.Tuple {
	var vars []*types.Var
	for i := range t.Len() {
		if v := s.variable(t.At(i)); v != t.At(i) {
			if vars == nil {
				vars = slices.Collect(t.Variables())
			}
			vars[i] = v
		}
	}
	if vars == nil {
		return t
	}
	return types.NewTuple(vars...)
}

// parameterIn reports a type that still names a type parameter.
func parameterIn(t types.Type) bool {
	_, basic := t.(*types.Basic)
	return !basic && holdsParameter(t, false, map[types.Type]bool{})
}

// For a size check, also follow named types stored inline. A local
// declaration like type payload struct{ V T } has no type arguments but
// needs T's size. A type first reached through a pointer may occur again
// by value, so only an inline visit covers both the name and the layout.
func holdsParameter(t types.Type, inline bool, seen map[types.Type]bool) bool {
	switch t.(type) {
	case *types.Basic:
		return false
	case *types.TypeParam:
		return true
	case *types.Alias:
		return holdsParameter(types.Unalias(t), inline, seen)
	}
	if checked, ok := seen[t]; ok && (checked || !inline) {
		return false
	}
	seen[t] = inline
	switch u := t.(type) {
	case *types.Tuple:
		for v := range u.Variables() {
			if holdsParameter(v.Type(), false, seen) {
				return true
			}
		}
	case *types.Signature:
		return holdsParameter(u.Params(), false, seen) || holdsParameter(u.Results(), false, seen)
	case *types.Interface:
		for m := range u.Methods() {
			if holdsParameter(m.Type(), false, seen) {
				return true
			}
		}
	case *types.Named:
		for a := range u.TypeArgs().Types() {
			if holdsParameter(a, false, seen) {
				return true
			}
		}
		return inline && holdsParameter(u.Underlying(), true, seen)
	case *types.Struct, *types.Array:
		return anyComponent(t, nil, func(part types.Type) bool { return holdsParameter(part, inline, seen) })
	default:
		return anyComponent(t, nil, func(part types.Type) bool { return holdsParameter(part, false, seen) })
	}
	return false
}

// ownInstance reports an instance of a generic type of the package, or of
// a library type the check holds field by field, whose
// type arguments name no type parameter, as cache[string]: its fields and
// methods have those arguments in place of the parameters, so the model
// reads it as it reads any struct of the package, under a name of its own.
func (l *lowerer) ownInstance(named *types.Named) bool {
	if named.TypeArgs().Len() == 0 {
		return false
	}
	if p := named.Obj().Pkg(); p != l.home.Pkg && !l.opened(named) && (l.p == nil || !l.p.follows || !l.sealedScalar(named)) {
		return false
	}
	for a := range named.TypeArgs().Types() {
		if parameterIn(a) {
			return false
		}
	}
	return true
}

// receiverArgs gives the type arguments of the instance that declares the
// method a call is made on, or nil. The receiver's type is read as the
// body being read has it, so a method a generic method calls on its own
// receiver takes that body's arguments, and a method promoted from an
// embedded instance takes the embedded instance's.
func (l *lowerer) receiverArgs(call *ast.CallExpr) []types.Type {
	fun, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return nil
	}
	recv := l.info.TypeOf(fun.X)
	if recv == nil {
		if sel := l.selection(fun); sel != nil {
			recv = sel.Recv()
		}
	}
	if recv == nil {
		return nil
	}
	obj, _, _ := types.LookupFieldOrMethod(recv, true, l.pkg.Pkg, fun.Sel.Name)
	fn, ok := obj.(*types.Func)
	if !ok || fn.Signature().Recv() == nil {
		return nil
	}
	return receiverTypeArgs(fn.Signature().Recv())
}

func receiverTypeArgs(recv *types.Var) []types.Type {
	declaring, _ := receiverOf(recv)
	if named, ok := types.Unalias(declaring).(*types.Named); ok {
		return slices.Collect(named.TypeArgs().Types())
	}
	return nil
}

// throughParameter reports a selection made on a value whose type is a
// type parameter, or a pointer to one, whose fields and methods are the
// type argument's.
func throughParameter(t types.Type) bool {
	if p, ok := types.Unalias(t).(*types.Pointer); ok {
		t = p.Elem()
	}
	_, ok := types.Unalias(t).(*types.TypeParam)
	return ok
}

// A type argument has one spelling. Resolve aliases throughout containers
// and let go/types handle qualification and precedence.
func typeArguments(args iter.Seq[types.Type], q types.Qualifier, sep string) string {
	var canonical substitution
	var buf bytes.Buffer
	for arg := range args {
		if buf.Len() > 0 {
			buf.WriteString(sep)
		}
		types.WriteType(&buf, canonical.of(arg), q)
	}
	return buf.String()
}

// literalInstance gives the literal its enclosing call's substitutions,
// including the new variables that hold the captured objects.
func (l *lowerer) literalInstance(lit *ast.FuncLit) *instance {
	// A synthetic method call can add argument types inside this body.
	for scope := l.info.local; scope != nil; scope = scope.parent {
		for _, inst := range l.literalInstances[lit] {
			if inst.info.local == scope {
				return inst
			}
		}
		if scope.Defs != nil { // Reached the enclosing generic declaration.
			break
		}
	}
	return nil
}
