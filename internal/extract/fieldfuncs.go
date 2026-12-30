package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"strings"
)

// A function of the module may call a function it holds in a field, as a
// store calls os.RemoveAll through a field its tests replace. The write
// test reads such a call as a call of each function the field's package
// stores there, where it can see every store: the field is unexported,
// so only its package names it, and each use of it in that package is a
// call, a test against nil, or a store of a top-level function or a
// closure. A function of a library is judged by the outside call policy.
// A function of the module and a closure must be selfContained: one that
// reached a variable of a package, called back into the module or wrote
// what it captured could change what the scenario holds where the check
// does not look. What the call gives one is tested as the write test
// tests a callee.

// fieldValue is one function a package stores into a field: a top-level
// function, or a closure in that package.
type fieldValue struct {
	fn  *types.Func
	lit *ast.FuncLit
}

// funcField gives the field of a func type that fun, the callee of a
// call, reads, or nil.
func funcField(info *types.Info, fun ast.Expr) *types.Var {
	f := selectedField(info, fun)
	if f == nil {
		return nil
	}
	if _, ok := f.Type().Underlying().(*types.Signature); !ok {
		return nil
	}
	return f
}

// packageSyntax gives the files of pkg, as the view the write test reads
// its bodies in, with their types, or nil.
func (l *lowerer) packageSyntax(pkg *types.Package) ([]*ast.File, typeView) {
	if pkg == l.home.Pkg {
		return l.home.Files, typeView{base: l.home.Info}
	}
	p := l.pkg.Source[pkg]
	if p == nil || p.Fset != l.pkg.Fset || p.Types != pkg || p.TypesInfo == nil || len(p.Errors) != 0 {
		if p != nil && p.TypesInfo == nil && len(p.CompiledGoFiles) != 0 && l.pkg.Need != nil {
			l.pkg.Need(pkg)
		}
		return nil, typeView{}
	}
	return p.Syntax, typeView{base: p.TypesInfo}
}

// packageMember finds what pkg declares as name. Export data leaves out an
// unexported name that nothing exported mentions, so a miss asks for the
// package's source.
func (l *lowerer) packageMember(pkg *types.Package, name string) types.Object {
	obj := pkg.Scope().Lookup(name)
	if obj == nil {
		l.packageSyntax(pkg)
	}
	return obj
}

// fieldValues gives every function the package stores into f. A nil
// result means the field may be nil or the check cannot see every store.
func (c *certifier) fieldValues(b *body, f *types.Var) []fieldValue {
	if f == nil || f.Exported() || f.Pkg() != b.pkg {
		return nil
	}
	f = f.Origin()
	if set, ok := c.fields[f]; ok {
		return set
	}
	set := c.readFieldValues(b, f)
	if c.fields == nil {
		c.fields = map[*types.Var][]fieldValue{}
	}
	c.fields[f] = set
	return set
}

func (c *certifier) readFieldValues(b *body, f *types.Var) []fieldValue {
	files, info := c.l.packageSyntax(b.pkg)
	if files == nil || info != b.info {
		return nil
	}
	// Another package may construct a zero value of an exported type.
	owner := fieldOwner(b.pkg, f)
	if owner == nil || owner.Obj().Exported() {
		return nil
	}
	// isOwner reports the field's struct type, or an instance of it.
	isOwner := func(t types.Type) bool {
		named, isNamed := types.Unalias(t).(*types.Named)
		return isNamed && named.Origin() == owner
	}
	var values []fieldValue
	ok := true
	stored := func(e ast.Expr) {
		if lit, isLit := ast.Unparen(e).(*ast.FuncLit); isLit {
			values = append(values, fieldValue{lit: lit})
			return
		}
		// Only a top-level function, used as declared, can be followed.
		fn, _ := packageObject(info.base, e).(*types.Func)
		if _, generic := info.base.Instances[referencedName(e)]; fn == nil || generic || fn.Signature().Recv() != nil {
			ok = false
			return
		}
		values = append(values, fieldValue{fn: fn})
	}
	for _, file := range files {
		// A test may build a value its package never does.
		test := strings.HasSuffix(b.fset.Position(file.Pos()).Filename, "_test.go")
		ast.PreorderStack(file, nil, func(n ast.Node, stack []ast.Node) bool {
			if !ok {
				return false
			}
			switch x := n.(type) {
			case *ast.CompositeLit:
				// An element of a literal of pointers that leaves out its
				// type, as []*T{{...}}, has the pointer's type.
				t := coreOf(info.TypeOf(x)).Underlying()
				if p, isPtr := t.(*types.Pointer); isPtr {
					t = coreOf(p.Elem()).Underlying()
				}
				st, isStruct := t.(*types.Struct)
				if !isStruct {
					break
				}
				for i := range st.NumFields() {
					if st.Field(i).Origin() != f {
						continue
					}
					set := false
					for k, elt := range x.Elts {
						if field, value := literalField(info, st, k, elt); field == st.Field(i) {
							stored(value)
							set = true
						}
					}
					if !set && !test {
						ok = false
					}
				}
			case *ast.CallExpr:
				// new(T) makes one whose field is nil.
				if !test && len(x.Args) == 1 && info.value(x.Args[0]).IsType() && builtinName(info.base, x.Fun) == "new" && isOwner(info.TypeOf(x.Args[0])) {
					ok = false
				}
			case *ast.ValueSpec:
				// var x T holds one whose field is nil.
				if !test && x.Type != nil && isOwner(info.TypeOf(x.Type)) {
					ok = false
				}
			case *ast.FuncType:
				// A named result of type T starts as its zero value.
				if !test && x.Results != nil {
					for _, field := range x.Results.List {
						if len(field.Names) > 0 && isOwner(info.TypeOf(field.Type)) {
							ok = false
						}
					}
				}
			case *ast.SelectorExpr:
				if field := selectedField(info.base, x); field != nil && field.Origin() == f && !fieldUse(stack, x, stored) {
					ok = false
				}
			case ast.Expr:
				// T held by value in another type, as a field, an embedded
				// field, an element of an array, a slice, a map or a
				// channel, a type argument, or a named result, may be its
				// zero value: make([]T, n), a missing key or a closed
				// channel gives one.
				if !test && info.value(x).IsType() && !isOwner(info.TypeOf(x)) && holdsByValue(info.TypeOf(x), isOwner, map[types.Type]bool{}) {
					ok = false
				}
			}
			return ok
		})
		if !ok {
			return nil
		}
	}
	return values
}

// fieldOwner gives the type of pkg whose struct declares the field f, or
// nil.
func fieldOwner(pkg *types.Package, f *types.Var) *types.Named {
	for named := range concreteTypes(pkg) {
		st, ok := named.Underlying().(*types.Struct)
		if !ok {
			continue
		}
		for field := range st.Fields() {
			if field.Origin() == f {
				return named
			}
		}
	}
	return nil
}

// holdsByValue reports a type that holds a value isOwner accepts by
// value: as a field or an embedded field of a struct, an element of an
// array, a slice, a map or a channel, a key of a map, or a type argument.
// A pointer holds none.
func holdsByValue(t types.Type, isOwner func(types.Type) bool, seen map[types.Type]bool) bool {
	if t == nil || seen[t] {
		return false
	}
	seen[t] = true
	if isOwner(t) {
		return true
	}
	switch u := types.Unalias(t).(type) {
	case *types.Pointer:
		return false
	case *types.Named:
		for arg := range u.TypeArgs().Types() {
			if holdsByValue(arg, isOwner, seen) {
				return true
			}
		}
		return false
	default:
		return anyComponent(u, nil, func(part types.Type) bool {
			return holdsByValue(part, isOwner, seen)
		})
	}
}

// fieldUse reports a use of the field sel names, with the nodes around it
// in stack, that the test can see the whole of: a call of it, a test of
// it against nil, or a store into it, whose value it gives stored.
func fieldUse(stack []ast.Node, sel *ast.SelectorExpr, stored func(ast.Expr)) bool {
	var e ast.Expr = sel
	k := len(stack) - 1
	for ; k >= 0; k-- {
		p, isParen := stack[k].(*ast.ParenExpr)
		if !isParen {
			break
		}
		e = p
	}
	if k < 0 {
		return false
	}
	switch p := stack[k].(type) {
	case *ast.CallExpr:
		return p.Fun == e
	case *ast.BinaryExpr:
		if p.Op != token.EQL && p.Op != token.NEQ {
			return false
		}
		other := p.X
		if other == e {
			other = p.Y
		}
		id, isID := ast.Unparen(other).(*ast.Ident)
		return isID && id.Name == "nil"
	case *ast.AssignStmt:
		if p.Tok != token.ASSIGN || len(p.Lhs) != len(p.Rhs) {
			return false
		}
		for i, lhs := range p.Lhs {
			if lhs == e {
				stored(p.Rhs[i])
				return true
			}
		}
	}
	return false
}

// fieldCall gives the possible callees if they are all contained and
// the arguments carry no code of the module into the call. fieldPassed
// also checks each argument against the library's policy.
func (r *typedReader) fieldCall(f *types.Var, call *ast.CallExpr) []fieldValue {
	values := r.c.fieldValues(r.b, f)
	for _, v := range values {
		if !r.c.contained(r.b, v) {
			return nil
		}
	}
	if values == nil || !r.plainArgs(call) {
		return nil
	}
	return values
}

// library reports a function of a library outside the module.
func (v fieldValue) library(c *certifier) bool {
	return v.lit == nil && (v.fn.Pkg() == nil || !c.within(v.fn.Pkg().Path()))
}

// contained reports a function a field of b's package holds that runs
// nothing the check must follow: a function of a library the policy
// reads as it reads any call, or a selfContained closure or function of
// the module.
func (c *certifier) contained(b *body, v fieldValue) bool {
	if v.lit != nil {
		return containment{info: b.info, home: b.pkg, inModule: c.within}.selfContained(v.lit.Type, v.lit.Body, v.lit.Pos(), v.lit.End())
	}
	if v.library(c) {
		return libraryField(v.fn)
	}
	fb, _ := c.l.bodyOf(v.fn)
	return fb != nil && containment{info: fb.info, home: fb.pkg, inModule: c.within}.selfContained(fb.decl.Type, fb.decl.Body, fb.decl.Pos(), fb.decl.End())
}

// libraryField reports a function of a library a field may hold: none
// that stops the program, of sync or sync/atomic, which may wait, of
// reflect, a decoder, or one that takes a func, which it may run.
func libraryField(fn *types.Func) bool {
	if fn.Pkg() == nil || stopsProgram(fn.Pkg().Path(), fn.Name()) || blocksRead(fn.Pkg().Path(), fn.Name()) {
		return false
	}
	for v := range fn.Signature().Params().Variables() {
		if _, isFunc := v.Type().Underlying().(*types.Signature); isFunc {
			return false
		}
	}
	return true
}

// plainArgs reports a call each of whose arguments is of a type that can
// carry no code of the module: no func, no channel, no interface but a
// context, and no type of the module with methods, at any depth, each
// result of a call passed on whole included.
func (r *typedReader) plainArgs(call *ast.CallExpr) bool {
	for _, arg := range call.Args {
		if dispatches(r.b.info.TypeOf(arg), r.c.within) {
			return false
		}
	}
	return true
}

// dispatches reports a type that is, or holds at any depth, a func, a
// channel, an interface other than a context, or a type of the module
// with methods.
func dispatches(t types.Type, inModule func(string) bool) bool {
	// Results passed on whole, as f(g()).
	if tuple, ok := t.(*types.Tuple); ok {
		for v := range tuple.Variables() {
			if dispatches(v.Type(), inModule) {
				return true
			}
		}
		return false
	}
	return t == nil || anyReachable(t, nil, func(t types.Type) bool {
		switch t.Underlying().(type) {
		case *types.Interface:
			// A context is the library's. An error may be one of the module's.
			return !isContext(t)
		case *types.Signature, *types.Chan:
			return true
		}
		named, _ := types.Unalias(t).(*types.Named)
		return moduleMethods(named, inModule)
	})
}

// fieldPassed is passed for a call of a function held in the field f,
// given a tracked value of type t at index. A library's function takes
// it as the policy takes what a call outside the package is given. A
// function of the module or a closure may write it, or keep it where the
// check does not look, so it is given nothing tracked.
func (r *typedReader) fieldPassed(f *types.Var, call *ast.CallExpr, index int, t types.Type) (follow, ok bool) {
	values := r.fieldCall(f, call)
	if values == nil {
		return false, false
	}
	for _, v := range values {
		if !v.library(r.c) {
			return false, false
		}
		if _, ok := r.outside(v.fn, call, index, t); !ok {
			return false, false
		}
	}
	return resultsAliasRoot(f.Type().Underlying().(*types.Signature), t), true
}
