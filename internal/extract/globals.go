package extract

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"path/filepath"
	"strconv"
	"strings"
)

// A package variable that nothing in the package assigns reads as its
// first value: its zero value, a constant, or errors.New of a constant, as
// a sentinel error is. Such an error is one object for the whole run, made
// before Setup, so an error compared with the variable is it only where it
// came from it. One declared as another package's error variable is that
// package's error. Only booleans, integers, strings and errors are read: they
// have no field or element a function could change in place. A sentinel
// error of the standard library, as io.EOF, is an object of its own the
// model does not look inside, which only it and its aliases are.

// globalSite names the objects of package variables, in their identity.
const globalSite = "var"

// sentinels are the errors of the standard library a scenario reads as
// themselves, each by the one name its aliases share: os.ErrNotExist is
// fs.ErrNotExist.
var sentinels = map[string]string{
	"io.EOF":                   "io.EOF",
	"io.ErrUnexpectedEOF":      "io.ErrUnexpectedEOF",
	"context.Canceled":         "context.Canceled",
	"context.DeadlineExceeded": "context.DeadlineExceeded",
	"database/sql.ErrNoRows":   "database/sql.ErrNoRows",
	"io/fs.ErrNotExist":        "io/fs.ErrNotExist",
	"os.ErrNotExist":           "io/fs.ErrNotExist",
	"io/fs.ErrExist":           "io/fs.ErrExist",
	"os.ErrExist":              "io/fs.ErrExist",
	"io/fs.ErrPermission":      "io/fs.ErrPermission",
	"os.ErrPermission":         "io/fs.ErrPermission",
	"net.ErrClosed":            "net.ErrClosed",
	"net/http.ErrServerClosed": "net/http.ErrServerClosed",
	"errors.ErrUnsupported":    "errors.ErrUnsupported",
}

// sentinelTexts are the texts of those that errors.New made. The others have a
// type of their own, which the model does not look into.
var sentinelTexts = map[string]string{
	"io.EOF":                   "EOF",
	"io.ErrUnexpectedEOF":      "unexpected EOF",
	"context.Canceled":         "context canceled",
	"database/sql.ErrNoRows":   "sql: no rows in result set",
	"io/fs.ErrNotExist":        "file does not exist",
	"io/fs.ErrExist":           "file already exists",
	"io/fs.ErrPermission":      "permission denied",
	"net/http.ErrServerClosed": "http: Server closed",
	"errors.ErrUnsupported":    "unsupported operation",
}

var sentinelTypes = map[string]string{
	"context.DeadlineExceeded": "context.deadlineExceededError",
	"net.ErrClosed":            "poll.errNetClosing",
}

// sentinel gives the error of the library that has the name.
func sentinel(name string) errorObject {
	if text, ok := sentinelTexts[name]; ok {
		return plainError(quote(text), "TRUE")
	}
	return errorObject{kind: sentinelTypes[name]}
}

// SentinelType gives the type of an error the library declares, or "".
func SentinelType(name string) string { return sentinelTypes[name] }

// packageValue reads a package variable, or refuses it with its reason.
func (l *lowerer) packageValue(e ast.Expr, v *types.Var) string {
	name := types.ExprString(e)
	errorValue := isError(v.Type())
	if v.Pkg() != l.home.Pkg {
		known, ok := sentinels[v.Pkg().Path()+"."+v.Name()]
		if !ok && errorValue {
			// An error of another package declared as errors.New of a
			// constant, as store.ErrNotFound, is an object of its
			// own with that text, as one of this package is, and one
			// declared as fmt.Errorf of a constant that wraps another
			// such error wraps it.
			found := l.importedError(v, 0)
			switch {
			case found.mutable:
				l.refuse(e.Pos(), "%s is an error of another package %s, which a scenario check does not read: it reads one declared with a value", name, found.why)
				return l.zero(v.Type())
			case found.why != "":
				// One whose value the check cannot read, as pgx.ErrNoRows,
				// is an error of another package, as a call outside the
				// package returns, that keeps its name: errors.Is finds it
				// in itself and in what wraps it, and takes both answers
				// for any other target, since it may wrap one. What else
				// asks for its identity or its type, as == or a type
				// assertion, ends the check.
				l.approximate(e)
				l.boxKind(outsideError)
				l.madeError()
				return boxValue(outsideError, quote(globalSite+" "+v.Pkg().Path()+"."+v.Name()))
			}
			return found.box
		}
		if !ok {
			if value, read := l.importedLibraryValue(e, v); read {
				return value
			}
			if value, read := l.importedObject(v); read {
				return value
			}
			l.refuse(e.Pos(), "%s is a variable of another package of type %s, which a scenario check reads only where it is an error, or a value of a type of its package it does not look into", name, types.TypeString(v.Type(), l.qualify))
			return l.zero(v.Type())
		}
		id := globalSite + " " + known
		return l.globalError(id, sentinel(known))
	}
	if l.sharedVar(v) {
		p, ok := l.sharedPlace(e, v)
		if !ok {
			return l.zero(v.Type())
		}
		return p.read()
	}
	l.refuseUnrunIn(v, map[*types.Var]bool{})
	k, _ := l.kindOf(v.Type())
	switch t := v.Type().Underlying().(type) {
	case *types.Slice:
		return l.packageTable(e, v, t.Elem(), nil)
	case *types.Map:
		return l.packageTable(e, v, t.Elem(), t)
	}
	if !errorValue && k != callable && k != boolean && k != integer && k != duration && k != text && !isFloat(v.Type()) {
		if value, ok := l.ownLibraryValue(e, v); ok {
			return value
		}
		l.refuse(e.Pos(), "%s is a package variable of type %s, which a scenario check reads only for booleans, integers, strings, errors and values of another package's types it does not look into", name, types.TypeString(v.Type(), l.qualify))
		return l.zero(v.Type())
	}
	// A method with a pointer receiver can change the variable in place.
	if !errorValue && k != callable && types.NewMethodSet(types.NewPointer(v.Type())).Len() > types.NewMethodSet(v.Type()).Len() {
		l.refuse(e.Pos(), "%s is a package variable of type %s, which has a method that can change it in place, so a scenario check does not read it", name, types.TypeString(v.Type(), l.qualify))
		return l.zero(v.Type())
	}
	if at := l.assignedAt(v); at.IsValid() {
		l.refuse(e.Pos(), "%s is a package variable that the package assigns, at %s, which a scenario check does not read yet", name, l.position(at))
		return l.zero(v.Type())
	}
	value, declared := l.initial(v)
	switch {
	case !declared:
		l.refuse(e.Pos(), "%s is a package variable declared with the results of one call, which a scenario check does not read", name)
		return l.zero(v.Type())
	case value == nil:
		return l.zero(v.Type())
	case k == callable:
		return l.packageFunc(e, v, value)
	case l.info.value(value).Value != nil:
		return l.numericAs(value, v.Type())
	}
	if arg, text := l.newErrorText(value); arg != nil && l.printable(arg, text) {
		return l.globalError(globalSite+" "+v.Name(), plainError(quote(text), "TRUE"))
	}
	if text, ok := l.itoaText(value); ok {
		return quote(text)
	}
	if errorValue {
		if other := l.errorElsewhere(value); other != nil {
			// Go initializes the other package first, and copying an error
			// keeps its identity, so the two names hold one error: this
			// one reads as the other package's does.
			return l.packageValue(value, other)
		}
		if d, why := l.ownDecl(v); why == "" {
			if found := declaredError(d, 0, l.globalError); found.why == "" {
				return found.box
			}
		}
	}
	l.refuse(e.Pos(), "%s is a package variable whose first value, %s, a scenario check does not read: it reads a constant, strconv.Itoa of a constant, errors.New of a constant, another such error of this package, fmt.Errorf of a constant that wraps one such error of this package, or the name of an error variable of another package", name, types.ExprString(value))
	return l.zero(v.Type())
}

// refuseUnrunIn refuses the stub for a call in the first value of v, a
// package variable the scenario reads. The check reads that value by its
// syntax, as it does errors.New("missing"), and runs no call in it. A value
// may name another variable, as one that wraps another error does.
func (l *lowerer) refuseUnrunIn(v *types.Var, seen map[*types.Var]bool) {
	value, _ := l.initial(v)
	// The check runs the first value of a shared variable, and its stubs.
	if len(l.stubs) == 0 || value == nil || seen[v] || l.sharedVar(v) {
		return
	}
	seen[v] = true
	ast.Inspect(value, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncLit:
			return false // runs where it is called
		case *ast.CallExpr:
			if fn := l.functionOf(unindexed(x.Fun)); fn != nil {
				l.refuseUnrun(x, fn)
			}
		case *ast.Ident:
			if other, ok := l.info.use(x).(*types.Var); ok && other.Pkg() == l.home.Pkg && other.Parent() == l.home.Pkg.Scope() {
				l.refuseUnrunIn(other, seen)
			}
		}
		return true
	})
}

// itoaText gives the text of strconv.Itoa of a constant, as
// strconv.Itoa(batchSize): the number is the same at every run, so its
// text is too, which the check writes as Go does.
func (l *lowerer) itoaText(value ast.Expr) (string, bool) {
	call, ok := ast.Unparen(value).(*ast.CallExpr)
	if !ok || len(call.Args) != 1 {
		return "", false
	}
	if fn := l.functionOf(call.Fun); fn == nil || fn.FullName() != "strconv.Itoa" {
		return "", false
	}
	number := l.info.value(call.Args[0]).Value
	if number == nil {
		return "", false
	}
	n, exact := constant.Int64Val(constant.ToInt(number))
	return strconv.FormatInt(n, 10), exact
}

// errorElsewhere gives the error variable of another package that value
// names, as store.ErrNotFound, or nil.
func (l *lowerer) errorElsewhere(value ast.Expr) *types.Var {
	sel, ok := ast.Unparen(value).(*ast.SelectorExpr)
	if !ok {
		return nil
	}
	other, ok := l.info.use(sel.Sel).(*types.Var)
	if !ok || other.IsField() || other.Pkg() == nil || other.Pkg() == l.home.Pkg || !isError(other.Type()) {
		return nil
	}
	return other
}

// packageFunc reads a package variable that holds a function, as a seam a
// test replaces: where the package never assigns it, it holds what it is
// declared with, a function named or written there.
func (l *lowerer) packageFunc(e ast.Expr, v *types.Var, value ast.Expr) string {
	if l.indexedFunction(ast.Unparen(value)) != nil {
		return l.value(value, v.Type())
	}
	switch x := ast.Unparen(value).(type) {
	case *ast.FuncLit:
		return l.expr(x)
	case *ast.SelectorExpr:
		if fn, ok := l.sealedMethod(x); ok {
			// The object reaches nothing of the scenario's, so the value
			// carries no receiver the model holds.
			return funcValue(l.functionCandidate(x, fn).name, []string{`""`})
		}
	}
	if fn := l.functionOf(value); fn != nil && fn.Signature().Recv() == nil {
		return l.value(ast.Unparen(value), v.Type())
	}
	l.refuse(e.Pos(), "%s is a package variable declared as %s, which a scenario check does not read: it reads one declared as a function's name or a function literal", types.ExprString(e), types.ExprString(value))
	return l.zero(v.Type())
}

// packageTable reads a map or slice literal that the package only reads.
// Its storage exists before Setup. A map may itself hold slice literals,
// each with its own array (see tableSlice).
func (l *lowerer) packageTable(e ast.Expr, v *types.Var, elem types.Type, m *types.Map) string {
	name := types.ExprString(e)
	kind, part, zero := "slice", "element", nilSlice
	if m != nil {
		kind, part, zero = "map", "value", `""`
	}
	if at := l.assignedAt(v); at.IsValid() {
		l.refuse(e.Pos(), "%s is a package variable that the package assigns, at %s, which a scenario check does not read yet", name, l.position(at))
		return zero
	}
	if at := l.usedOtherwise(v); at.IsValid() {
		l.refuse(e.Pos(), "%s is a package variable of type %s that the package uses at %s other than by range, an index read, len or a function of slices that only reads it, where it could change, so a scenario check does not read it", name, types.TypeString(v.Type(), l.qualify), l.position(at))
		return zero
	}
	initial, _ := l.initial(v)
	lit, ok := ast.Unparen(initial).(*ast.CompositeLit)
	if !ok {
		l.refuse(e.Pos(), "%s is a package variable of type %s, which a scenario check reads only where it is declared as a %s literal", name, types.TypeString(v.Type(), l.qualify), kind)
		return zero
	}
	if !l.held(e.Pos(), v.Type(), name) {
		return zero
	}
	var entries []mapPair
	var elements []string
	if m == nil {
		elements = make([]string, len(lit.Elts))
	} else {
		entries = make([]mapPair, len(lit.Elts))
	}
	for i, element := range lit.Elts {
		pair, keyed := element.(*ast.KeyValueExpr)
		if m != nil {
			if !keyed || l.info.value(pair.Key).Value == nil {
				l.refuse(element.Pos(), "%s is a package variable whose key at %s is not a constant, which a scenario check does not read in a table", name, l.position(element.Pos()))
				return zero
			}
			element = pair.Value
		}
		if at := l.readsShared(element); at.IsValid() {
			l.refuse(e.Pos(), "%s is a package variable whose %s at %s reads a package variable the package changes, which a table made before Setup does not follow", name, part, l.position(at))
			return zero
		}
		if at := l.fixed(element); at.IsValid() {
			l.refuse(e.Pos(), "%s is a package variable whose %s at %s is not written from constants, package variables and literals of those, which a scenario check does not read", name, part, l.position(at))
			return zero
		}
		var value string
		if m != nil {
			value, ok = l.tableSlice(e, v, element, elem, i)
			if !ok {
				return zero
			}
		}
		if value == "" {
			if at := l.allocates(element); at.IsValid() {
				l.refuse(e.Pos(), "%s is a package variable whose %s at %s makes a slice, a map or a pointer, which a scenario check does not read in a table", name, part, l.position(at))
				return zero
			}
			if m == nil && keyed {
				l.refuse(element.Pos(), "a scenario check does not read a slice written with an index before an element yet")
				return zero
			}
			value = l.numericAs(element, elem)
		}
		if m != nil {
			entries[i] = mapPair{l.value(pair.Key, m.Key()), value}
		} else {
			elements[i] = value
		}
	}
	id := quote(globalSite + " " + v.Name())
	if m != nil {
		return l.p.globalMap(id, mapLiteral(entries))
	}
	return l.p.globalSlice(id, elements)
}

// allocates gives the position of the first literal in e that makes an
// object, a slice, a map or a pointer, or NoPos: a table is made before
// Setup, where nothing runs to make one.
func (l *lowerer) allocates(e ast.Expr) token.Pos {
	at := token.NoPos
	ast.Inspect(e, func(n ast.Node) bool {
		if lit, ok := n.(*ast.CompositeLit); ok && at == token.NoPos {
			switch l.info.TypeOf(lit).Underlying().(type) {
			case *types.Slice, *types.Map, *types.Pointer:
				at = lit.Pos()
			}
		}
		return at == token.NoPos
	})
	if t := l.info.TypeOf(e); at == token.NoPos && t != nil {
		if _, ok := t.Underlying().(*types.Pointer); ok {
			at = e.Pos()
		}
	}
	return at
}

// fixed gives the position of the first part of e that is not a constant,
// a name or a literal of those, or NoPos.
func (l *lowerer) fixed(e ast.Expr) token.Pos {
	at := token.NoPos
	ast.Inspect(e, func(n ast.Node) bool {
		if x, ok := n.(ast.Expr); ok && l.info.value(x).Value != nil {
			return false
		}
		switch n.(type) {
		case nil, *ast.BasicLit, *ast.Ident, *ast.SelectorExpr, *ast.CompositeLit, *ast.KeyValueExpr, *ast.ParenExpr:
			return at == token.NoPos
		case *ast.ArrayType:
			// The type of a literal, as in []int{1, 2}, runs nothing.
			return false
		}
		if at == token.NoPos {
			at = n.Pos()
		}
		return false
	})
	return at
}

// globalError boxes a package error and gives it one identity for the
// whole run. A sentinel with no fields needs no entry in the heap.
func (l *lowerer) globalError(id string, e errorObject) string {
	id = quote(id)
	if e.fields != "" {
		l.p.global(id, e.fields)
	}
	l.boxKind(e.kind)
	return boxValue(e.kind, id)
}

// initial gives the expression a package variable is declared with, or nil
// for none. It reports false where the variable is one of the results of
// a call.
func (l *lowerer) initial(v *types.Var) (ast.Expr, bool) {
	if in := l.home.initializers[v]; in != nil {
		if len(in.Lhs) != 1 {
			return nil, false
		}
		return in.Rhs, true
	}
	return nil, true
}

// root gives the variable a place is in: x in x, x.f, x[i] and x.f[i].g,
// or nil for a place reached some other way.
func root(e ast.Expr) *ast.Ident {
	for {
		switch x := ast.Unparen(e).(type) {
		case *ast.Ident:
			return x
		case *ast.SelectorExpr:
			e = x.X
		case *ast.IndexExpr:
			e = x.X
		default:
			return nil
		}
	}
}

// libraryValue reads a package variable whose type is another package's,
// which the model does not look into: a pointer to a library object, as
// *base64.Encoding or *regexp.Regexp, a struct with no fields, as
// binary.BigEndian, one Go cannot compare whose fields are all unexported,
// as a diagnostics.Code, or an interface of another package, as io.Reader. It
// is not nil. A method called on it goes through the policy for calls
// outside the package. A library object is one of its own, named by id,
// which compares only with nil, as one a call outside the package returns
// does. An interface holds a value of another package, as one such a call
// returns, so what asks for its identity or its type ends the check, and
// one that is an error is an error of another package. A value held whole,
// as a netip.Addr, is not read: two that Go finds equal, as two parsed from
// one text, would be two values here.
func (l *lowerer) libraryValue(v *types.Var, id string) (string, bool) {
	t := v.Type()
	if !l.libraryType(v.Type()) {
		return "", false
	}
	id = globalSite + " " + id
	switch k, _ := l.kindOf(t); {
	case k == pointer && l.handle(t):
		return quote("{" + id + "}"), true
	case k == boxed && types.Implements(t, errorInterface()):
		l.boxKind(outsideError)
		l.mayHold(types.TypeString(t, nil), t)
		return boxValue(outsideError, quote(id)), true
	case k == boxed && !isContext(t):
		l.boxKind(outsideValue)
		l.madeValue()
		return boxValue(outsideValue, quote(id)), true
	case k == opaque && !types.Comparable(t):
		// A value held whole that Go cannot compare, as a diagnostics.Code
		// a constructor of its package gives, is one of its own: no code
		// can ask whether two are equal.
		return quote("{" + id + "}"), true
	case k == record:
		// A struct with no fields, as binary.BigEndian, is its methods. One
		// whose every field is unexported and that Go cannot compare, as a
		// diagnostics.Code that holds a map, is one code outside its package
		// can neither look into nor tell from another, so its zero value
		// stands for it.
		if st, ok := t.Underlying().(*types.Struct); ok && (st.NumFields() == 0 || sealed(st, nil) && !types.Comparable(t)) {
			return l.zero(t), true
		}
	}
	return "", false
}

// importedLibraryValue reads a variable of another package as
// libraryValue does. A pointer or an interface is read only where the
// other package's source declares it with a value other than nil: one
// declared with none is nil until something sets it.
func (l *lowerer) importedLibraryValue(e ast.Expr, v *types.Var) (string, bool) {
	value, ok := l.libraryValue(v, v.Pkg().Path()+"."+v.Name())
	if !ok {
		return "", false
	}
	switch v.Type().Underlying().(type) {
	case *types.Pointer, *types.Interface:
		if l.declaredWith == nil {
			l.declaredWith = map[*types.Var]bool{}
		}
		set, known := l.declaredWith[v]
		if !known {
			d, why := l.importedDecl(v)
			id, isIdent := d.value.(*ast.Ident)
			set = why == "" && !(isIdent && id.Name == "nil")
			l.declaredWith[v] = set
		}
		if !set {
			return "", false
		}
		// Its initializer may give nil, and code of its package may set the
		// variable later. Nothing the check computes reads a location, and
		// comparing two ends it.
		if packagePath(v.Pkg()) != "time" || v.Name() != "UTC" && v.Name() != "Local" {
			l.approximate(e)
		}
		if l.handle(v.Type()) {
			// A handle declared with what may be one made before, as
			// var resolver = lib.Default(), may be any other.
			if d, why := l.importedDecl(v); why != "" || !freshInitial(d.value, importedCall(v.Pkg(), d.imports)) {
				return l.sharedHandle(v.Type()), true
			}
		}
	}
	return value, true
}

// libraryType reports a type that another package names: a named type,
// or a pointer to one, declared outside the package.
func (l *lowerer) libraryType(t types.Type) bool {
	if p, ok := types.Unalias(t).(*types.Pointer); ok {
		t = p.Elem()
	}
	named, ok := types.Unalias(t).(*types.Named)
	return ok && named.Obj().Pkg() != nil && named.Obj().Pkg() != l.home.Pkg
}

// ownLibraryValue reads a package variable of the package whose type is
// another package's, as libraryValue does, where nothing in the package
// assigns it and a call of another package's function gives it, as
// regexp.MustCompile does: that package's constructor gives a value of its
// own, not nil. One of the package's own functions may give nil, or put one
// of the package's values in an interface. One declared with no value
// holds the zero value.
func (l *lowerer) ownLibraryValue(e ast.Expr, v *types.Var) (string, bool) {
	if !l.libraryType(v.Type()) {
		return "", false
	}
	value, declared := l.initial(v)
	if !declared || l.assignedAt(v).IsValid() {
		return "", false
	}
	if value == nil {
		if _, ok := l.libraryValue(v, v.Name()); ok {
			return l.zero(v.Type()), true
		}
		return "", false
	}
	call, ok := ast.Unparen(value).(*ast.CallExpr)
	if !ok {
		return "", false
	}
	if isTemplate(v.Type()) {
		if !l.parsedTemplate(call) {
			l.refuse(e.Pos(), "%s is a package variable of type %s, which a scenario check reads only where it is declared as template.Must(template.New(name).Parse(text)) with text a constant", types.ExprString(e), types.TypeString(v.Type(), l.qualify))
			return l.zero(v.Type()), true
		}
		// Made once, from New, so no other variable holds it before.
		return quote("{" + globalSite + " " + v.Name() + "}"), true
	}
	// A call the model gives a value of its own, as sync/atomic's Load,
	// may give nil.
	if fn := l.functionOf(call.Fun); !l.libraryCall(fn) && (fn == nil || fn.Pkg() != l.home.Pkg || !l.constructs(fn)) {
		return "", false
	}
	held, ok := l.libraryValue(v, v.Name())
	own := func(c *ast.CallExpr) string { return funcName(l.functionOf(unindexed(c.Fun))) }
	if ok && !freshInitial(value, own) {
		// The call may give nil, where the model holds a value that is not.
		l.approximate(e)
		if l.handle(v.Type()) {
			// A handle a call that may give one made before gives, as
			// slog.Default, may be any other (see handles.go).
			return l.sharedHandle(v.Type()), true
		}
	}
	return held, ok
}

// constructs reports a function of the package that returns what a call
// of another package gives, as newEncoder returns the mode
// cbor.EncOptions.EncMode makes. Its body is one of two shapes, and
// nothing else: return pkg.Make(...), or
//
//	x, err := pkg.Make(...)
//	if err != nil {
//		...
//		panic(...)
//	}
//	return x
//
// where nothing in the error's branch returns or jumps past the panic. A
// library object is never nil without an error, as the policy for calls
// outside the package has it, so what such a function returns is not nil
// either. A call the model gives a value of its own, as sync/atomic's
// Load, is not such a call.
func (l *lowerer) constructs(fn *types.Func) bool {
	decl := l.home.decls[fn.Origin()]
	if decl == nil || decl.Body == nil || fn.Signature().Results().Len() != 1 || fn.Signature().TypeParams().Len() > 0 {
		return false
	}
	outside := func(e ast.Expr) bool {
		call, ok := ast.Unparen(e).(*ast.CallExpr)
		if !ok {
			return false
		}
		return l.libraryCall(l.functionOf(call.Fun))
	}
	body := decl.Body.List
	switch len(body) {
	case 1:
		ret, ok := body[0].(*ast.ReturnStmt)
		return ok && len(ret.Results) == 1 && outside(ret.Results[0])
	case 3:
		as, ok := body[0].(*ast.AssignStmt)
		if !ok || as.Tok != token.DEFINE || len(as.Lhs) != 2 || len(as.Rhs) != 1 || !outside(as.Rhs[0]) {
			return false
		}
		made, ok := as.Lhs[0].(*ast.Ident)
		if !ok || made.Name == "_" || !l.panicsUnless(as.Lhs[1], body[1:2]) {
			return false
		}
		ret, ok := body[2].(*ast.ReturnStmt)
		if !ok || len(ret.Results) != 1 {
			return false
		}
		id, ok := ast.Unparen(ret.Results[0]).(*ast.Ident)
		if !ok || l.info.ObjectOf(id) != l.info.ObjectOf(made) {
			return false
		}
		// The local is used nowhere else, so nothing changes it.
		obj := l.info.ObjectOf(made)
		uses := 0
		ast.Inspect(decl.Body, func(n ast.Node) bool {
			if x, ok := n.(*ast.Ident); ok && l.info.use(x) == obj {
				uses++
			}
			return true
		})
		return uses == 1
	}
	return false
}

// libraryCall reports a function of another package whose code that
// package holds: not a method of an interface, which the package's own
// type may implement, and not one the model gives a value of its own, as
// sync/atomic's Load.
func (l *lowerer) libraryCall(fn *types.Func) bool {
	if fn == nil || fn.Pkg() == nil || fn.Pkg() == l.home.Pkg || syncFamily(fn.Pkg()) {
		return false
	}
	if recv := fn.Signature().Recv(); recv != nil && types.IsInterface(recv.Type()) {
		return false
	}
	return true
}

// panicsUnless reports a statement first among rest that panics where
// the error err names is not nil: if err != nil { ...; panic(...) }, where
// nothing before the panic returns or jumps.
func (l *lowerer) panicsUnless(err ast.Expr, rest []ast.Stmt) bool {
	id, ok := err.(*ast.Ident)
	if !ok || len(rest) == 0 {
		return false
	}
	is, ok := rest[0].(*ast.IfStmt)
	if !ok || is.Init != nil || is.Else != nil || len(is.Body.List) == 0 {
		return false
	}
	cond, ok := ast.Unparen(is.Cond).(*ast.BinaryExpr)
	if !ok || cond.Op != token.NEQ || !l.info.value(cond.Y).IsNil() {
		return false
	}
	if x, ok := ast.Unparen(cond.X).(*ast.Ident); !ok || l.info.ObjectOf(x) != l.info.ObjectOf(id) {
		return false
	}
	leaves := false
	ast.Inspect(is.Body, func(n ast.Node) bool {
		switch n.(type) {
		case *ast.ReturnStmt, *ast.BranchStmt, *ast.FuncLit:
			leaves = true
		}
		return !leaves
	})
	if leaves {
		return false
	}
	last, ok := is.Body.List[len(is.Body.List)-1].(*ast.ExprStmt)
	if !ok {
		return false
	}
	call, ok := last.X.(*ast.CallExpr)
	if !ok {
		return false
	}
	return builtinName(l.info.base, call.Fun) == "panic"
}

// fileOf gives the file of the package that holds pos.
func fileOf(files []*ast.File, pos token.Pos) *ast.File {
	for _, f := range files {
		if f.Pos() <= pos && pos < f.End() {
			return f
		}
	}
	return nil
}

// importNames gives the name each import of f is known by in f, by path.
func importNames(f *ast.File) map[string]string {
	names := map[string]string{}
	if f == nil {
		return names
	}
	for _, imp := range f.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		name := path[strings.LastIndex(path, "/")+1:]
		if imp.Name != nil {
			name = imp.Name.Name
		}
		names[path] = name
	}
	return names
}

// errorDecl is an error variable as a package declares it: value is what
// it is declared with, or nil, and the file it is declared in tells the
// names of its imports. id names its object.
type errorDecl struct {
	pkg     *types.Package
	id      string
	value   ast.Expr
	imports map[string]string
	file    *ast.File
	// next gives another variable of the package, by name, as declared.
	next func(name string) (errorDecl, string)
}

// readError is an error variable read from its declaration: box is its
// value, text its text, and known whether the model knows that text. why
// says what keeps it from being read; mutable says it is declared with no
// value, so the package may set it.
type readError struct {
	box, text string
	known     bool
	why       string
	mutable   bool
}

// importedError reads an error variable of another package from its
// source.
func (l *lowerer) importedError(v *types.Var, depth int) readError {
	d, why := l.importedDecl(v)
	if why != "" {
		return readError{why: why, mutable: why == "declared with no value of its own"}
	}
	return declaredError(d, depth, l.globalError)
}

// newErrorText gives the argument and text of errors.New of a constant
// in this package, where the type checker knows its value.
func (l *lowerer) newErrorText(value ast.Expr) (ast.Expr, string) {
	call, ok := ast.Unparen(value).(*ast.CallExpr)
	if !ok || len(call.Args) != 1 {
		return nil, ""
	}
	if fn := l.functionOf(call.Fun); fn != nil && fn.Pkg() != nil && fn.Pkg().Path() == "errors" && fn.Name() == "New" {
		if text := l.info.value(call.Args[0]).Value; text != nil && text.Kind() == constant.String {
			return call.Args[0], constant.StringVal(text)
		}
	}
	return nil, ""
}

// fixedError reports an unassigned sentinel, alias or wrapper whose
// declaration accounts for the whole error. The search for initializers
// checks the declaration without adding objects to the model.
func (l *lowerer) fixedError(v *types.Var) bool {
	d, why := l.ownDecl(v)
	if why != "" {
		return false
	}
	if arg, _ := l.newErrorText(d.value); arg != nil {
		return true
	}
	return declaredError(d, 0, func(string, errorObject) string { return "" }).why == ""
}

// ownDecl finds how the package declares v, an error variable that
// nothing in the package assigns.
func (l *lowerer) ownDecl(v *types.Var) (errorDecl, string) {
	value, declared := l.initial(v)
	if !declared || value == nil || l.assignedAt(v).IsValid() {
		return errorDecl{}, "declared with no value of its own"
	}
	file := fileOf(l.home.Files, v.Pos())
	next := func(name string) (errorDecl, string) {
		other, ok := l.home.Pkg.Scope().Lookup(name).(*types.Var)
		if !ok || !isError(other.Type()) {
			return errorDecl{}, "declared as " + name
		}
		return l.ownDecl(other)
	}
	return errorDecl{pkg: l.home.Pkg, id: globalSite + " " + v.Name(), value: value, imports: importNames(file), file: file, next: next}, ""
}

// importedDecl finds how another package declares v.
func (l *lowerer) importedDecl(v *types.Var) (errorDecl, string) {
	at := l.home.importedPosition(v.Pos())
	if at.Filename == "" {
		return errorDecl{}, "whose source the check cannot find"
	}
	// The export data names a file of the standard library from $GOROOT.
	file := at.Filename
	if rest, ok := strings.CutPrefix(file, "$GOROOT/"); ok {
		if goRoot() == "" {
			return errorDecl{}, "whose standard library source the check cannot find"
		}
		file = filepath.Join(goRoot(), rest)
	}
	f := l.source.file(file, "")
	if f == nil {
		return errorDecl{}, "whose source the check cannot parse"
	}
	next := func(name string) (errorDecl, string) {
		other, ok := l.packageMember(v.Pkg(), name).(*types.Var)
		if !ok || !isError(other.Type()) {
			return errorDecl{}, "declared as " + name
		}
		return l.importedDecl(other)
	}
	for _, decl := range f.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.VAR {
			continue
		}
		for _, spec := range gen.Specs {
			vs := spec.(*ast.ValueSpec)
			for i, n := range vs.Names {
				if n.Name != v.Name() {
					continue
				}
				if len(vs.Values) != len(vs.Names) {
					return errorDecl{}, "declared with no value of its own"
				}
				return errorDecl{pkg: v.Pkg(), id: globalSite + " " + v.Pkg().Path() + "." + v.Name(), value: vs.Values[i], imports: importNames(f), file: f, next: next}, ""
			}
		}
	}
	return errorDecl{}, "whose declaration the check cannot find"
}

// declaredError reads an error variable from how it is declared, by its
// syntax alone: errors.New of a string literal is an error with that text;
// fmt.Errorf of a string literal whose one %w names another error variable
// of the package wraps that error, as Go does; and the name of another
// error variable of the package is that variable. The caller supplies
// store to give each object its value in the model.
func declaredError(d errorDecl, depth int, store func(string, errorObject) string) readError {
	described := "declared as " + types.ExprString(d.value)
	if depth > 8 {
		return readError{why: described}
	}
	if id, ok := d.value.(*ast.Ident); ok && id.Name == "nil" {
		return readError{why: "declared as nil", mutable: true}
	}
	if sel, ok := d.value.(*ast.SelectorExpr); ok {
		// A sentinel of the standard library under another name, as
		// ErrEOF = io.EOF, is that sentinel.
		if x, ok := sel.X.(*ast.Ident); ok {
			for path, name := range d.imports {
				if known, ok := sentinels[path+"."+sel.Sel.Name]; ok && name == x.Name {
					id := globalSite + " " + known
					text, made := sentinelTexts[known]
					return readError{box: store(id, sentinel(known)), text: text, known: made}
				}
			}
		}
		return readError{why: described}
	}
	if id, ok := d.value.(*ast.Ident); ok && d.next != nil {
		other, why := d.next(id.Name)
		if why != "" {
			return readError{why: described}
		}
		return declaredError(other, depth+1, store)
	}
	call, ok := d.value.(*ast.CallExpr)
	if !ok {
		return readError{why: described}
	}
	fun, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || len(call.Args) == 0 {
		return readError{why: described}
	}
	lit, isLit := call.Args[0].(*ast.BasicLit)
	if !isLit || lit.Kind != token.STRING {
		return readError{why: described}
	}
	format, err := strconv.Unquote(lit.Value)
	if err != nil {
		return readError{why: described}
	}
	pkgName := types.ExprString(fun.X)
	switch {
	case pkgName == d.imports["errors"] && fun.Sel.Name == "New" && len(call.Args) == 1:
		if why := unkept(format); why != "" {
			return readError{why: "whose text " + why}
		}
		box := store(d.id, plainError(quote(format), "TRUE"))
		return readError{box: box, text: format, known: true}
	case pkgName == d.imports["fmt"] && fun.Sel.Name == "Errorf" && len(call.Args) == 2:
		before, after, found := strings.Cut(format, "%w")
		if !found || strings.Contains(strings.ReplaceAll(before+after, "%%", ""), "%") {
			return readError{why: described}
		}
		before, after = strings.ReplaceAll(before, "%%", "%"), strings.ReplaceAll(after, "%%", "%")
		arg, ok := call.Args[1].(*ast.Ident)
		if !ok || d.next == nil {
			return readError{why: described}
		}
		other, why := d.next(arg.Name)
		if why != "" {
			return readError{why: described}
		}
		inner := declaredError(other, depth+1, store)
		if inner.why != "" {
			return readError{why: described}
		}
		text := before + inner.text + after
		if why := unkept(text); why != "" {
			return readError{why: "whose text " + why}
		}
		known := "FALSE"
		if inner.known {
			known = "TRUE"
		}
		box := store(d.id, wrappedError(quote(text), inner.box, known))
		return readError{box: box, text: text, known: inner.known}
	}
	return readError{why: described}
}

// isTemplate reports a *Template of html/template or text/template, which
// the model holds as a library object it does not look into, as a handle,
// though it has an exported field: what a template does is its methods',
// which follow the outside call policy.
func isTemplate(t types.Type) bool {
	path, name := pointerName(t)
	return name == "Template" && (path == "html/template" || path == "text/template")
}

// parsedTemplate reports template.Must(template.New(name).Parse(text)) with
// text a constant, of one template package: a template made once from
// text the package holds, which is the one shape a package variable of a
// template is read in.
func (l *lowerer) parsedTemplate(must *ast.CallExpr) bool {
	of := func(call *ast.CallExpr, name string) string {
		fn := l.functionOf(call.Fun)
		if fn == nil || fn.Pkg() == nil || fn.Name() != name {
			return ""
		}
		return fn.Pkg().Path()
	}
	path := of(must, "Must")
	if (path != "html/template" && path != "text/template") || len(must.Args) != 1 {
		return false
	}
	parse, ok := ast.Unparen(must.Args[0]).(*ast.CallExpr)
	if !ok || of(parse, "Parse") != path || len(parse.Args) != 1 {
		return false
	}
	if tv := l.info.value(parse.Args[0]); tv.Value == nil || tv.Value.Kind() != constant.String {
		return false
	}
	sel, ok := ast.Unparen(parse.Fun).(*ast.SelectorExpr)
	if !ok {
		return false
	}
	// The New of the package, which makes a template, and not the method,
	// which adds one to a template made before.
	made, ok := ast.Unparen(sel.X).(*ast.CallExpr)
	if !ok || of(made, "New") != path || len(made.Args) != 1 {
		return false
	}
	return l.functionOf(made.Fun).Signature().Recv() == nil
}

// templateMethod refuses Execute and ExecuteTemplate of a template given
// data whose type has methods of the package, which the template's text
// may call, changing what the model cannot see, and reports whether it
// refused. The rest of a template's methods follow the policy.
func (l *lowerer) templateMethod(call *ast.CallExpr, fn *types.Func) bool {
	data := map[string]int{"Execute": 1, "ExecuteTemplate": 2}
	i, ok := data[fn.Name()]
	if !ok {
		// What another method gives, as Lookup's template, may be one the
		// program holds, which the policy's made-up value is not.
		if l.stubFor(fn) != nil {
			return false
		}
		l.refuse(call.Pos(), "%s is a method of a template other than Execute and ExecuteTemplate, which a scenario check does not read: add a stub for it, %s, to the scenario's Stubs", types.ExprString(call.Fun), quote(l.calleeName(fn)))
		return true
	}
	if i >= len(call.Args) {
		return false
	}
	// A writer of a type of the package runs its Write, which the model
	// does not follow. One behind an interface, as an http.ResponseWriter,
	// is any outside call's writer, as the policy says.
	if w := l.info.TypeOf(call.Args[0]); w != nil && !types.IsInterface(w) {
		// The Write that runs is the one the writer's type has, also one
		// a field it embeds promotes.
		obj, _, _ := types.LookupFieldOrMethod(w, true, l.home.Pkg, "Write")
		if write, ok := obj.(*types.Func); ok && write.Pkg() == l.home.Pkg {
			l.refuse(call.Pos(), "%s writes to %s, whose Write, a method of the package, the template runs: a scenario check does not follow what it changes; give it a writer of another package, or add a stub for it, %s, to the scenario's Stubs", types.ExprString(call.Fun), types.ExprString(call.Args[0]), quote(l.calleeName(fn)))
			return true
		}
	}
	t := l.info.TypeOf(call.Args[i])
	if why := l.callableBy(t, map[types.Type]bool{}); why != "" {
		l.refuse(call.Pos(), "%s gives the template %s, %s, which the template's text may call: a scenario check does not follow what it changes; give the template data with no methods of the package, or add a stub for it, %s, to the scenario's Stubs", types.ExprString(call.Fun), types.ExprString(call.Args[i]), why, quote(l.calleeName(fn)))
		return true
	}
	return false
}

// callableBy says what in a value of type t a template may call that the
// package declares: a method of a type of the package, any method of what
// an interface holds, or a function a field holds, which {{call}} runs. It
// gives "" where there is none.
func (l *lowerer) callableBy(t types.Type, seen map[types.Type]bool) string {
	if t == nil || seen[t] {
		return ""
	}
	seen[t] = true
	if named, ok := types.Unalias(t).(*types.Named); ok && named.Obj().Pkg() == l.home.Pkg {
		if types.NewMethodSet(types.NewPointer(named)).Len() > 0 {
			return "of type " + types.TypeString(t, l.qualify) + ", which has methods"
		}
	}
	u := t.Underlying()
	switch u.(type) {
	case *types.Interface:
		return "an interface, which may hold a value of the package with methods"
	case *types.Signature:
		return "a function, which {{call}} runs"
	case *types.Chan:
		return ""
	}
	var why string
	anyComponent(u, nil, func(part types.Type) bool {
		why = l.callableBy(part, seen)
		return why != ""
	})
	return why
}

// throughTemplate reports a field selection whose path reads a field of a
// template: a field of one, also through a pointer, and one promoted from
// a template a struct embeds. The embedded template itself is not one.
func (l *lowerer) throughTemplate(sel *types.Selection) bool {
	t := sel.Recv()
	for _, i := range sel.Index() {
		if p, ok := t.Underlying().(*types.Pointer); ok {
			t = p.Elem()
		}
		if isTemplate(types.NewPointer(t)) {
			return true
		}
		st, ok := t.Underlying().(*types.Struct)
		if !ok {
			return false
		}
		t = st.Field(i).Type()
	}
	return false
}

// stillObjects lists pointers of the standard library to a struct that the
// model may start at the struct's zero value: the package declares each as
// &T{}, nothing in it writes an exported field of the object, before or
// after init, and no exported function of it returns the object, so a
// pointer that code holds equals it only where that code read it here.
// A general rule would need the check to read the declaring package and
// the writes its functions make to its variables, so other such pointers
// stay refused.
var stillObjects = map[string]bool{
	// net reads DefaultResolver's fields and calls its methods, and writes
	// only its unexported lookupGroup; Dialer.resolver, unexported, is all
	// that returns it.
	"net.DefaultResolver": true,
}

// importedObject reads a variable of another package that stillObjects
// lists: an object of its own made before Setup, which holds T's zero
// value. It reports false for any other variable.
func (l *lowerer) importedObject(v *types.Var) (string, bool) {
	if !stillObjects[packagePath(v.Pkg())+"."+v.Name()] || !l.recordPointer(v.Type()) {
		return "", false
	}
	elem := types.Unalias(v.Type().Underlying().(*types.Pointer).Elem())
	// The package's own initialization may change the object before any
	// code runs, which the model, starting it at its zero value, would
	// not see.
	if at := l.initWritesThrough(v); at.IsValid() {
		l.refuse(at, "the package may change %s.%s here while it initializes, which a scenario check does not follow: it reads that variable as its package declares it", v.Pkg().Name(), v.Name())
		return l.zero(v.Type()), true
	}
	id := quote(globalSite + " &" + v.Pkg().Path() + "." + v.Name())
	if _, made := l.p.globals[id]; !made {
		// A field of the object whose address the code keeps, as
		// &net.DefaultResolver.PreferGo, lives in a cell, which the object
		// has from the start as one of the package's own variables does.
		l.globalCells(id, elem, l.zero(elem))
	}
	return id, true
}

// initWritesThrough gives the first initializer that could alter v.
func (l *lowerer) initWritesThrough(v *types.Var) token.Pos {
	for in := range l.valuesWriting(v, nil) {
		return in.Rhs.Pos()
	}
	if functions := l.initsWriting(v); len(functions) > 0 {
		return functions[0].Pos()
	}
	return token.NoPos
}
