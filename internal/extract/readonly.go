package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"go.kenn.io/go2tla/internal/process"
)

// Where a function of the module passes what it is given on to another
// function or method of the module, the write scan (writes.go) reads that
// callee only to certify that it reads what it is given, as
// validPublicKey(key) does. It does not look for writes. Every use of the
// parameter in the callee must be one of these reads:
//
//   - a value copied out of it, as key.N or len(xs), a string, a number or
//     a struct of those, used anywhere but as the target of a store;
//   - a comparison, as key == nil or key.Curve != elliptic.P256();
//   - a condition, as if p.ok, or a range over it that binds nothing it
//     holds by reference, or that binds a name that passes the same test;
//   - passing it, or a part of it, to len, cap, copy as the source, or a
//     conversion to a string or a number;
//   - passing it to a function or a method of another package, or calling
//     a method of another package on it, which the outside call policy
//     takes to read, unless the call is a listed writer or a filler;
//   - passing it to a function or a method of the module, or calling a
//     method of the module on it, that passes this test in turn.
//
// Any other use, as a store, &x, returning it, keeping it in a variable, a
// literal or a closure, a type assertion, or a call the check cannot name,
// fails the test, and the call is refused with the place of that use, as
// before. The check reads a callee up to readDepth calls deep and up to
// readBudget bodies for one operand, and never one it is reading already.

// readDepth is how many calls deep the test follows the parameter.
const readDepth = 6

// readBudget is how many function bodies the test reads for one operand.
const readBudget = 64

// certifier is what the tests of one operand share.
type certifier struct {
	*moduleSource
	// filling, where it is set, collects the stores to fields that the
	// test of the function it enters first accepts (see ownFields).
	filling       *[][]string
	done          map[string]certified
	budget, depth int
	// l is the lowering the write test reads bodies through (see
	// writeFunc); the read test leaves it nil.
	l *lowerer
	// fields holds what fieldValues found for each field it read.
	fields map[*types.Var][]fieldValue
}

// certified is what the test of one callee gave: whether it only reads its
// parameter, and where it does not.
type certified struct {
	ok bool
	at string
}

// Each operand needs a separate budget. A read proof, a write check and
// a list of filled fields answer different questions about the same source.
func (s *moduleSource) certifier() *certifier {
	return &certifier{moduleSource: s, budget: readBudget}
}

func (c *certifier) readFunc(fn *types.Func, index int, typ types.Type) certified {
	if fn.Signature().Recv() != nil {
		return c.method(fn, index)
	}
	return c.function(fn.Pkg(), fn.Name(), index, typ)
}

// function tests the function name of pkg for its parameter at index,
// given a value of type given where it is known.
func (c *certifier) function(pkg *types.Package, name string, index int, given types.Type) certified {
	if pkg == nil {
		return certified{}
	}
	typ := given
	switch obj := pkg.Scope().Lookup(name).(type) {
	case *types.Func:
		sig := obj.Signature()
		if sig.Variadic() && index >= sig.Params().Len()-1 {
			return certified{}
		}
		if index < sig.Params().Len() {
			// A type parameter is the type the caller gives.
			if _, generic := sig.Params().At(index).Type().(*types.TypeParam); !generic {
				typ = sig.Params().At(index).Type()
			}
		}
	case nil:
	default:
		// A variable that holds a function.
		return certified{}
	}
	return c.enter(pkg, "", name, index, typ)
}

// method tests the method fn of the module for its parameter at index, or
// its receiver at -1.
func (c *certifier) method(fn *types.Func, index int) certified {
	sig := fn.Signature()
	of, _ := receiverOf(sig.Recv())
	named, ok := types.Unalias(of).(*types.Named)
	if !ok || fn.Pkg() == nil || types.IsInterface(sig.Recv().Type()) {
		return certified{}
	}
	typ := sig.Recv().Type()
	if index >= 0 {
		if sig.Variadic() && index >= sig.Params().Len()-1 || index >= sig.Params().Len() {
			return certified{}
		}
		typ = sig.Params().At(index).Type()
	}
	return c.enter(fn.Pkg(), named.Obj().Name(), fn.Name(), index, typ)
}

// certify caches both successful and failed checks. A recursive call
// encounters the provisional refusal. Each check charges its budget
// per declaration, since a name can have several platform-specific bodies.
func (c *certifier) certify(key string, check func() certified) certified {
	if done, ok := c.done[key]; ok {
		return done
	}
	if c.depth >= readDepth || c.budget <= 0 {
		return certified{}
	}
	if c.done == nil {
		c.done = make(map[string]certified)
	}
	c.done[key] = certified{}
	c.depth++
	defer func() { c.depth-- }()
	result := check()
	c.done[key] = result
	return result
}

// enter tests each declaration of the function or method name, of the type
// recv where it is one, of pkg: all of them must pass, as files for two
// systems may declare it twice.
func (c *certifier) enter(pkg *types.Package, recv, name string, index int, typ types.Type) certified {
	dir := c.dirOf(pkg.Path())
	key := dir + "\x00" + recv + "\x00" + name + "\x00" + strconv.Itoa(index)
	if typ != nil {
		key += "\x00" + typ.String()
	}
	return c.certify(key, func() certified {
		var result certified
		files := c.readDir(sourceQuery{dir: dir, pkg: pkg.Name()})
		first := true
		for file, decl := range declarations(files, name, recv) {
			if decl.Body == nil {
				continue
			}
			c.budget--
			// Every body charges the budget. Report the first failure.
			if next := c.reads(pkg, file, decl, index, typ); first || result.ok {
				result, first = next, false
			}
		}
		return result
	})
}

// variadicAt reports an operand at index that a variadic parameter of decl
// takes.
func variadicAt(decl *ast.FuncDecl, index int) bool {
	list := decl.Type.Params.List
	if index < 0 || len(list) == 0 {
		return false
	}
	if _, ok := list[len(list)-1].Type.(*ast.Ellipsis); !ok {
		return false
	}
	return index >= decl.Type.Params.NumFields()-1
}

// A declaration can establish a local's type and the source of a fresh
// reader. Both proofs need the entire scope, including nested functions:
// a later declaration may shadow a name, or a store may precede it.
type localName struct {
	count      uint32
	shadows    bool // declared in the body
	unique     bool // no competing local, package or file binding
	reassigned bool
	notFresh   bool           // address taken, assigned by range or used as a parameter
	fresh      bool           // proven to hold a newly constructed reader
	src        ast.Expr       // initializer of a single-valued binding
	spec       *ast.ValueSpec // explicit type, if any
}

type bindings map[string]localName

func localNames(decl *ast.FuncDecl) (bindings, []*ast.AssignStmt) {
	names := bindings{}
	var short []*ast.AssignStmt
	declare := func(id *ast.Ident, body bool) {
		local := names[id.Name]
		local.count++
		local.shadows = local.shadows || body
		names[id.Name] = local
	}
	excludeReader := func(id *ast.Ident) {
		local := names[id.Name]
		local.notFresh = true
		names[id.Name] = local
	}
	for _, id := range process.NamedFields(decl.Recv, decl.Type.Params, decl.Type.Results) {
		declare(id, false)
	}
	ast.Inspect(decl.Body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.AssignStmt, *ast.ValueSpec:
			a, assign := x.(*ast.AssignStmt)
			spec, _ := x.(*ast.ValueSpec)
			if assign && a.Tok == token.DEFINE && len(a.Lhs) == 1 && len(a.Rhs) == 1 {
				short = append(short, a)
			}
			for b := range process.Bindings(n) {
				id, ok := ast.Unparen(b.Dst).(*ast.Ident)
				if !ok {
					continue
				}
				local := names[id.Name]
				if assign && a.Tok != token.DEFINE {
					local.reassigned = true
				} else {
					local.count++
					local.shadows = true
					local.spec = spec
					if b.Result < 0 {
						local.src = b.Src
					}
				}
				names[id.Name] = local
			}
		case *ast.RangeStmt:
			for _, e := range []ast.Expr{x.Key, x.Value} {
				if id, ok := ast.Unparen(e).(*ast.Ident); ok {
					if x.Tok == token.DEFINE {
						declare(id, true)
					} else {
						excludeReader(id)
					}
				}
			}
		case *ast.UnaryExpr:
			if id, ok := ast.Unparen(x.X).(*ast.Ident); ok && x.Op == token.AND {
				excludeReader(id)
			}
		case *ast.FuncLit:
			// A closure's results count as locals. The shadow check
			// considers only its parameters.
			for _, id := range process.NamedFields(x.Type.Params) {
				declare(id, true)
			}
			for _, id := range process.NamedFields(x.Type.Results) {
				declare(id, false)
			}
		case *ast.FuncType:
			for _, id := range process.NamedFields(x.Params) {
				excludeReader(id)
			}
		}
		return true
	})
	return names, short
}

// standardPath uses the Go command's dotless first component test.
// A local module may also have such a path.
func standardPath(path string) bool {
	first, _, _ := strings.Cut(path, "/")
	return !strings.Contains(first, ".")
}

// stdFunc reports a function name, with no receiver, that the source of
// the standard library package path declares, outside sync, that is no
// decoder and takes no func.
func (c *certifier) stdFunc(path, name string) (bool, *ast.FieldList) {
	if blocksRead(path, name) || !standardPath(path) || goRoot() == "" {
		return false, nil
	}
	dir := filepath.Join(goRoot(), "src", filepath.FromSlash(path))
	for _, decl := range declarations(c.readDir(sourceQuery{dir: dir, ident: name}), name, "") {
		// A callback may run on the value passed to the function.
		for _, field := range decl.Type.Params.List {
			if _, callback := field.Type.(*ast.FuncType); callback {
				return false, nil
			}
		}
		return true, decl.Type.Results
	}
	return false, nil
}

// sourceAlias reports results of a standard library function, read from
// its source, that may alias a value of type arg it is given. Only error,
// a basic type and a slice of one are read; any other result may.
func sourceAlias(results *ast.FieldList, arg types.Type) bool {
	if results == nil {
		return false
	}
	basic := func(e ast.Expr) types.Type {
		if id, ok := e.(*ast.Ident); ok {
			if tn, ok := types.Universe.Lookup(id.Name).(*types.TypeName); ok {
				return tn.Type()
			}
		}
		return nil
	}
	for _, field := range results.List {
		var t types.Type
		switch x := field.Type.(type) {
		case *ast.Ident:
			t = basic(x)
		case *ast.ArrayType:
			if elem := basic(x.Elt); x.Len == nil && elem != nil {
				t = types.NewSlice(elem)
			}
		}
		if t == nil || mayAlias(t, arg) {
			return true
		}
	}
	return false
}

// topLevel reports a name a file of pkg declares outside any function: a
// variable, a constant, a type or a function, which export data may leave
// out where the package keeps it to itself.
func (c *certifier) topLevel(pkg *types.Package, name string, functionsOnly bool) bool {
	for _, file := range c.readDir(sourceQuery{dir: c.dirOf(pkg.Path()), pkg: pkg.Name()}) {
		for _, d := range file.Decls {
			switch x := d.(type) {
			case *ast.FuncDecl:
				if x.Recv == nil && x.Name.Name == name {
					return true
				}
			case *ast.GenDecl:
				if functionsOnly {
					continue
				}
				for _, spec := range x.Specs {
					switch sp := spec.(type) {
					case *ast.ValueSpec:
						for _, id := range sp.Names {
							if id.Name == name {
								return true
							}
						}
					case *ast.TypeSpec:
						if sp.Name.Name == name {
							return true
						}
					}
				}
			}
		}
	}
	return false
}

// shares reports whether a library result may hold the argument or
// something it reaches. A shallow copy shares only its elements.
func (w libraryRule) shares(fn *types.Func, t types.Type) bool {
	if w.kind == freshResult || w.kind == shallowCopy && t != nil && !elemsAlias(t, t) {
		return false
	}
	return resultsAlias(fn.Signature().Results(), t)
}

// elemsAlias reports a shallow copy of type result, a slice, a map or a
// string of the type the copy was given, whose elements may alias a value
// of type arg.
func elemsAlias(result, arg types.Type) bool {
	// An error a clone copies, also one a struct element holds, may point
	// to a value of the module.
	held := func(t types.Type) bool { return holdsError(t, nil) || mayAlias(t, arg) }
	switch u := result.Underlying().(type) {
	case *types.Slice:
		return held(u.Elem())
	case *types.Map:
		return held(u.Key()) || held(u.Elem())
	case *types.Basic:
		return false
	}
	return true
}

// holdsError reports an error in a value of type t, held directly or in a
// field or an element held by value.
func holdsError(t types.Type, seen map[types.Type]bool) bool {
	if isError(t) {
		return true
	}
	if seen[t] {
		return false
	}
	if seen == nil {
		seen = map[types.Type]bool{}
	}
	seen[t] = true
	switch u := t.Underlying().(type) {
	case *types.Struct:
		for field := range u.Fields() {
			if holdsError(field.Type(), seen) {
				return true
			}
		}
	case *types.Array:
		return holdsError(u.Elem(), seen)
	}
	return false
}

// paramAt returns the identifier and type expression at index, or the
// receiver at -1. An unnamed parameter has a type but no identifier.
func paramAt(decl *ast.FuncDecl, index int) (*ast.Ident, ast.Expr) {
	list := decl.Type.Params
	if index < 0 {
		list, index = decl.Recv, 0
	}
	if list != nil {
		for _, field := range list.List {
			if index < len(field.Names) {
				return field.Names[index], field.Type
			}
			if index == 0 {
				return nil, field.Type
			}
			index -= max(1, len(field.Names))
		}
	}
	return nil, nil
}

// typeExpr gives the type a type expression names, where the test can tell:
// a named type, a pointer, a slice or a map of those.
func (r *reader) typeExpr(e ast.Expr) types.Type {
	switch x := e.(type) {
	case nil:
		return nil
	case *ast.StarExpr:
		if t := r.typeExpr(x.X); t != nil {
			return types.NewPointer(t)
		}
	case *ast.ArrayType:
		if x.Len == nil {
			if t := r.typeExpr(x.Elt); t != nil {
				return types.NewSlice(t)
			}
		}
	case *ast.MapType:
		k, v := r.typeExpr(x.Key), r.typeExpr(x.Value)
		if k != nil && v != nil {
			return types.NewMap(k, v)
		}
	case *ast.Ident:
		if tn, ok := types.Universe.Lookup(x.Name).(*types.TypeName); ok {
			return tn.Type()
		}
		return r.typeOf(x)
	case *ast.SelectorExpr:
		return r.typeOf(x)
	}
	return nil
}

// inert reports a type of a value that gives whoever holds it nothing the
// model follows the state of: an error, or a library object, a pointer to
// a struct of another package that no other package can look into, as an
// *sql.DB. A sync value is not one: whoever holds it can lock it.
func (c *certifier) inert(t types.Type) bool {
	if t == nil {
		return false
	}
	if isError(t) {
		return true
	}
	named := pointedType(t)
	if named == nil || named.Obj().Pkg() == nil || c.within(named.Obj().Pkg().Path()) || named.TypeArgs().Len() > 0 {
		return false
	}
	// A sync value, as a *sync.Mutex or a *semaphore.Weighted, lets whoever
	// holds it lock it, and the model follows a time.Time a *time.Time
	// points to.
	switch path := named.Obj().Pkg().Path(); {
	case path == "sync", path == "sync/atomic", strings.HasPrefix(path, "golang.org/x/sync/"):
		return false
	case path == "time" && named.Obj().Name() == "Time":
		return false
	}
	st, ok := named.Underlying().(*types.Struct)
	return ok && sealed(st, nil)
}

// pathType gives the type of a field, an element or what a pointer points
// to, reached from a name the test tracks and binds once, or nil.
func (r *reader) pathType(e ast.Expr) types.Type {
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident:
		if r.locals[x.Name].unique {
			return r.tracked[x.Name]
		}
	case *ast.SelectorExpr:
		field, _, _ := r.member(r.pathType(x.X), x.Sel.Name)
		return field
	case *ast.IndexExpr:
		return elemOf(r.pathType(x.X))
	case *ast.StarExpr:
		return derefType(r.pathType(x.X))
	}
	return nil
}

// typedParams types parameters whose names are unambiguous in the body.
func typedParams(decl *ast.FuncDecl, sig *types.Signature, names bindings) map[string]types.Type {
	if sig == nil || decl.Recv == nil && decl.Type.Params.NumFields() == 0 {
		return nil
	}
	byName := map[string]types.Type{}
	for i, id := range process.NamedFields(decl.Recv) {
		if i == 0 && sig.Recv() != nil && !names[id.Name].shadows {
			byName[id.Name] = sig.Recv().Type()
		}
	}
	for i, id := range process.NamedFields(decl.Type.Params) {
		if i < sig.Params().Len() && !names[id.Name].shadows {
			byName[id.Name] = sig.Params().At(i).Type()
		}
	}
	return byName
}

// paramName gives "_" for an unnamed parameter and "" for a missing one.
func paramName(decl *ast.FuncDecl, index int) string {
	id, typ := paramAt(decl, index)
	if id != nil {
		return id.Name
	}
	if typ != nil {
		return "_"
	}
	return ""
}

// reader tests one body.
type reader struct {
	c   *certifier
	pkg *types.Package
	// imports names each package the file imports by its name in the file.
	imports map[string]string
	// tracked are the names that hold what the parameter reaches, with
	// their types where they are known.
	tracked map[string]types.Type
	// locals counts declarations by name.
	locals bindings
	// params types the other parameters of the function, for the scan of
	// a method called on one.
	params map[string]types.Type
	// used is set where the result of the call being tested is kept.
	used bool
	// root names the parameter under test, and fields, where it is set,
	// collects the fields of what it points to that the function stores
	// to: the test then accepts such stores (see ownFields).
	root   string
	fields *[][]string
	// callee is what the test of a callee given it gave, where that test
	// failed.
	callee *certified
}

// follow keeps what the test of a callee gave where it failed, and reports
// whether it passed.
func (r *reader) follow(result certified) bool {
	if !result.ok {
		r.callee = &result
	}
	return result.ok
}

func sourceLine(fset *token.FileSet, n ast.Node) string {
	p := fset.Position(n.Pos())
	return filepath.Base(p.Filename) + ":" + strconv.Itoa(p.Line)
}

// reads tests the parameter of decl at index, of type typ. A failure
// names where the function uses it other than to read it, in its
// own body, or in a callee it passes it to. The place is "" where a callee
// is one the test does not follow.
func (c *certifier) reads(pkg *types.Package, file *ast.File, decl *ast.FuncDecl, index int, typ types.Type) certified {
	at := func(n ast.Node) string {
		return sourceLine(c.fset, n)
	}
	if variadicAt(decl, index) {
		// A variadic parameter holds the value in a slice of its own.
		return certified{at: at(decl)}
	}
	id, expr := paramAt(decl, index)
	if expr == nil {
		return certified{at: at(decl)}
	}
	if id == nil || id.Name == "_" {
		return certified{ok: true}
	}
	name := id.Name
	locals, _ := localNames(decl)
	if locals[name].shadows {
		return certified{at: at(decl)}
	}
	// Only the function ownFields tests collects stores; the helpers it
	// passes values on to take the read test.
	fields := c.filling
	c.filling = nil
	r := &reader{c: c, pkg: pkg, imports: importPaths(pkg, file), tracked: map[string]types.Type{name: typ}, locals: locals, root: name, fields: fields}
	for name, local := range locals {
		// A name the package or the file binds too may be that binding
		// where the use is, outside the scope of the local.
		if local.count == 1 && pkg.Scope().Lookup(name) == nil && r.imports[name] == "" && !c.topLevel(pkg, name, false) {
			local.unique = true
			locals[name] = local
		}
	}
	if r.tracked[name] == nil {
		// A helper the type checker's view of the package does not have,
		// given a value the caller could not type: its declaration names
		// the parameter's type.
		// A parameter's name does not hide the type of its signature, as
		// for config config.
		r.locals = nil
		if t := r.typeExpr(expr); t != nil {
			r.tracked[name] = t
		}
		r.locals = locals
	}
	// A range binds a name the test tracks too, which must be read only
	// in turn: the uses are checked until no name is added.
	for {
		before := len(r.tracked)
		if n := firstNonRead(decl.Body, r.readsIdent); n != nil {
			if r.callee != nil {
				return *r.callee
			}
			return certified{at: at(n)}
		}
		if len(r.tracked) == before {
			return certified{ok: true}
		}
	}
}

// firstNonRead stops at the first identifier that fails the read test.
// Check each use while its ancestors are still on the traversal stack.
func firstNonRead(body *ast.BlockStmt, reads func(*ast.Ident, []ast.Node) bool) *ast.Ident {
	var bad *ast.Ident
	ast.PreorderStack(body, nil, func(n ast.Node, stack []ast.Node) bool {
		if bad != nil {
			return false
		}
		if id, ok := n.(*ast.Ident); ok && !reads(id, stack) {
			bad = id
			return false
		}
		return true
	})
	return bad
}

func (r *reader) readsIdent(id *ast.Ident, stack []ast.Node) bool {
	if _, tracked := r.tracked[id.Name]; !tracked {
		return true
	}
	// The selector names a field or method. A range binding is tracked
	// from the range expression. Literal keys still count as uses since
	// without types a map key is indistinguishable from a field name.
	switch parent := stack[len(stack)-1].(type) {
	case *ast.SelectorExpr:
		if parent.Sel == id {
			return true
		}
	case *ast.RangeStmt:
		if parent.Tok == token.DEFINE && (parent.Key == id || parent.Value == id) {
			return true
		}
	}
	if inClosure(stack) {
		return false // a closure keeps it
	}
	if r.fields != nil && id.Name == r.root {
		return r.useFilled(id, stack)
	}
	return r.readPath(id, stack)
}

func (r *reader) readPath(id *ast.Ident, stack []ast.Node) bool {
	// Climb the path from id: its fields, elements, parts and what it
	// points to. A method stops the climb.
	var top ast.Expr = id
	t := r.tracked[id.Name]
	// own holds while the path stays in the function's own copy of a
	// struct it was given by value, through fields held by value: a store
	// there changes the copy only.
	own := structValue(t)
	i := len(stack) - 1
	for ; i >= 0; i-- {
		switch p := stack[i].(type) {
		case *ast.ParenExpr:
		case *ast.StarExpr:
			t, own = derefType(t), false
		case *ast.IndexExpr:
			if p.X != top {
				return valueRead(t, top, stack[:i+1])
			}
			t, own = elemOf(t), false
		case *ast.SliceExpr:
			if p.X != top {
				return valueRead(t, top, stack[:i+1])
			}
			t, own = sliceOf(t), false
		case *ast.SelectorExpr:
			field, method, indirect := r.member(t, p.Sel.Name)
			if method != nil {
				return r.methodCall(method, p, t, stack[:i])
			}
			own = own && structValue(t) && !indirect
			t = field
		default:
			if own && assigned(top, p) {
				return true
			}
			return r.context(t, top, stack[:i+1])
		}
		top = stack[i].(ast.Expr)
	}
	return false
}

// useFilled reports a use of the pointer under test, where the test
// collects stores: a store to a field of what it points to, through fields
// held by value, of a value that holds no reference, which it records, a
// comparison of the pointer, or a read the test passes. A call given the
// pointer, or called on it, is none.
func (r *reader) useFilled(id *ast.Ident, stack []ast.Node) bool {
	t := r.tracked[id.Name]
	if p, ok := types.Unalias(t).(*types.Pointer); !ok || !structValue(p.Elem()) {
		return false
	}
	var top ast.Expr = id
	var path []string
	i := len(stack) - 1
	for ; i >= 0; i-- {
		switch p := stack[i].(type) {
		case *ast.ParenExpr:
		case *ast.SelectorExpr:
			// The first field is reached through the pointer under test;
			// any later one must not be reached through another.
			of := t
			if len(path) == 0 {
				of = types.Unalias(t).(*types.Pointer).Elem()
			}
			field, method, indirect := r.member(of, p.Sel.Name)
			if method != nil {
				return false
			}
			if !structValue(of) || indirect {
				return r.readPath(id, stack)
			}
			path = append(path, p.Sel.Name)
			t = field
		default:
			if len(path) == 0 {
				// The pointer itself: only a comparison reads it.
				_, compared := p.(*ast.BinaryExpr)
				return compared
			}
			if assigned(top, p) {
				if t == nil || !valueOnly(t) {
					return false
				}
				*r.fields = append(*r.fields, path)
				return true
			}
			return r.readPath(id, stack)
		}
		top = stack[i].(ast.Expr)
	}
	return false
}

// structValue reports a struct held by value, not through a pointer.
func structValue(t types.Type) bool {
	if t == nil {
		return false
	}
	_, ok := t.Underlying().(*types.Struct)
	return ok
}

// assigned reports top as the target of an assignment or an increment, not
// of &.
func assigned(top ast.Expr, parent ast.Node) bool {
	switch p := parent.(type) {
	case *ast.AssignStmt:
		return slices.Contains(p.Lhs, top)
	case *ast.IncDecStmt:
		return p.X == top
	}
	return false
}

// valueRead reports a value copied out of what the parameter reaches, used
// as a read.
func valueRead(t types.Type, top ast.Expr, stack []ast.Node) bool {
	return valueOnly(t) && !storedTo(top, stack)
}

// storedTo also treats taking an address and binding a range variable
// as potential stores.
func storedTo(top ast.Expr, stack []ast.Node) bool {
	if len(stack) == 0 {
		return false
	}
	switch p := stack[len(stack)-1].(type) {
	case *ast.UnaryExpr:
		return p.Op == token.AND
	case *ast.RangeStmt:
		return p.Key == top || p.Value == top
	}
	return assigned(top, stack[len(stack)-1])
}

// context reports a use of top, of type t, where stack ends with the node
// that holds it, that only reads.
func (r *reader) context(t types.Type, top ast.Expr, stack []ast.Node) bool {
	if valueRead(t, top, stack) {
		return true
	}
	if len(stack) == 0 {
		return false
	}
	switch p := stack[len(stack)-1].(type) {
	case *ast.BinaryExpr:
		return true
	case *ast.UnaryExpr:
		return p.Op == token.NOT || p.Op == token.SUB || p.Op == token.XOR || p.Op == token.ADD
	case *ast.IfStmt, *ast.SwitchStmt, *ast.ForStmt, *ast.CaseClause:
		// A condition, a tag or a case reads it.
		return !storedTo(top, stack)
	case *ast.RangeStmt:
		return p.X == top && r.ranged(p, t)
	case *ast.ReturnStmt:
		// Giving back an error, or a library object such as an *sql.DB,
		// gives the caller nothing the model follows the state of.
		return r.c.inert(t)
	case *ast.CallExpr:
		if index := slices.Index(p.Args, top); index >= 0 {
			r.used = resultUsed(stack)
			return r.passed(p, index, t)
		}
	}
	return false
}

// resultUsed reports a call, the last of stack, whose result the code
// keeps: not a statement of its own, nor assigned only to _.
func resultUsed(stack []ast.Node) bool {
	if len(stack) < 2 {
		return true
	}
	call := stack[len(stack)-1]
	switch p := stack[len(stack)-2].(type) {
	case *ast.ExprStmt, *ast.GoStmt, *ast.DeferStmt:
		return false
	case *ast.AssignStmt:
		for i, rhs := range p.Rhs {
			if rhs != call {
				continue
			}
			if len(p.Lhs) == len(p.Rhs) {
				return !isBlank(p.Lhs[i])
			}
			for _, lhs := range p.Lhs {
				if !isBlank(lhs) {
					return true
				}
			}
			return false
		}
	}
	return true
}

// mayAlias reports a result of type result that may hold a reference into
// a value of type arg: a reference in it may point to a type the value's
// memory holds, or it is an interface other than error, or a func, which
// may hold anything. A []byte result does not alias an *ecdsa.PublicKey;
// a []*Counter clone of a []*Counter may alias it.
func mayAlias(result, arg types.Type) bool {
	if arg == nil {
		return true
	}
	if result == arg {
		return anyReference(result, func(types.Type) bool { return true })
	}
	refs := make([]types.Type, 0, 2)
	contains := func(t types.Type) bool {
		if t == nil {
			return false // Only an opaque result implies aliasing.
		}
		for _, ref := range refs {
			if types.Identical(ref, t) {
				return true
			}
		}
		return false
	}
	if anyReference(result, func(ref types.Type) bool {
		if ref == nil {
			return true // An opaque result can hold anything.
		}
		if !contains(ref) {
			refs = append(refs, ref)
		}
		return false
	}) {
		return true
	}
	return len(refs) != 0 && anyReference(arg, contains)
}

// anyReference visits the types reached through references, stopping at
// the first match. A nil target denotes a function or a non-error interface
// whose contents are unknown.
func anyReference(t types.Type, match func(types.Type) bool) bool {
	seen := map[types.Type]bool{}
	var walk func(types.Type, bool) bool
	walk = func(t types.Type, behind bool) bool {
		// A copy of an array shares none of its elements. A pointer
		// to that same array type can still expose them through a slice.
		if shared, visited := seen[t]; visited && (shared || !behind) {
			return false
		}
		seen[t] = behind
		// A comparable library struct with private storage (time.Time)
		// exposes no writable memory. A bytes.Buffer can expose its bytes,
		// and unique.Handle[T] gives back its type argument's value.
		if named, ok := types.Unalias(t).(*types.Named); ok && named.Obj().Pkg() != nil && standardPath(named.Obj().Pkg().Path()) {
			if st, ok := named.Underlying().(*types.Struct); ok && named.TypeArgs().Len() == 0 && sealed(st, nil) && types.Comparable(named) {
				return false
			}
		}
		switch u := t.Underlying().(type) {
		case *types.Map:
			return match(u.Key()) || match(u.Elem()) || walk(u.Key(), true) || walk(u.Elem(), true)
		case *types.Array:
			return behind && match(u.Elem()) || walk(u.Elem(), behind)
		case *types.Struct:
			for field := range u.Fields() {
				if walk(field.Type(), behind) {
					return true
				}
			}
		case interface{ Elem() types.Type }: // pointer, slice or channel
			return match(u.Elem()) || walk(u.Elem(), true)
		case *types.Interface:
			return !isError(t) && match(nil)
		case *types.Signature:
			return match(nil)
		}
		return false
	}
	return walk(t, false)
}

// resultsAlias reports a result of a call of a signature with results that
// may alias a value of type arg it is given.
func resultsAlias(results *types.Tuple, arg types.Type) bool {
	for v := range results.Variables() {
		if mayAlias(v.Type(), arg) {
			return true
		}
	}
	return false
}

// ranged reports a range over a tracked value of type t that binds only
// values, or names the test then tracks.
func (r *reader) ranged(rs *ast.RangeStmt, t types.Type) bool {
	if t == nil {
		return (rs.Key == nil || isBlank(rs.Key)) && (rs.Value == nil || isBlank(rs.Value))
	}
	key, value := indexTypes(t, types.Typ[types.Rune])
	if key == nil {
		return false
	}
	for _, bound := range []struct {
		e ast.Expr
		t types.Type
	}{{rs.Key, key}, {rs.Value, value}} {
		if bound.e == nil || isBlank(bound.e) || valueOnly(bound.t) {
			continue
		}
		id, ok := bound.e.(*ast.Ident)
		if !ok || rs.Tok != token.DEFINE {
			return false
		}
		if was, seen := r.tracked[id.Name]; seen && (was == nil || !types.Identical(was, bound.t)) {
			return false
		}
		r.tracked[id.Name] = bound.t
	}
	return true
}

// isBlank reports _.
func isBlank(e ast.Expr) bool { return identIs(e, "_") }

// passed reports a tracked value of type t given to a call at index that
// only reads it.
func (r *reader) passed(call *ast.CallExpr, index int, t types.Type) bool {
	switch f := unindexed(call.Fun).(type) {
	case *ast.Ident:
		if r.locals[f.Name].count != 0 {
			return false
		}
		if _, isTracked := r.tracked[f.Name]; isTracked {
			return false
		}
		// A function or a type of the package hides a built-in of its name.
		if obj := r.pkg.Scope().Lookup(f.Name); obj != nil || r.c.topLevel(r.pkg, f.Name, true) {
			if tn, ok := obj.(*types.TypeName); ok {
				return copiedBasic(tn.Type())
			}
			return r.follow(r.c.function(r.pkg, f.Name, index, t))
		}
		switch obj := types.Universe.Lookup(f.Name).(type) {
		case *types.Builtin:
			switch f.Name {
			case "len", "cap", "min", "max", "print", "println":
				return true
			case "copy":
				// Copying out pointers keeps them in another slice.
				return index == 1 && t != nil && valueOnly(elemOf(t))
			case "append":
				return index > 0 && call.Ellipsis.IsValid() && t != nil && valueOnly(elemOf(t))
			}
			return false
		case *types.TypeName:
			// A conversion to a string or a number copies.
			return copiedBasic(obj.Type())
		}
		// A function the package keeps to itself, which the type checker's
		// view of it may not have.
		return r.follow(r.c.function(r.pkg, f.Name, index, t))
	case *ast.SelectorExpr:
		if pkg, ok := f.X.(*ast.Ident); ok && r.imports[pkg.Name] != "" && r.locals[pkg.Name].count == 0 {
			if _, isTracked := r.tracked[pkg.Name]; !isTracked {
				path := r.imports[pkg.Name]
				if !r.c.within(path) {
					// The read test rules out every argument of a filler,
					// even one the call does not fill.
					w := ruleFor(path + "." + f.Sel.Name)
					mayWrite := w.at(index) || w.fill != noFill
					p := importedFrom(r.pkg, path)
					if p == nil || p.Scope().Lookup(f.Sel.Name) == nil {
						// The type checker's view of the package may not
						// have its imports, or of an import only what the
						// package needs of it. A function of the standard
						// library, found in its source, reads a value
						// whose methods are not of the module, whatever
						// the call takes it as. A type, a sync operation
						// and a package the test cannot find do not.
						ok, results := r.c.stdFunc(path, f.Sel.Name)
						return ok && (!r.used || w.kind == freshResult || !sourceAlias(results, t)) && !mayWrite && r.foreign(t) && passive(t)
					}
					switch obj := p.Scope().Lookup(f.Sel.Name).(type) {
					case *types.TypeName:
						// A conversion keeps what it converts, unless it
						// is to a string or a number.
						return copiedBasic(obj.Type())
					case *types.Func:
						return !mayWrite && r.outside(obj, index, t, w)
					}
					return false
				}
				p := importedFrom(r.pkg, path)
				if p != nil {
					if tn, ok := p.Scope().Lookup(f.Sel.Name).(*types.TypeName); ok {
						basic := copiedBasic(tn.Type())
						return basic
					}
				}
				return r.follow(r.c.function(p, f.Sel.Name, index, t))
			}
		}
		recv := r.exprType(f.X)
		if recv == nil {
			// A name bound by range, or a field reached from a tracked name.
			recv = r.pathType(f.X)
		}
		_, m, _ := r.member(recv, f.Sel.Name)
		if m == nil {
			return false
		}
		if !r.c.within(m.Pkg().Path()) {
			w := ruleFor(writerKey(m))
			return !w.writesArgument(m, index) && r.outside(m, index, t, w)
		}
		return r.follow(r.c.method(m, index))
	}
	return false
}

// outside reports a call of fn, of another package, given a tracked value
// of type t at index, that the test takes to read it. A sync operation is
// no read. A parameter of an interface type may have its methods run, as
// fmt.Fprint runs Write: that reads only where the value's methods are of
// another package too, as those of an *ecdsa.PublicKey are.
func (r *reader) outside(fn *types.Func, index int, t types.Type, w libraryRule) bool {
	if !canReadOutside(fn, t) {
		return false
	}
	// A call that takes a func may run it on what it is given, as
	// slices.ContainsFunc runs it on each element.
	for v := range fn.Signature().Params().Variables() {
		if _, callback := v.Type().Underlying().(*types.Signature); callback {
			return false
		}
	}
	param := paramType(fn.Signature(), index)
	// What the call gives back may hold what it was given, as slices.Clone
	// does.
	if r.used && w.shares(fn, t) {
		return false
	}
	if param == nil || !types.IsInterface(param) {
		return true
	}
	return r.foreign(t)
}

// copiedBasic reports a conversion to a type a value is copied into: a
// string or a number, and not an unsafe.Pointer, through which code writes.
func copiedBasic(t types.Type) bool {
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Kind() != types.UnsafePointer
}

// blocksRead rules out calls by name even when only their source is available.
func blocksRead(path, name string) bool {
	return path == "sync" || path == "sync/atomic" || path == "reflect" || decoder(name)
}

// canReadOutside checks the conditions both readers require before judging
// callbacks and the methods a library may call on its argument.
func canReadOutside(fn *types.Func, t types.Type) bool {
	if fn.Pkg() == nil || blocksRead(fn.Pkg().Path(), fn.Name()) || !passive(t) {
		return false
	}
	// The implementation of an interface method may write the argument.
	recv := fn.Signature().Recv()
	return recv == nil || !types.IsInterface(recv.Type())
}

// passive reports a value of a known type a call cannot run or wait on:
// no func, and no channel in it at any depth, as a struct of a channel
// or a type parameter whose core holds one.
func passive(t types.Type) bool {
	if t == nil {
		// A value the test cannot type may be a method value.
		return false
	}
	if _, ok := t.Underlying().(*types.Signature); ok {
		return false
	}
	return !holdsChan(t, map[types.Type]bool{})
}

// holdsChan reports a type whose values hold a channel another package
// can reach: in the value, behind a pointer, in an element or a key, or
// in an exported or embedded field. A field another package cannot name
// is its own package's.
func holdsChan(t types.Type, seen map[types.Type]bool) bool {
	if seen[t] {
		return false
	}
	seen[t] = true
	if tp, ok := types.Unalias(t).(*types.TypeParam); ok {
		if core := coreOf(tp); core != t {
			return holdsChan(core, seen)
		}
		return false
	}
	if _, ok := t.Underlying().(*types.Chan); ok {
		return true
	}
	return anyComponent(t.Underlying(), visibleField, func(part types.Type) bool {
		return holdsChan(part, seen)
	})
}

// foreign reports a value of a known type that is no interface, not of a
// type of the module, and whose methods are not of the module, as an
// *ecdsa.PublicKey or a []byte.
func (r *reader) foreign(t types.Type) bool {
	if t == nil || types.IsInterface(t) {
		return false
	}
	// A named type of another package, as an *ecdsa.PublicKey, is a value
	// of that package, whatever it embeds, as the outside call policy
	// takes it.
	if named := namedOf(t); named != nil && named.Obj().Pkg() != nil && !r.c.within(named.Obj().Pkg().Path()) {
		return true
	}
	// A value of the module, given as an interface, is read where it has
	// no method of the module and none it brings along from an interface,
	// which may hold a module type: a call can run neither. A decoder,
	// which fills it, and reflect are refused before this.
	for _, of := range []types.Type{t, types.NewPointer(t)} {
		for sel := range types.NewMethodSet(of).Methods() {
			m := sel.Obj().(*types.Func)
			if iface, local := r.c.methodSource(m); iface != nil || local {
				return false
			}
		}
	}
	return true
}

// methodCall reports a call of the method m on what sel is made on, a
// tracked value of type t, that only reads it.
func (r *reader) methodCall(m *types.Func, sel *ast.SelectorExpr, t types.Type, stack []ast.Node) bool {
	if len(stack) == 0 {
		return false
	}
	call, ok := stack[len(stack)-1].(*ast.CallExpr)
	if !ok || unindexed(call.Fun) != ast.Expr(sel) {
		// A method value keeps it.
		return false
	}
	if ruleFor(writerKey(m)).at(-1) || types.IsInterface(m.Signature().Recv().Type()) {
		// A method of an interface runs one of a type the test cannot
		// tell.
		return false
	}
	if !r.c.within(m.Pkg().Path()) {
		// What the method gives back may share what it is called on, as
		// the slice bytes.Buffer.Bytes gives does.
		if resultUsed(stack) && resultsAlias(m.Signature().Results(), t) {
			return false
		}
		if m.Pkg().Path() == "sync" || m.Pkg().Path() == "sync/atomic" {
			return false
		}
		return libraryMethodReads(m, t, sel.X) || opaqueHandle(m.Signature().Recv().Type())
	}
	return r.follow(r.c.method(m, -1))
}

// member resolves a selector and reports whether the path crosses a
// pointer. The reader may be following an unexported member in another
// package. A method visible to the caller takes precedence there.
func (r *reader) member(t types.Type, name string) (field types.Type, method *types.Func, indirect bool) {
	if t == nil {
		return nil, nil, false
	}
	obj, _, indirect := types.LookupFieldOrMethod(t, true, r.pkg, name)
	if m, ok := obj.(*types.Func); ok && m.Pkg() != nil {
		return nil, m, indirect
	}
	if named := namedOf(t); named != nil {
		if pkg := named.Obj().Pkg(); pkg != nil && pkg != r.pkg && !token.IsExported(name) {
			obj, _, indirect = types.LookupFieldOrMethod(t, true, pkg, name)
		}
	}
	switch v := obj.(type) {
	case *types.Var:
		return v.Type(), nil, indirect
	case *types.Func:
		if v.Pkg() != nil {
			return nil, v, indirect
		}
	}
	return nil, nil, indirect
}

// namedOf gives the named type t is, or points to, or nil.
func namedOf(t types.Type) *types.Named {
	t = types.Unalias(t)
	if p, ok := t.(*types.Pointer); ok {
		t = types.Unalias(p.Elem())
	}
	named, _ := t.(*types.Named)
	return named
}

// Strings yield runes in a range and bytes when indexed. The write
// scan passes nil because a string has no writable element.
func indexTypes(t, stringElem types.Type) (key, value types.Type) {
	if t == nil {
		return nil, nil
	}
	u := t.Underlying()
	if p, ok := u.(*types.Pointer); ok {
		u = p.Elem().Underlying()
	}
	switch x := u.(type) {
	case *types.Slice:
		return types.Typ[types.Int], x.Elem()
	case *types.Array:
		return types.Typ[types.Int], x.Elem()
	case *types.Map:
		return x.Key(), x.Elem()
	case *types.Basic:
		if x.Info()&types.IsString != 0 && stringElem != nil {
			return types.Typ[types.Int], stringElem
		}
	}
	return nil, nil
}

func elemOf(t types.Type) types.Type {
	_, elem := indexTypes(t, types.Typ[types.Byte])
	return elem
}

func derefType(t types.Type) types.Type {
	if t != nil {
		if p, ok := t.Underlying().(*types.Pointer); ok {
			return p.Elem()
		}
	}
	return nil
}

// sliceOf gives the type of a slice of a value of type t, or nil.
func sliceOf(t types.Type) types.Type {
	if t == nil {
		return nil
	}
	u := t.Underlying()
	if p, ok := u.(*types.Pointer); ok {
		u = p.Elem().Underlying()
	}
	switch x := u.(type) {
	case *types.Slice:
		return t
	case *types.Array:
		return types.NewSlice(x.Elem())
	case *types.Basic:
		if x.Info()&types.IsString != 0 {
			return t
		}
	}
	return nil
}

// exprType gives the type of what a method is called on where the test can
// tell it without the parameter: a value new or a literal makes of a named
// type, or a variable of a package. It gives nil otherwise.
func (r *reader) exprType(e ast.Expr) types.Type {
	if id, ok := ast.Unparen(e).(*ast.Ident); ok {
		// A local's initializer can name a package variable, but a chain
		// of assignments between locals is not proof of a receiver type.
		if local := r.locals[id.Name]; local.unique && !local.reassigned {
			if local.spec != nil && local.spec.Type != nil {
				return r.typeOf(local.spec.Type)
			}
			e = local.src
		}
	}
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident:
		if t, ok := r.params[x.Name]; ok {
			return t
		}
		// A variable of the package, as namePattern, a *regexp.Regexp.
		if _, isTracked := r.tracked[x.Name]; isTracked || r.locals[x.Name].count != 0 {
			return nil
		}
		if v, ok := r.pkg.Scope().Lookup(x.Name).(*types.Var); ok {
			return v.Type()
		}
		return nil
	case *ast.CallExpr:
		if id, ok := ast.Unparen(x.Fun).(*ast.Ident); ok && id.Name == "new" && len(x.Args) == 1 && r.locals["new"].count == 0 {
			if t := r.typeOf(x.Args[0]); t != nil {
				return types.NewPointer(t)
			}
		}
	case *ast.CompositeLit:
		return r.typeOf(x.Type)
	case *ast.UnaryExpr:
		if lit, ok := ast.Unparen(x.X).(*ast.CompositeLit); ok && x.Op == token.AND {
			if t := r.typeOf(lit.Type); t != nil {
				return types.NewPointer(t)
			}
		}
	case *ast.SelectorExpr:
		if obj, ok := r.importedObject(x).(*types.Var); ok {
			return obj.Type()
		}
	}
	return nil
}

// typeOf gives the named type an expression names, as big.Int, or nil.
func (r *reader) typeOf(e ast.Expr) types.Type {
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident:
		if r.locals[x.Name].count != 0 {
			return nil
		}
		if tn, ok := r.pkg.Scope().Lookup(x.Name).(*types.TypeName); ok {
			return tn.Type()
		}
	case *ast.SelectorExpr:
		if obj, ok := r.importedObject(x).(*types.TypeName); ok {
			return obj.Type()
		}
	}
	return nil
}

// importedObject resolves pkg.Name only when no local shadows pkg.
func (r *reader) importedObject(x *ast.SelectorExpr) types.Object {
	id, ok := x.X.(*ast.Ident)
	if !ok || r.imports[id.Name] == "" || r.locals[id.Name].count != 0 {
		return nil
	}
	if p := importedFrom(r.pkg, r.imports[id.Name]); p != nil {
		return p.Scope().Lookup(x.Sel.Name)
	}
	return nil
}

// importPaths gives each import's path by its name in file. An alias
// takes precedence over the package's declared name. Where export data
// omits the package, infer the name from the path.
func importPaths(pkg *types.Package, file *ast.File) map[string]string {
	declared := map[string]string{}
	for _, imported := range pkg.Imports() {
		declared[imported.Path()] = imported.Name()
	}
	paths := map[string]string{}
	for _, imp := range file.Imports {
		path := strings.Trim(imp.Path.Value, `"`)
		local, ok := declared[path]
		if imp.Name != nil {
			local = imp.Name.Name
		} else if !ok {
			local = importName(path)
		}
		paths[local] = path
	}
	return paths
}

// importName gives the name a package of path declares where the test has
// no type for it, by Go's convention: the end of the path without a major
// version, as json for encoding/json/v2 or yaml for gopkg.in/yaml.v3.
func importName(path string) string {
	parts := strings.Split(path, "/")
	last := parts[len(parts)-1]
	if len(parts) > 1 && len(last) > 1 && last[0] == 'v' && strings.Trim(last[1:], "0123456789") == "" {
		last = parts[len(parts)-2]
	}
	if i := strings.Index(last, ".v"); i > 0 {
		last = last[:i]
	}
	return strings.TrimPrefix(last, "go-")
}

// libraryMethodReads reports a method of a library's type, called on x,
// a value of type t, that only reads what the value shares with the
// caller: one the library rules list as reading its receiver, or one whose
// receiver holds no reference, as a time.Time or a number, called on a
// copy of it. A method with a pointer receiver writes what it is called
// on: through a pointer, or a field or an element of a value that may be
// the caller's, as b.At.UnmarshalText writes b's At. Only a name of its
// own, as a parameter or a local, is surely a copy. One whose receiver
// holds a slice, a map or a pointer may write through it, as
// bytes.Buffer.WriteByte writes into the bytes NewBuffer was given and
// http.Request.SetBasicAuth into the Header a copy of the request shares.
func libraryMethodReads(m *types.Func, t types.Type, x ast.Expr) bool {
	if ruleFor(writerKey(m)).kind == readsReceiver {
		return true
	}
	of, pointer := receiverOf(m.Signature().Recv())
	if !valueOnly(of) && !isTime(of) {
		return false
	}
	if pointer {
		if t != nil {
			if _, through := t.Underlying().(*types.Pointer); through {
				return false
			}
			// A method an embedded pointer brings along, as a
			// struct{ *time.Time } copy's UnmarshalText, writes what the
			// pointer points to, which the copy shares.
			if _, _, indirect := types.LookupFieldOrMethod(t, true, m.Pkg(), m.Name()); indirect {
				return false
			}
		}
		if _, name := ast.Unparen(x).(*ast.Ident); !name {
			return false
		}
	}
	return true
}

// opaqueHandles are the library objects whose state the model does not
// follow and that hold none of the caller's memory: a method called on
// one changes nothing the model holds. A bytes.Buffer, a strings.Reader
// or an encoder may hold memory the caller gave it, and is not one.
var opaqueHandles = map[string]bool{
	"database/sql.DB": true, "database/sql.Tx": true, "database/sql.Conn": true, "database/sql.Stmt": true,
	"log/slog.Logger":                      true,
	"github.com/jackc/pgx/v5/pgxpool.Pool": true,
}

// opaqueHandle reports a pointer to one of opaqueHandles.
func opaqueHandle(t types.Type) bool {
	path, name := pointerName(t)
	return opaqueHandles[path+"."+name]
}
