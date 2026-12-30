package extract

import (
	"go/ast"
	"go/types"
	"strconv"
	"strings"
)

// A library handle is a pointer to an object of another package that code
// outside it cannot look into, as a *pgxpool.Pool or an *os.File (see
// handle). Go tells two of them apart by their address, so the model gives
// each one an identity:
//
//   - A function that is known to make a new object on each call, one of
//     allocators, as regexp.MustCompile, os.Open or pgxpool.New, gives a
//     handle with an identity of its own, taken from the pool of its place
//     in the source as &T{} takes one. Two handles from two calls differ,
//     and one handle is equal to itself. So does a package variable
//     declared with &T{...} or with such a call.
//   - Any other call the policy stands in for gives sharedHandle: a method
//     may give back a handle made before, and a function may give one it
//     keeps, as slog.Default or a cached getter does, which its name does
//     not say. Where such a handle is compared with another one, or keys a
//     map, Go's answer depends on which object it is, which the check does
//     not know, so the check ends there with an *Unfinished.

// allocators are the functions known to make a new object of the handle
// type they return on each call, by package path and name.
var allocators = map[string]bool{
	"regexp.Compile": true, "regexp.MustCompile": true, "regexp.CompilePOSIX": true, "regexp.MustCompilePOSIX": true,
	"os.Open": true, "os.Create": true, "os.OpenFile": true, "os.CreateTemp": true, "os.Pipe": true, "os.NewFile": true,
	"database/sql.Open": true, "database/sql.OpenDB": true,
	"log/slog.New":      true,
	"strings.NewReader": true, "bytes.NewReader": true, "bytes.NewBuffer": true, "bytes.NewBufferString": true,
	"github.com/jackc/pgx/v5/pgxpool.New": true, "github.com/jackc/pgx/v5/pgxpool.NewWithConfig": true,
}

// allocates reports a function of allocators.
func allocates(fn *types.Func) bool {
	return fn != nil && fn.Pkg() != nil && fn.Signature().Recv() == nil && allocators[fn.Pkg().Path()+"."+fn.Name()]
}

// handleName is the name of the handle type t as Go prints it, with any
// alias, of the pointer or of what it points to, resolved, so that one
// type has one name.
func (l *lowerer) handleName(t types.Type) string {
	p := types.Unalias(t).(*types.Pointer)
	return types.TypeString(types.NewPointer(types.Unalias(p.Elem())), l.qualify)
}

// sharedHandle is the one value of the type t that every handle the
// policy makes up, other than one a constructor gives, is.
func (l *lowerer) sharedHandle(t types.Type) string {
	return quote("{" + l.handleName(t) + "}")
}

// handleSite names the place a constructor makes handles of the type t, as
// its result n, in an identity. The braces keep it apart from the name of
// any Go type.
func (l *lowerer) handleSite(t types.Type, n int) string {
	return "{" + l.handleName(t) + "}" + strconv.Itoa(n)
}

// constructsHandle reports a call that makes a new handle of the type t on
// each call: one of allocators.
func (l *lowerer) constructsHandle(call *ast.CallExpr, t types.Type) bool {
	return l.handle(t) && allocates(l.functionOf(unindexed(call.Fun)))
}

// freshInitial reports the first value of a package variable that makes a
// new object: &T{...}, or a call of one of allocators, whose package path
// and name resolve gives.
func freshInitial(value ast.Expr, resolve func(*ast.CallExpr) string) bool {
	switch x := ast.Unparen(value).(type) {
	case *ast.UnaryExpr:
		_, lit := ast.Unparen(x.X).(*ast.CompositeLit)
		return lit
	case *ast.CallExpr:
		return allocators[resolve(x)]
	}
	return false
}

// unknownHandle gives a condition that holds where the value v of the type
// t is, or holds in a field, a handle whose identity the check does not
// know: sharedHandle. It gives "" for a type that holds no handle.
func (l *lowerer) unknownHandle(t types.Type, v string) string {
	switch k, _ := l.kindOf(t); {
	case isFloat(t):
		// A float the policy made up may equal any other.
		return "(" + v + " = " + madeFloat + ")"
	case k == pointer && l.handle(t):
		return "(" + v + " = " + l.sharedHandle(t) + ")"
	case k == record:
		var each []string
		for field := range t.Underlying().(*types.Struct).Fields() {
			if field.Name() == "_" {
				continue
			}
			if c := l.unknownHandle(field.Type(), "("+v+")["+quote(field.Name())+"]"); c != "" {
				each = append(each, c)
			}
		}
		if len(each) > 0 {
			return "(" + strings.Join(each, ` \/ `) + ")"
		}
	}
	return ""
}

// freshHandles gives each handle result of a constructor call its own
// identity: where the result is not nil it is the next one of the pool of
// its place, which the outcome then takes. A place that has made as many
// as one caller may make ends the check. It gives the pools by result.
func (l *lowerer) freshHandles(call *ast.CallExpr, results *types.Tuple, domains [][]string) map[int]objectPool {
	fresh := map[int]objectPool{}
	for i := range results.Len() {
		t := results.At(i).Type()
		if !l.constructsHandle(call, t) || l.discards(call, i) {
			continue
		}
		// Each result has a place of its own, as os.Pipe gives two files.
		p := l.pool(call.Pos(), l.handleSite(t, i), nil)
		l.check(p.full, p.halt)
		for v, value := range domains[i] {
			if value == l.sharedHandle(t) {
				domains[i][v] = p.next
			}
		}
		fresh[i] = p
	}
	return fresh
}

// funcName gives the package path and name of the function fn, or "".
func funcName(fn *types.Func) string {
	if fn == nil || fn.Pkg() == nil || fn.Signature().Recv() != nil {
		return ""
	}
	return fn.Pkg().Path() + "." + fn.Name()
}

// importedCall resolves a call in the source of the package pkg, whose
// file names each package it imports by path as imports holds, to the
// package path and name of the function it calls, or "".
func importedCall(pkg *types.Package, imports map[string]string) func(*ast.CallExpr) string {
	byName := map[string]string{}
	for path, name := range imports {
		byName[name] = path
	}
	return func(c *ast.CallExpr) string {
		switch fun := unindexed(c.Fun).(type) {
		case *ast.Ident:
			return pkg.Path() + "." + fun.Name
		case *ast.SelectorExpr:
			if x, ok := fun.X.(*ast.Ident); ok && byName[x.Name] != "" {
				return byName[x.Name] + "." + fun.Sel.Name
			}
		}
		return ""
	}
}
