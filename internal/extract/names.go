package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"iter"

	"go.kenn.io/go2tla/internal/process"
)

// referencedName is the name resolved by go/types in f, pkg.F or x.M.
// Callers that support explicit type arguments strip them with unindexed.
func referencedName(e ast.Expr) *ast.Ident {
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident:
		return x
	case *ast.SelectorExpr:
		return x.Sel
	}
	return nil
}

// functionOf resolves a function or method named by an expression.
func (l *lowerer) functionOf(expr ast.Expr) *types.Func {
	fn, _ := l.info.use(referencedName(expr)).(*types.Func)
	return fn
}

// callTarget returns the object whose parameters line up with the arguments
// and the expression that may contribute additional state. A bound method
// carries its receiver, a function value its captures. A method expression
// takes an explicit receiver and cannot be followed as an ordinary call.
func callTarget(info *types.Info, fun ast.Expr) (types.Object, ast.Expr) {
	switch x := unindexed(fun).(type) {
	case *ast.Ident:
		switch obj := info.Uses[x].(type) {
		case *types.Func, *types.Builtin:
			return obj, nil
		}
	case *ast.SelectorExpr:
		sel := info.Selections[x]
		switch {
		case sel == nil:
			// A qualified name. Only a package function is a direct call.
			if fn, ok := info.Uses[x.Sel].(*types.Func); ok {
				return fn, nil
			}
			return nil, nil
		case sel.Kind() == types.MethodVal:
			return sel.Obj(), x.X
		}
	}
	return nil, fun
}

// builtinName excludes declarations that shadow a built-in.
func builtinName(info *types.Info, fun ast.Expr) string {
	if id, ok := ast.Unparen(fun).(*ast.Ident); ok {
		if b, ok := info.Uses[id].(*types.Builtin); ok {
			return b.Name()
		}
	}
	return ""
}

// packageObject resolves an identifier or a qualified name, excluding
// methods and fields. A bare identifier may also refer to a built-in.
func packageObject(info *types.Info, fun ast.Expr) types.Object {
	fun = ast.Unparen(fun)
	if sel, ok := fun.(*ast.SelectorExpr); ok && info.Selections[sel] != nil {
		return nil
	}
	return info.Uses[referencedName(fun)]
}

// selectedField gives the field e selects, or nil.
func selectedField(info *types.Info, e ast.Expr) *types.Var {
	sel, ok := ast.Unparen(e).(*ast.SelectorExpr)
	if !ok {
		return nil
	}
	s := info.Selections[sel]
	if s == nil || s.Kind() != types.FieldVal {
		return nil
	}
	f, _ := s.Obj().(*types.Var)
	return f
}

// literalPath gives the fields from st to the one that the element at i of a
// literal of st sets, and the value it is given, for T{X: v} and T{v}. The
// path has more than one field where the key names a field an embedded struct
// promotes, as target{generation: 7} does for a lease target embeds. Go
// allows no embedded pointer on the way. The path is nil where the type check
// did not resolve the field.
func literalPath(info typeView, st *types.Struct, i int, elt ast.Expr) ([]*types.Var, ast.Expr) {
	pair, ok := elt.(*ast.KeyValueExpr)
	if !ok {
		if i < st.NumFields() {
			return []*types.Var{st.Field(i)}, elt
		}
		return nil, elt
	}
	key, _ := pair.Key.(*ast.Ident)
	field, ok := info.use(key).(*types.Var)
	if !ok {
		return nil, pair.Value
	}
	// The package of the field resolves a name that is not exported, also
	// where the literal is in a library's source.
	_, index, _ := types.LookupFieldOrMethod(st, false, field.Pkg(), field.Name())
	var path []*types.Var
	for n, at := range index {
		if n > 0 {
			if st, ok = path[n-1].Type().Underlying().(*types.Struct); !ok {
				return nil, pair.Value
			}
		}
		path = append(path, st.Field(at))
	}
	return path, pair.Value
}

// literalField gives the last field of literalPath, or nil. The field's
// declared type can differ from the type of the value, as for interface
// fields.
func literalField(info typeView, st *types.Struct, i int, elt ast.Expr) (*types.Var, ast.Expr) {
	path, value := literalPath(info, st, i, elt)
	if len(path) == 0 {
		return nil, value
	}
	return path[len(path)-1], value
}

// declaredWith resolves one-to-one declarations. A bare var has a
// known zero value, a range or a multi-result initializer has no single
// expression for the declared variable.
func declaredWith(id *ast.Ident, parent ast.Node) (ast.Expr, bool) {
	if a, ok := parent.(*ast.AssignStmt); ok && a.Tok != token.DEFINE {
		return nil, false
	}
	for b := range process.Bindings(parent) {
		if b.Dst == id && b.Result < 0 {
			return b.Src, true
		}
	}
	return nil, false
}

// unindexed gives the function a call names without its type arguments,
// as fill for fill[int](xs).
func unindexed(fun ast.Expr) ast.Expr {
	switch x := ast.Unparen(fun).(type) {
	case *ast.IndexExpr:
		return ast.Unparen(x.X)
	case *ast.IndexListExpr:
		return ast.Unparen(x.X)
	}
	return ast.Unparen(fun)
}

// concreteTypes visits a package's defined non-interface types once in
// name order. Each caller judges generic declarations according to the
// methods a particular instance could have.
func concreteTypes(pkg *types.Package) iter.Seq[*types.Named] {
	return func(yield func(*types.Named) bool) {
		scope := pkg.Scope()
		for _, name := range scope.Names() {
			tn, ok := scope.Lookup(name).(*types.TypeName)
			if !ok || tn.IsAlias() {
				continue
			}
			if t, ok := tn.Type().(*types.Named); ok && !types.IsInterface(t) && !yield(t) {
				return
			}
		}
	}
}

// Visit imports breadth first, pruning whole subtrees outside within.
// Two type checks can see different declarations at the same import path.
// Follow both views, and keep the closest one first for name lookup.
func reachablePackages(within func(string) bool, roots ...*types.Package) iter.Seq[*types.Package] {
	return func(yield func(*types.Package) bool) {
		seen := map[*types.Package]bool{}
		var queue []*types.Package
		visit := func(p *types.Package) bool {
			if p == nil || seen[p] || within != nil && !within(p.Path()) {
				return true
			}
			seen[p] = true
			queue = append(queue, p)
			return yield(p)
		}
		for _, root := range roots {
			if !visit(root) {
				return
			}
		}
		for i := 0; i < len(queue); i++ {
			for _, p := range queue[i].Imports() {
				if !visit(p) {
					return
				}
			}
		}
	}
}

func directImport(pkg *types.Package, path string) *types.Package {
	for _, p := range pkg.Imports() {
		if p != nil && p.Path() == path {
			return p
		}
	}
	return nil
}

// An import omitted from export data may still be reachable through
// another package. Most lookups need only the direct imports.
func importedFrom(from *types.Package, path string) *types.Package {
	if from == nil || from.Path() == path {
		return from
	}
	if p := directImport(from, path); p != nil {
		return p
	}
	for p := range reachablePackages(nil, from) {
		if p.Path() == path {
			return p
		}
	}
	return nil
}
