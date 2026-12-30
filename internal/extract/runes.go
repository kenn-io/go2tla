package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"strings"
)

// strings.ContainsFunc and the functions like it run the predicate they
// are given on each rune while they run. A predicate that only compares
// its rune with constants, and asks unicode or another such predicate of
// the package about it, changes nothing, cannot stop the program and
// cannot wait, however many times it runs: the call reads as a call
// outside the package whose result the check makes up.

// runePredicate reports a predicate f of that kind: unicode.IsControl and
// the other unicode.Is functions of one rune, a function of the package,
// or a literal, whose body is one return of such a comparison.
func (l *lowerer) runePredicate(f ast.Expr) bool {
	f = ast.Unparen(f)
	if lit, ok := f.(*ast.FuncLit); ok {
		return isRunePredicate(l.info.TypeOf(lit)) && l.comparesRune(lit.Type, lit.Body, map[*types.Func]bool{})
	}
	fn := l.namedFunc(f)
	return fn != nil && l.predicateFunc(fn, map[*types.Func]bool{})
}

// namedFunc gives the function e names, as f or pkg.F, or nil.
func (l *lowerer) namedFunc(e ast.Expr) *types.Func {
	if sel, ok := ast.Unparen(e).(*ast.SelectorExpr); ok {
		pkg, _ := ast.Unparen(sel.X).(*ast.Ident)
		if _, ok := l.info.use(pkg).(*types.PkgName); !ok {
			return nil
		}
	}
	return l.functionOf(e)
}

// predicateFunc reports a function, not a method and not stubbed, of one
// rune to a bool: a unicode.Is function, or one of the package whose body
// is one return of a comparison runePredicate accepts. seen holds the
// functions of the package being read, so a recursive one is refused.
func (l *lowerer) predicateFunc(fn *types.Func, seen map[*types.Func]bool) bool {
	if fn.Signature().Recv() != nil || !isRunePredicate(fn.Signature()) || l.stubFor(fn) != nil {
		return false
	}
	if fn.Pkg() != nil && fn.Pkg().Path() == "unicode" {
		return strings.HasPrefix(fn.Name(), "Is")
	}
	if fn.Pkg() != l.pkg.Pkg || seen[fn] {
		return false
	}
	seen[fn] = true
	defer delete(seen, fn)
	decl := l.pkg.decls[fn.Origin()]
	return decl != nil && l.comparesRune(decl.Type, decl.Body, seen)
}

// isRunePredicate reports a func(rune) bool, not generic.
func isRunePredicate(t types.Type) bool {
	sig := callableSig(t)
	if sig == nil || sig.TypeParams().Len() > 0 || sig.Variadic() || sig.Params().Len() != 1 || sig.Results().Len() != 1 {
		return false
	}
	return types.Identical(sig.Params().At(0).Type(), types.Typ[types.Rune]) && types.Identical(sig.Results().At(0).Type(), types.Typ[types.Bool])
}

// comparesRune reports a body that is one return of an expression of the
// rune parameter of typ and constants, joined by comparisons, &&, || and
// !, calls of predicateFunc functions given such an expression, and
// strings.ContainsRune of a constant string and one. None of these can
// panic.
func (l *lowerer) comparesRune(typ *ast.FuncType, body *ast.BlockStmt, seen map[*types.Func]bool) bool {
	if body == nil || len(body.List) != 1 {
		return false
	}
	ret, ok := body.List[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		return false
	}
	var param types.Object
	if fields := typ.Params.List; len(fields) == 1 && len(fields[0].Names) == 1 {
		param = l.info.def(fields[0].Names[0])
	}
	var pure func(ast.Expr) bool
	pure = func(e ast.Expr) bool {
		if tv := l.info.value(e); tv.Value != nil {
			return true
		}
		switch x := ast.Unparen(e).(type) {
		case *ast.Ident:
			return param != nil && l.info.use(x) == param
		case *ast.UnaryExpr:
			return x.Op == token.NOT && pure(x.X)
		case *ast.BinaryExpr:
			switch x.Op {
			case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ, token.LAND, token.LOR:
				return pure(x.X) && pure(x.Y)
			}
		case *ast.CallExpr:
			fn := l.namedFunc(x.Fun)
			if fn == nil || x.Ellipsis.IsValid() {
				return false
			}
			// strings.ContainsRune("-._~", r) asks whether the rune is one
			// of a constant set.
			if fn.Pkg() != nil && fn.Pkg().Path() == "strings" && fn.Name() == "ContainsRune" && l.stubFor(fn) == nil {
				return len(x.Args) == 2 && l.info.value(x.Args[0]).Value != nil && pure(x.Args[1])
			}
			return len(x.Args) == 1 && pure(x.Args[0]) && l.predicateFunc(fn, seen)
		}
		return false
	}
	return pure(ret.Results[0])
}
