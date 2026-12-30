package extract

import (
	"go/ast"
	"go/types"
)

// A typeView shares the package's immutable type check. Specializing a
// generic function adds only its own body. Keep its caller's bindings
// reachable because a callback can refer to the caller's expressions,
// even after the caller returns.
type typeView struct {
	base  *types.Info
	local *typeScope
}

type typeScope struct {
	parent *typeScope
	types.Info
	args map[*ast.Ident][]types.Type // type arguments of nested calls
	// key labels the type arguments of the body, or is "" for a scope that
	// only adds synthetic arguments.
	key string
}

func (l *lowerer) useTypes(info typeView) func() {
	previous, pkg := l.info, l.pkg
	l.info = info
	if info.base == l.home.Info {
		l.pkg = l.home
	} else if p, ok := l.checked[info.base]; ok {
		l.pkg = l.packages[p]
	}
	return func() { l.info, l.pkg = previous, pkg }
}

// instanceKey labels the type arguments of the body being read, or gives ""
// for one that has none.
func (v typeView) instanceKey() string {
	for s := v.local; s != nil; s = s.parent {
		if s.key != "" {
			return s.key
		}
	}
	return ""
}

func (v typeView) TypeOf(e ast.Expr) types.Type {
	for s := v.local; s != nil; s = s.parent {
		if t := s.TypeOf(e); t != nil {
			return t
		}
	}
	return v.base.TypeOf(e)
}

func (v typeView) ObjectOf(id *ast.Ident) types.Object {
	for s := v.local; s != nil; s = s.parent {
		if o := s.ObjectOf(id); o != nil {
			return o
		}
	}
	return v.base.ObjectOf(id)
}

func (v typeView) value(e ast.Expr) types.TypeAndValue {
	for s := v.local; s != nil; s = s.parent {
		if tv, ok := s.Types[e]; ok {
			return tv
		}
	}
	return v.base.Types[e]
}

func (v typeView) use(id *ast.Ident) types.Object {
	for s := v.local; s != nil; s = s.parent {
		if o := s.Uses[id]; o != nil {
			return o
		}
	}
	return v.base.Uses[id]
}

func (v typeView) def(id *ast.Ident) types.Object {
	for s := v.local; s != nil; s = s.parent {
		if o := s.Defs[id]; o != nil {
			return o
		}
	}
	return v.base.Defs[id]
}

// names matches the declaration as well as uses of a local variable.
func (v typeView) names(e ast.Expr, local *types.Var) bool {
	id, ok := ast.Unparen(e).(*ast.Ident)
	return ok && v.ObjectOf(id) == local
}

func (v typeView) references(n ast.Node, obj types.Object) bool {
	for node := range ast.Preorder(n) {
		if id, ok := node.(*ast.Ident); ok && v.use(id) == obj {
			return true
		}
	}
	return false
}
