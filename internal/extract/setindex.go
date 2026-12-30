package extract

import (
	"go/ast"
	"go/types"

	"go.kenn.io/go2tla/internal/process"
)

// A call supplies a parameter just as an assignment supplies a local.
// Keep both in syntax order so the first unknown source is deterministic.
// A stub replaces argument sites only. Stores inside the body still count.
type setSite struct {
	value          ast.Expr
	result         int // -1 for a single value, otherwise the result of a call
	argument, test bool
	// over is set for the variable a range gives each element of the slice
	// value.
	over bool
}

type setIndex struct {
	sets    map[*types.Var][]setSite
	literal map[*types.Var]bool // parameters whose callers are unknown
}

func (x *setIndex) set(obj types.Object, s setSite) {
	if v, ok := obj.(*types.Var); ok && v != nil && callbackType(v.Type()) {
		x.sets[v] = append(x.sets[v], s)
	}
}

// Index the syntax once. Generic substitutions change the types of a
// callback and its arguments, but the same expressions still supply it.
// The lowerer resolves the expressions in the instance making the call.
func (pkg Package) buildSetIndex() *setIndex {
	b := setBuilder{
		pkg:      pkg,
		setIndex: &setIndex{sets: map[*types.Var][]setSite{}},
		methods:  map[*types.Func][]*types.Func{},
	}
	for _, f := range pkg.Files {
		b.test = pkg.testFile(f)
		ast.Walk(&b, f)
	}
	return b.setIndex
}

type setBuilder struct {
	*setIndex
	pkg     Package
	test    bool
	methods map[*types.Func][]*types.Func // possible targets of each interface method
}

func (x *setBuilder) Visit(node ast.Node) ast.Visitor {
	info := x.pkg.Info
	switch n := node.(type) {
	case *ast.Ident, *ast.BasicLit, *ast.CommentGroup, *ast.ImportSpec:
		return nil
	case *ast.AssignStmt, *ast.ValueSpec:
		for b := range process.Bindings(n) {
			if b.Src != nil {
				x.set(info.ObjectOf(referencedName(b.Dst)), setSite{value: b.Src, result: b.Result, test: x.test})
			}
		}
	case *ast.RangeStmt:
		over := n.X
		if s, ok := backwardOf(typeView{base: info}, over); ok {
			over = s
		}
		if t := info.TypeOf(over); n.Value != nil && t != nil && functionSlice(t) {
			x.set(info.ObjectOf(referencedName(n.Value)), setSite{value: over, result: -1, over: true, test: x.test})
		}
	case *ast.KeyValueExpr:
		if id, ok := n.Key.(*ast.Ident); ok {
			x.set(info.Uses[id], setSite{value: n.Value, result: -1, test: x.test})
		}
	case *ast.CompositeLit:
		if len(n.Elts) == 0 {
			break
		}
		if _, keyed := n.Elts[0].(*ast.KeyValueExpr); keyed {
			break
		}
		if t := info.TypeOf(n); t != nil {
			st, ok := t.Underlying().(*types.Struct)
			if !ok {
				break
			}
			for i, elt := range n.Elts[:min(len(n.Elts), st.NumFields())] {
				x.set(st.Field(i), setSite{value: elt, result: -1, test: x.test})
			}
		}
	case *ast.CallExpr:
		x.pass(n)
	case *ast.FuncLit:
		if sig, ok := info.TypeOf(n).(*types.Signature); ok {
			for v := range sig.Params().Variables() {
				if !callbackType(v.Type()) {
					continue
				}
				if x.literal == nil {
					x.literal = make(map[*types.Var]bool)
				}
				x.literal[v] = true
			}
		}
	}
	return x
}

func (x *setBuilder) pass(n *ast.CallExpr) {
	pkg := x.pkg
	if len(n.Args) == 0 {
		return
	}
	fun := unindexed(n.Fun)
	fn, _ := pkg.Info.Uses[referencedName(fun)].(*types.Func)
	if fn == nil {
		return
	}
	fn = fn.Origin()
	args := n.Args
	if sel, ok := fun.(*ast.SelectorExpr); ok {
		if m := pkg.Info.Selections[sel]; m != nil && m.Kind() == types.MethodExpr {
			args = args[1:] // The receiver is explicit in T.M(receiver, args...).
		}
	}
	own := pkg.decls[fn] != nil
	recv := fn.Signature().Recv()
	if !own && (recv == nil || !types.IsInterface(recv.Type())) {
		return
	}
	inner, _ := (typeView{base: pkg.Info}).spread(args)
	params := fn.Signature().Params()
	for i := range params.Len() {
		param := params.At(i)
		if !callbackType(param.Type()) || fn.Signature().Variadic() && i == params.Len()-1 && !n.Ellipsis.IsValid() {
			continue
		}
		site := setSite{argument: true, result: -1}
		if inner != nil {
			site.value, site.result = inner, i
		} else if i < len(args) {
			site.value = args[i]
		} else {
			return
		}
		if own {
			x.sets[param] = append(x.sets[param], site)
			continue
		}
		targets, ok := x.methods[fn]
		if !ok {
			targets = pkg.callbackMethods(fn)
			x.methods[fn] = targets
		}
		for _, method := range targets {
			if params := method.Signature().Params(); i < params.Len() {
				x.set(params.At(i), site)
			}
		}
	}
}

// A generic parameter may be instantiated with a function. Keep unknown
// types too, so a partial type check cannot hide an unresolved source.
func callbackType(t types.Type) bool {
	return t == nil || t == types.Typ[types.Invalid] || callableSig(t) != nil || types.IsInterface(t) || functionSlice(t)
}

// functionSlice reports a slice of functions.
func functionSlice(t types.Type) bool {
	s, ok := t.Underlying().(*types.Slice)
	return ok && callableSig(s.Elem()) != nil
}

// A bound interface call supplies the corresponding parameter of every
// method that can implement it, including methods on pointer receivers.
func (pkg Package) callbackMethods(fn *types.Func) []*types.Func {
	iface := fn.Signature().Recv().Type().Underlying().(*types.Interface)
	var methods []*types.Func
	for method := range pkg.decls {
		if method.Name() != fn.Name() || method.Signature().Recv() == nil {
			continue
		}
		recv := method.Signature().Recv().Type()
		if types.Implements(recv, iface) || types.Implements(types.NewPointer(recv), iface) {
			methods = append(methods, method)
		}
	}
	return methods
}
