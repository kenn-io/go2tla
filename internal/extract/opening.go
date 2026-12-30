package extract

import (
	"go/ast"
	"go/types"
	"slices"
	"sync"
)

// The check holds a struct of a library that shows no field as a value it
// cannot look into, and a pointer to one as an identity. A followed body
// reads its fields, so the type needs the representation a struct of the
// scenario's package has: a record in the heap. A type has one
// representation in a scenario. The packages of an opening keep every type
// they declare field by field, and every function that takes or returns one
// of those types must be followed, get a stub or refuse the check.
type opening struct {
	// entries are the functions and methods the scenario may call, as
	// path.New and path.Cache.Add.
	entries []string
	// fixed are the entries that must be given constants, as a capacity.
	fixed []string
	// packages are the packages whose bodies those reach.
	packages []string
}

const lruPath = "github.com/hashicorp/golang-lru/v2"

// openings lists the libraries whose bodies the check follows into the heap.
var openings = []opening{{
	entries:  []string{lruPath + ".New", lruPath + ".Cache.Add", lruPath + ".Cache.Get"},
	fixed:    []string{lruPath + ".New"},
	packages: []string{lruPath, lruPath + "/simplelru", lruPath + "/internal"},
}}

// opensPackage reports a package of an opening of this scenario.
func (l *lowerer) opensPackage(p *types.Package) bool {
	return l.p != nil && p != nil && slices.ContainsFunc(l.p.openings, func(o opening) bool {
		return slices.Contains(o.packages, p.Path())
	})
}

// opened reports a type held field by field though a library declares it:
// one of a package of an opening. Its type arguments are booleans, integers
// and strings, which hold nothing of the scenario's.
func (l *lowerer) opened(t types.Type) bool {
	named, ok := types.Unalias(t).(*types.Named)
	return ok && l.opensPackage(named.Obj().Pkg()) && scalars(named.TypeArgs().Types())
}

func scalars(args func(func(types.Type) bool)) bool {
	for a := range args {
		if leafScalar(a) == 0 {
			return false
		}
	}
	return true
}

// ownPackage reports a package whose types the model reads as it reads the
// scenario's own.
func (l *lowerer) ownPackage(p *types.Package) bool {
	return p == l.home.Pkg || l.opensPackage(p)
}

// opens reports a function or a method an opening lets the scenario call
// with these type arguments.
func (l *lowerer) opens(fn *types.Func, args []types.Type) bool {
	return l.p != nil && scalars(slices.Values(args)) && slices.ContainsFunc(l.p.openings, func(o opening) bool {
		return slices.Contains(o.entries, entryName(fn))
	})
}

// entryName names a function or method as the lists of an opening do.
func entryName(fn *types.Func) string {
	name := packagePath(fn.Pkg()) + "."
	if recv := fn.Origin().Signature().Recv(); recv != nil {
		of, _ := receiverOf(recv)
		if named, ok := types.Unalias(of).(*types.Named); ok {
			name += named.Obj().Name() + "."
		}
	}
	return name + fn.Name()
}

// entryArgs says why the scenario cannot pass call's arguments to an entry
// of an opening, or "".
func (l *lowerer) entryArgs(call *ast.CallExpr, fn *types.Func) string {
	fixed := slices.ContainsFunc(l.p.openings, func(o opening) bool { return slices.Contains(o.fixed, entryName(fn)) })
	for _, arg := range call.Args {
		tv := l.info.value(arg)
		if fixed && tv.Value == nil && !tv.IsNil() {
			return types.ExprString(arg) + " is not a constant, and the check reads " + l.calleeName(fn) + " for one size at a time: write the number in the call, or give the call a stub"
		}
		if isFunc(tv.Type) && !tv.IsNil() {
			return types.ExprString(arg) + " is a callback, which the check does not follow into a library: pass nil, or give the call a stub"
		}
	}
	return ""
}

// holdsOpened reports a type that names an opened one.
func (l *lowerer) holdsOpened(t types.Type) bool {
	if l.p == nil || len(l.p.openings) == 0 {
		return false
	}
	seen := map[types.Type]bool{}
	var holds func(t types.Type) bool
	holds = func(t types.Type) bool {
		if t == nil || seen[t] {
			return false
		}
		seen[t] = true
		if named, ok := types.Unalias(t).(*types.Named); ok {
			if l.opened(named) {
				return true
			}
			for a := range named.TypeArgs().Types() {
				if holds(a) {
					return true
				}
			}
		}
		if tuple, ok := t.(*types.Tuple); ok {
			for v := range tuple.Variables() {
				if holds(v.Type()) {
					return true
				}
			}
			return false
		}
		return anyComponent(types.Unalias(t).Underlying(), nil, holds)
	}
	return holds(t)
}

// foreignFacts keeps the facts of the other packages a check reads bodies
// of, for the scenarios that share the scenario package's facts.
type foreignFacts struct {
	sync.Mutex
	of map[*types.Package]*Facts
}

// packageOf gives a package as the lowering reads its bodies, with facts of
// its own: which variables escape, what is assigned, which results a call
// drops. It reports false for one whose source the build did not load.
func (l *lowerer) packageOf(p *types.Package) (Package, bool) {
	if p == l.home.Pkg {
		return l.home, true
	}
	if pkg, ok := l.packages[p]; ok {
		return pkg, true
	}
	files, view := l.packageSyntax(p)
	if files == nil {
		return Package{}, false
	}
	// What the scenario's build gives, such as the source of other packages,
	// serves this one too.
	pkg := l.home
	pkg.Files, pkg.Info, pkg.Pkg, pkg.Facts = files, view.base, p, nil
	if l.home.Facts != nil {
		shared := &l.home.foreign
		shared.Lock()
		if shared.of == nil {
			shared.of = map[*types.Package]*Facts{}
		}
		if shared.of[p] == nil {
			shared.of[p] = &Facts{}
		}
		pkg.Facts = shared.of[p]
		shared.Unlock()
	}
	pkg = pkg.indexed()
	if l.packages == nil {
		l.packages, l.checked = map[*types.Package]Package{}, map[*types.Info]*types.Package{}
	}
	l.packages[p] = pkg
	l.checked[pkg.Info] = p
	return pkg, true
}

// imports reports an opening whose packages the build all has.
func (l *lowerer) imports(o opening) bool {
	have := map[string]bool{}
	for p := range l.home.Source {
		have[p.Path()] = true
	}
	return !slices.ContainsFunc(o.packages, func(path string) bool { return !have[path] })
}

// touchesOpened reports a call that is given or gives an opened type.
func (l *lowerer) touchesOpened(call *ast.CallExpr, fn *types.Func, receiver ast.Expr) bool {
	if l.p == nil || len(l.p.openings) == 0 {
		return false
	}
	if receiver != nil && l.holdsOpened(l.info.TypeOf(receiver)) || l.holdsOpened(l.calledSig(call, fn).Results()) {
		return true
	}
	return slices.ContainsFunc(call.Args, func(arg ast.Expr) bool { return l.holdsOpened(l.info.TypeOf(arg)) })
}
