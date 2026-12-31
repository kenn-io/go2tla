package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strconv"
	"strings"
)

// A package variable that the package assigns, or one that holds a lock,
// an atomic, a struct or a map, which code changes in place, is state
// every caller shares, as a field of what Setup returned is. It lives in
// an object of its own for the whole run, made before Setup with its
// first value and named "var &name": a struct is the object, and any other
// value is held in it as a pointer cell holds one. Its first value is the
// one it is declared with, read only where nothing runs to make it: a
// constant, nil, make of a map or an empty map literal, or a struct
// literal of those. What initialization does to it runs first in Setup's
// routine (see initvars.go). An assignment a scenario's own code makes is
// refused, since it would replace what the package declares.

// sharedVar reports a package variable of the package that lives in an
// object of its own.
func (l *lowerer) sharedVar(v *types.Var) bool {
	if v.Pkg() != l.home.Pkg || v.Parent() != l.home.Pkg.Scope() {
		return false
	}
	// One whose initializer runs before Setup holds what it gave.
	if l.needsInit(v) {
		return true
	}
	switch k, _ := l.kindOf(v.Type()); k {
	case mutex, atomicKind, waitGroup:
		return true
	case mapping:
		// A map the package only reads, as a set of codes, is a table
		// (see packageTable).
		return l.assignedAt(v).IsValid() || l.usedOtherwise(v).IsValid()
	case record:
		// A struct of another package that nothing assigns and that a call
		// of that package gives, as code.Define("x"), is a library value.
		named, ok := types.Unalias(v.Type()).(*types.Named)
		if ok && named.Obj().Pkg() != l.home.Pkg && !l.assignedAt(v).IsValid() {
			value, _ := l.initial(v)
			if _, call := ast.Unparen(value).(*ast.CallExpr); call {
				return false
			}
		}
		return true
	case opaque:
		// One written as a literal, as time.Time{}, reads as that literal
		// whether or not the package assigns it.
		value, _ := l.initial(v)
		_, literal := ast.Unparen(value).(*ast.CompositeLit)
		return literal || l.assignedAt(v).IsValid()
	case boolean, integer, duration, text, pointer:
		return l.assignedAt(v).IsValid()
	case boxed:
		return isError(v.Type()) && l.assignedAt(v).IsValid()
	}
	return false
}

// sharedPlace gives the place of a package variable that lives in an
// object of its own, and makes the object the first time, or refuses it.
func (l *lowerer) sharedPlace(e ast.Expr, v *types.Var) (place, bool) {
	id := quote(globalSite + " &" + v.Name())
	if _, made := l.p.globals[id]; !made {
		// A variable initialized by code starts at zero. Setup must
		// have scheduled its initializer before any caller can read it.
		runs := l.needsInit(v)
		if runs && !l.inits[v] {
			at := v.Pos()
			if rhs := l.initializerOf(v); rhs != nil {
				at = rhs.Pos()
			}
			l.refuse(e.Pos(), "%s is a package variable Go initializes, at %s, before any code runs, and the search for what Setup and the callers read did not find this read of it, so its initialization would not have run: this is a limit of the tool, not something to change in the code", types.ExprString(e), l.position(at))
			return place{}, false
		}
		first := l.zero(v.Type())
		if !runs {
			value, declared := l.initial(v)
			if !declared {
				l.refuse(e.Pos(), "%s is a package variable declared with the results of one call, which a scenario check does not read", types.ExprString(e))
				return place{}, false
			}
			if value != nil {
				var ok bool
				if first, ok = l.firstOf(e, value, v.Type(), v.Name()); !ok {
					return place{}, false
				}
			}
		}
		if k, _ := l.kindOf(v.Type()); k != record {
			first = l.cellObject(v.Type(), first)
		}
		l.globalCells(id, v.Type(), first)
	}
	t := v.Type()
	if k, _ := l.kindOf(t); k == record {
		return l.recordPlace(id, t), true
	}
	return l.cellPlace(id, t), true
}

// firstOf reads the value a package variable is declared with, value of
// type t, where name is the path to it, for the identity of a map it
// makes. It refuses what it does not read.
func (l *lowerer) firstOf(e, value ast.Expr, t types.Type, name string) (string, bool) {
	tv := l.info.value(value)
	switch {
	case tv.IsNil():
		return l.zero(t), true
	case tv.Value != nil && !isInterface(t):
		return l.numericAs(value, t), true
	}
	switch x := ast.Unparen(value).(type) {
	case *ast.CompositeLit:
		// sync.Mutex{}, sync.WaitGroup{} or atomic.Int64{} is the zero
		// value of what the model holds for it.
		k, _ := l.kindOf(t)
		if (k == mutex || k == atomicKind || k == waitGroup) && len(x.Elts) == 0 {
			return l.zero(t), true
		}
		// A value held whole, as time.Time{} or ID{1, 2}, is written as
		// a literal of it is anywhere else, from constants only.
		if k == opaque {
			for _, element := range x.Elts {
				if kv, ok := element.(*ast.KeyValueExpr); ok {
					element = kv.Value
				}
				if l.info.value(element).Value == nil {
					l.refuse(e.Pos(), "%s is a package variable whose first value, %s, a scenario check does not read: it reads a literal of a value held whole only from constants", types.ExprString(e), types.ExprString(value))
					return "", false
				}
			}
			return l.opaqueLiteral(x), true
		}
		switch u := t.Underlying().(type) {
		case *types.Map:
			// A literal whose keys and values are constants, as a set of
			// codes the package then changes.
			entries := make([]mapPair, 0, len(x.Elts))
			for _, element := range x.Elts {
				pair, ok := element.(*ast.KeyValueExpr)
				if !ok || l.info.value(pair.Key).Value == nil || l.info.value(pair.Value).Value == nil {
					break
				}
				entries = append(entries, mapPair{l.value(pair.Key, u.Key()), l.numericAs(pair.Value, u.Elem())})
			}
			if len(entries) == len(x.Elts) {
				return l.p.globalMap(quote(globalSite+" &"+name+" map"), mapLiteral(entries)), true
			}
		case *types.Struct:
			var given []givenField
			for i, element := range x.Elts {
				path, at, ok := l.literalPlace(u, i, element)
				if !ok {
					return "", false
				}
				to := name
				for _, field := range path {
					to += "." + field.Name()
				}
				v, ok := l.firstOf(e, at, path[len(path)-1].Type(), to)
				if !ok {
					return "", false
				}
				given = append(given, givenField{path, v})
			}
			return l.structOf(u, given), true
		}
	case *ast.CallExpr:
		// A size given to make must be a constant: nothing runs here.
		constant := len(x.Args) < 2 || l.info.value(x.Args[1]).Value != nil
		if id, ok := ast.Unparen(x.Fun).(*ast.Ident); ok && id.Name == "make" && constant {
			if _, builtin := l.info.use(id).(*types.Builtin); builtin {
				if _, isMap := t.Underlying().(*types.Map); isMap {
					return l.p.globalMap(quote(globalSite+" &"+name+" map"), "<<>>"), true
				}
			}
		}
	}
	l.refuse(e.Pos(), "%s is a package variable whose first value, %s, a scenario check does not read where the package changes it: it reads a constant, nil, make of a map, a map literal of constants, and a struct literal of those", types.ExprString(e), types.ExprString(value))
	return "", false
}

// global adds an object to the heap the model starts with, before Setup.
func (p *Program) global(id, value string) {
	if p.globals == nil {
		p.globals = map[string]string{}
	}
	p.globals[id] = value
}

func (p *Program) globalMap(id, entries string) string {
	p.global(id, entries)
	if !slices.Contains(p.globalMaps, id) {
		p.globalMaps = append(p.globalMaps, id)
	}
	return id
}

func (p *Program) globalSlice(id string, elements []string) string {
	n := strconv.Itoa(len(elements))
	p.global(id, arrayObject("<<"+strings.Join(elements, ", ")+">>", n))
	return sliceAt(id, "0", n)
}

// packageCode reports a position in a file of the package that is not a
// test, where a scenario's own code is not.
func (l *lowerer) packageCode(pos token.Pos) bool {
	f := fileOf(l.home.Files, pos)
	return f != nil && !l.home.testFile(f)
}

// readsShared gives where e reads a package variable that lives in an
// object of its own, which changes as the run goes, or NoPos.
func (l *lowerer) readsShared(e ast.Expr) token.Pos {
	at := token.NoPos
	ast.Inspect(e, func(n ast.Node) bool {
		// A constant, as len of an array, reads nothing.
		if x, ok := n.(ast.Expr); ok && l.info.value(x).Value != nil {
			return false
		}
		if id, ok := n.(*ast.Ident); ok && !at.IsValid() {
			if v, ok := l.info.use(id).(*types.Var); ok && l.sharedVar(v) {
				at = id.Pos()
			}
		}
		return !at.IsValid()
	})
	return at
}
