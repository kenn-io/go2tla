package modelcheck

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"go.kenn.io/go2tla/internal/process"
	"golang.org/x/tools/go/ast/astutil"
)

// baseIdent identifies a variable by its leading name. A channel or
// callee can start with a call, as in ctx.Done(). For those keys a
// multi-argument instantiation has no variable identity.
func baseIdent(e ast.Expr, throughCall bool) *ast.Ident {
	for {
		switch x := ast.Unparen(e).(type) {
		case *ast.Ident:
			return x
		case *ast.SelectorExpr:
			e = x.X
		case *ast.IndexExpr:
			e = x.X
		case *ast.StarExpr:
			e = x.X
		case *ast.CallExpr:
			if !throughCall {
				return nil
			}
			e = x.Fun
		case *ast.IndexListExpr:
			if throughCall {
				return nil
			}
			e = x.X
		default:
			return nil
		}
	}
}

// path spells an argument that names a variable or a chain of fields from
// one. A leading & is dropped when the parameter is a reference, because a
// pointer selects the same fields as what it points to.
func path(e ast.Expr, reference bool) (ast.Expr, string, bool) {
	e = ast.Unparen(e)
	for reference {
		x, ok := e.(*ast.UnaryExpr)
		if !ok || x.Op != token.AND {
			break
		}
		e = ast.Unparen(x.X)
	}
	for at := e; ; {
		switch x := at.(type) {
		case *ast.SelectorExpr:
			at = x.X
			continue
		case *ast.Ident:
			return e, spelling(e), x.Name != "nil" && x.Name != "_"
		}
		return nil, "", false
	}
}

// where names a declaration by its place in the source, which is the same
// each time a file is parsed.
func where(fset *token.FileSet, pos token.Pos) string {
	p := fset.Position(pos)
	return fmt.Sprintf("%s:%d:%d", filepath.Clean(p.Filename), p.Line, p.Column)
}

// naming says which variable a name in a function body is. A followed
// function's receiver and parameters are the variables its caller passed, so
// what one spelling means is decided along the whole path of calls, by what
// was passed and not by what kind of thing it is.
type naming struct {
	*declaration
	// alias maps a parameter to the identity it took at this call.
	alias map[types.Object]parameter
	// twice names a value and address passed together, as "x and &x".
	twice string
}

// A parameter that takes its caller's spelling records the body that
// adopted it. A parameter that keeps its own name has a call-specific
// identity and no adopting body.
type parameter struct {
	identity string
	body     *ast.BlockStmt
	address  bool
}

// A declaration and its inline literals share storage and syntax edits.
// A followed declaration gets a fresh scope on every call.
type declaration struct {
	src     *checked
	fset    *token.FileSet
	dir     string
	body    *ast.BlockStmt
	renamed []rename
	undo    []func()
	changed map[types.Object]bool
	loops   []ast.Node
}

type rename struct {
	id  *ast.Ident
	old string
}

func (e *declaration) restore() {
	for _, undo := range slices.Backward(e.undo) {
		undo()
	}
	for _, r := range slices.Backward(e.renamed) {
		r.id.Name = r.old
	}
}

// For all parameters passed &x, replace *p with x in one traversal.
func (n naming) dereference(body *ast.BlockStmt) {
	stars := map[*ast.Ident]*ast.StarExpr{}
	astutil.Apply(body, func(c *astutil.Cursor) bool {
		if star, ok := c.Node().(*ast.StarExpr); ok {
			id, _ := ast.Unparen(star.X).(*ast.Ident)
			if param := n.alias[n.src.object(id)]; param.body == body && param.address {
				stars[id] = star
				c.Replace(id)
			}
		}
		return true
	}, nil)
	if len(stars) > 0 {
		n.undo = append(n.undo, func() {
			astutil.Apply(body, func(c *astutil.Cursor) bool {
				if id, ok := c.Node().(*ast.Ident); ok && stars[id] != nil {
					c.Replace(stars[id])
				}
				return true
			}, nil)
		})
	}
}

func names(src *checked, fn *ast.FuncDecl) naming {
	return naming{declaration: &declaration{
		src: src, fset: src.fset, body: fn.Body,
		dir: filepath.Dir(filepath.Clean(src.fset.Position(fn.Pos()).Filename)),
	}}
}

// identity says what an expression starts with: the ok of "ok", the s of
// "s.cur". Two expressions with one identity start with the same thing. It
// is "" for an expression that starts with no name, such as a call.
func (n naming) identity(e ast.Expr) string {
	id, _ := n.resolve(baseIdent(e, false))
	return id
}

// resolve gives the identity of a name, from what the type check says it
// refers to. passed reports a receiver or parameter that stands for what a
// caller passed.
func (n naming) resolve(id *ast.Ident) (identity string, passed bool) {
	if id == nil {
		return "", false
	}
	obj := n.src.object(id)
	switch o := obj.(type) {
	case nil:
		// Every local resolves, so a name the check could not resolve is
		// one the package or an import it could not read declares.
		return "package " + n.dir, false
	case *types.PkgName:
		return "import " + o.Imported().Path(), false
	}
	switch {
	case obj.Parent() == types.Universe:
		return "go", false
	case obj.Pkg() != nil && obj.Parent() == obj.Pkg().Scope():
		// A name of the package is one thing in every function of the
		// package, and another in a package that declares the name again.
		return "package " + n.dir, false
	}
	if param, ok := n.alias[obj]; ok {
		return param.identity, true
	}
	return where(n.fset, obj.Pos()), false
}

// A defer sees the same storage only for a plain local outside a loop.
// Its address survives reassignment. Its value must also be stable if
// passed by value. An outer caller can change a forwarded parameter
// through another argument, so only count the function's own variables.
func (n naming) lasts(arg ast.Expr, address bool) bool {
	id, plain := arg.(*ast.Ident)
	if !plain || strings.ContainsAny(id.Name, ".[]()*") {
		return false
	}
	if n.changed == nil {
		n.changed = map[types.Object]bool{}
		for node := range ast.Preorder(n.body) {
			switch node.(type) {
			case *ast.ForStmt, *ast.RangeStmt:
				n.loops = append(n.loops, node)
			}
			if obj := n.addressed(node); obj != nil {
				n.changed[obj] = true
			}
			for _, e := range process.Targets(node) {
				// Uses excludes the declaration in a short assignment.
				if target, ok := ast.Unparen(e).(*ast.Ident); ok {
					n.changed[n.src.info.Uses[target]] = true
				}
			}
		}
	}
	obj := n.src.object(id)
	for _, loop := range n.loops {
		if obj.Pos() >= loop.Pos() && obj.Pos() < loop.End() {
			return false
		}
	}
	return address || !n.changed[obj]
}

// addressed names the variable whose address the expression takes, either
// explicitly with & or implicitly for a method with a pointer receiver.
func (n naming) addressed(node ast.Node) types.Object {
	switch x := node.(type) {
	case *ast.UnaryExpr:
		if id, ok := ast.Unparen(x.X).(*ast.Ident); ok && x.Op == token.AND {
			return n.src.info.Uses[id]
		}
	case *ast.SelectorExpr:
		id, ok := ast.Unparen(x.X).(*ast.Ident)
		sel := n.src.info.Selections[x]
		if !ok || sel == nil || sel.Kind() != types.MethodVal {
			break
		}
		obj := n.src.info.Uses[id]
		if f, ok := sel.Obj().(*types.Func); ok && obj != nil {
			if isPointer(f.Signature().Recv().Type()) && !isPointer(obj.Type()) {
				return obj
			}
		}
	}
	return nil
}

// local reports the identity of a variable that one run of a function owns,
// which nothing else can change while a call that function makes runs.
func (n naming) local(identity string) bool {
	return identity != "" && identity != "go" && !strings.HasPrefix(identity, "package ") && !strings.HasPrefix(identity, "import ")
}

// callable is what a call runs: a declared function or method, or a function
// literal, which has no name and no receiver.
type callable struct {
	recv, params *ast.FieldList
	// name is the function's name, and method the type whose method it is.
	name, method string
	body         *ast.BlockStmt
	original     positions // source positions for probes, nil when outlining
}

// receiver separates the receiver from the ordinary arguments. A method
// expression takes its receiver first. A function-valued field reveals
// nothing about the receiver of the method stored in it.
func (f callable) receiver(src *checked, call *ast.CallExpr) (ast.Expr, []ast.Expr) {
	args := call.Args
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return nil, args
	}
	selected := src.info.Selections[sel]
	on := ast.Unparen(sel.X)
	if star, ok := on.(*ast.StarExpr); ok {
		on = ast.Unparen(star.X)
	}
	named := src.object(baseIdent(on, false))
	_, typeName := named.(*types.TypeName)
	if id, ok := on.(*ast.Ident); ok && named == nil && id.Name == f.method {
		typeName = true
	}
	if typeName || selected != nil && selected.Kind() == types.MethodExpr {
		if len(args) == 0 {
			return nil, args
		}
		return promoted(args[0], selected, src), args[1:]
	}
	if sel.Sel.Name != f.name || selected != nil && selected.Kind() == types.FieldVal {
		return nil, args
	}
	if selected == nil {
		// With incomplete types, a different declared receiver type
		// implies promotion from an embedded field of the method's type.
		if declared := declaredType(sel.X); declared != "" && f.method != "" && declared != f.method {
			return &ast.SelectorExpr{X: sel.X, Sel: ast.NewIdent(f.method)}, args
		}
	}
	return promoted(sel.X, selected, src), args
}

// adopt spells a called function's receiver and parameters the way the caller
// spells what it passes, so one key names one thing in the caller and the
// callee, and returns the naming of the function's body. Every later spelling
// of the body reads in the caller's terms, and a call followed from that body
// passes those terms on. callee is the naming of the called function before
// any argument is known.
//
// A name takes the caller's spelling only where the two mean the same for as
// long as the function runs:
//
//   - A reference parameter (a pointer, map, slice or channel) passed a
//     variable or a chain of its fields, with or without &. What the function
//     reads and writes through it is what the caller passed.
//   - Any other parameter holds a copy made at the call. It is spelled as
//     the caller's own variable only when it is passed that variable alone,
//     the function writes nothing through it, and the call is not deferred:
//     nothing can then change the variable while the function runs. A field
//     of shared state, as in f(st.on), may change after the call, and a
//     deferred call runs later than its arguments are read.
//   - true and false are spelled as written.
//
// Every other name keeps the function's own spelling: one the function
// assigns to, and one whose spelling in the caller is a name the function
// already uses for something else. A key in the function's own spelling that
// the caller also uses is then caught where it is bound, by walk.own.
func (caller naming) adopt(callee naming, f callable, call *ast.CallExpr, deferred bool) naming {
	callee.twice = ""
	if f.recv == nil && len(f.params.List) == 0 {
		return callee
	}
	// A literal can close over the enclosing parameters. A declaration
	// only sees its own objects, even when it shares the caller's package.
	if callee.alias == nil {
		callee.alias = make(map[types.Object]parameter, f.params.NumFields()+f.recv.NumFields())
	} else {
		callee.alias = maps.Clone(callee.alias)
	}
	// values holds what a receiver or parameter other than a pointer took
	// under its caller's spelling, and addresses what the call passed by
	// address, each by the caller variable it starts at.
	type taken struct {
		base, text string
		pointer    bool
	}
	var values, addresses []taken
	// set holds variables assigned or addressed, written the variables
	// assigned through, and used each name the body uses for a variable.
	// A field name, a field key of a struct literal and a label are not
	// variables, though the parser may resolve the last two as if they were.
	set, written := map[types.Object]bool{}, map[types.Object]bool{}
	// An enclosing call has already saved positions in nested literals.
	_, saved := f.original[f.body]
	other := nonVariables{}
	used := map[string][]*ast.Ident{}
	var hasStar, hasAddress bool
	for n := range ast.Preorder(f.body) {
		if _, ok := n.(*ast.StarExpr); ok {
			hasStar = true
		}
		if f.original != nil && !saved {
			f.original.remember(n)
		}
		if obj := callee.addressed(n); obj != nil {
			set[obj] = true
		}
		if s := other.variable(n, callee.src); s != nil {
			used[s.Name] = append(used[s.Name], s)
		}
		for _, e := range process.Targets(n) {
			if id, ok := ast.Unparen(e).(*ast.Ident); ok {
				set[callee.src.object(id)] = true
			}
			written[callee.src.object(baseIdent(e, false))] = true
		}
	}
	pair := func(name *ast.Ident, kind, arg ast.Expr) {
		obj := callee.src.object(name)
		if obj == nil || name.Name == "_" {
			return
		}
		from, to := caller.src.typeOf(arg), obj.Type()
		shared, pointer := referenceType(to, kind)
		known := to != nil && to != types.Typ[types.Invalid]
		unary, _ := ast.Unparen(arg).(*ast.UnaryExpr)
		address := shared && unary != nil && unary.Op == token.AND &&
			(!known || pointer)
		// Go implicitly takes the address of a value used as a pointer
		// receiver. An interface already holds what it was assigned.
		if known && pointer && from != nil && !types.IsInterface(from) && !isPointer(from) {
			address = true
		}
		arg, text, ok := path(arg, shared)
		if !ok {
			return
		}
		passed, forwarded := caller.resolve(baseIdent(arg, false))
		// What the call passes by address the function may assign through
		// the pointer, whatever name the pointer keeps.
		if address {
			addresses = append(addresses, taken{base: caller.base(passed, text), text: text})
		}
		// A parameter the function assigns, or whose address it takes and
		// may assign through, may stop naming what the caller passed.
		if set[obj] {
			return
		}
		// A deferred call runs later than Go reads its arguments. A value
		// receiver called through a pointer is a copy of what it pointed at
		// then, whatever the pointer's target holds by the time it runs.
		if deferred {
			if isPointer(from) && !(known && pointer) {
				return
			}
			if shared && (forwarded || !caller.local(passed) || !caller.lasts(arg, address)) {
				return
			}
		}
		if id, alone := arg.(*ast.Ident); !shared {
			constant := alone && passed == "go" && (id.Name == "true" || id.Name == "false")
			own := alone && caller.local(passed) && !written[obj] && !deferred
			if !constant && !own {
				return
			}
		}
		first, _, _ := strings.Cut(text, ".")
		for _, use := range used[first] {
			if callee.src.object(use) != obj && callee.identity(use) != passed {
				return
			}
		}
		for _, id := range used[name.Name] {
			if id.Name != text && callee.src.object(id) == obj {
				callee.renamed = append(callee.renamed, rename{id, id.Name})
				id.Name = text
			}
		}
		callee.alias[obj] = parameter{identity: passed, body: f.body, address: address}
		if address {
			hasAddress = true
			return
		}
		// A pointer sees what is written through another, also one an
		// interface holds, but not a write that replaces the pointer itself.
		// Any other value, a map or a slice too, is a copy an assignment
		// through an address does not change.
		pointed := pointer || types.IsInterface(to) && isPointer(from)
		values = append(values, taken{base: caller.base(passed, text), text: text, pointer: pointed})
	}
	args := call.Args
	if f.recv != nil && len(f.recv.List) == 1 && len(f.recv.List[0].Names) == 1 {
		recv := f.recv.List[0]
		var on ast.Expr
		on, args = f.receiver(caller.src, call)
		if on != nil {
			pair(recv.Names[0], recv.Type, on)
		}
	}
	i := 0
	for _, field := range f.params.List {
		if _, rest := field.Type.(*ast.Ellipsis); rest {
			break
		}
		for j, name := range field.Names {
			if i+j < len(args) {
				pair(name, field.Type, args[i+j])
			}
		}
		i += max(1, len(field.Names))
	}
	if hasStar && hasAddress {
		callee.dereference(f.body)
	}
	if len(values) != 0 {
		// Any argument passed by address counts, also one a variadic parameter
		// takes, which is not paired with a name. The receiver a method
		// expression takes as its first argument was counted as it is passed.
		for _, arg := range args {
			if u, ok := ast.Unparen(arg).(*ast.UnaryExpr); ok && u.Op == token.AND {
				if at, text, ok := path(arg, true); ok {
					addresses = append(addresses, taken{base: caller.base(caller.identity(at), text), text: text})
				}
			}
		}
	}
	for _, v := range values {
		for _, a := range addresses {
			// An address into what a pointer points at, as &p.f beside p,
			// is seen through the pointer. One of the pointer's own
			// storage, as &p beside p, can replace it.
			holds := a.text == v.text || strings.HasPrefix(v.text, a.text+".")
			if v.base != "" && v.base == a.base && (!v.pointer || holds) && callee.twice == "" {
				callee.twice = v.text + " and &" + a.text
			}
		}
	}
	// A receiver or parameter that keeps its own name is what this one call
	// passed, which may differ from what another call to the function
	// passes. Each call gives it an identity of its own.
	at := caller.fset.Position(call.Pos())
	for _, name := range process.NamedFields(f.recv, f.params) {
		obj := callee.src.object(name)
		if _, ok := callee.alias[obj]; obj != nil && !ok {
			callee.alias[obj] = parameter{identity: fmt.Sprintf("%s passed at %s", where(callee.fset, obj.Pos()), at)}
		}
	}
	return callee
}

// A parent is visited before its children. Exclude selectors, labels
// and struct keys before the parser can mistake them for variable uses.
type nonVariables map[*ast.Ident]bool

func (other nonVariables) variable(n ast.Node, src *checked) *ast.Ident {
	switch x := n.(type) {
	case *ast.Ident:
		if !other[x] {
			return x
		}
	case *ast.SelectorExpr:
		other[x.Sel] = true
	case *ast.LabeledStmt:
		other[x.Label] = true
	case *ast.BranchStmt:
		if x.Label != nil {
			other[x.Label] = true
		}
	case *ast.CompositeLit:
		// A map literal's keys are values, even for a named map type.
		_, keyed := ast.Unparen(x.Type).(*ast.MapType)
		if t := src.typeOf(x); t != nil {
			_, keyed = t.Underlying().(*types.Map)
		}
		if !keyed {
			for _, elt := range x.Elts {
				if pair, ok := elt.(*ast.KeyValueExpr); ok {
					if id, ok := pair.Key.(*ast.Ident); ok {
						other[id] = true
					}
				}
			}
		}
	}
	return nil
}

// declaredType names the type the caller declared for a plain name, as a
// receiver, a parameter or a var with a type: counter for c *counter. It is
// "" when the source does not say, as for a variable set with :=.
func declaredType(e ast.Expr) string {
	id, ok := ast.Unparen(e).(*ast.Ident)
	if !ok || id.Obj == nil {
		return ""
	}
	switch d := id.Obj.Decl.(type) {
	case *ast.Field:
		return process.TypeName(d.Type)
	case *ast.ValueSpec:
		return process.TypeName(d.Type)
	}
	return ""
}

// base names the variable an expression starts at: the local s of s.buf, or
// the package variable w.Current of w.Current.on. Every name of a package
// has one identity, so its own name tells two apart. A name a followed call
// renamed, as global.current for a parameter passed global.current, is read
// by its spelling. It is "" for an expression that starts at no variable.
func (n naming) base(identity, text string) string {
	switch {
	case identity == "" || identity == "go":
		return ""
	case n.local(identity):
		return identity
	case strings.HasPrefix(identity, "import "):
		var ok bool
		if _, text, ok = strings.Cut(text, "."); !ok {
			return ""
		}
	}
	name, _, _ := strings.Cut(text, ".")
	return identity + "." + name
}

func isPointer(t types.Type) bool {
	if t == nil {
		return false
	}
	_, ok := t.Underlying().(*types.Pointer)
	return ok
}

// promoted spells what a method selection runs on: x itself, or for a method
// promoted from embedded fields, the chain of those fields from x, as d.Base
// for d.lock() of a Base that d embeds. It is nil when the chain cannot be
// spelled, as through an embedded field whose type the check could not read.
func promoted(x ast.Expr, selected *types.Selection, src *checked) ast.Expr {
	if selected == nil || len(selected.Index()) < 2 {
		return x
	}
	// A field selected through an address is the field of what it points
	// at: (&h).flags is h.flags.
	if u, ok := ast.Unparen(x).(*ast.UnaryExpr); ok && u.Op == token.AND {
		x = ast.Unparen(u.X)
	}
	on, t := x, selected.Recv()
	for _, i := range selected.Index()[:len(selected.Index())-1] {
		field := process.StructField(process.Deref(t), i)
		if field == nil {
			return nil
		}
		on = &ast.SelectorExpr{X: on, Sel: ast.NewIdent(field.Name())}
		t = field.Type()
		// The check never saw this selector; it records the field's type,
		// so that what reads the argument's type reads it as Go does.
		if src != nil && src.info != nil {
			src.info.Types[on] = types.TypeAndValue{Type: t}
		}
	}
	return on
}

// A pointer, map, slice or channel reaches the caller's storage.
// Fall back to syntax when the type checker couldn't resolve the type.
func referenceType(t types.Type, declared ast.Expr) (shared, pointer bool) {
	if t != nil && t != types.Typ[types.Invalid] {
		switch t.Underlying().(type) {
		case *types.Pointer:
			return true, true
		case *types.Map, *types.Slice, *types.Chan:
			return true, false
		}
		return false, false
	}
	switch x := ast.Unparen(declared).(type) {
	case *ast.StarExpr:
		return true, true
	case *ast.MapType, *ast.ChanType:
		return true, false
	case *ast.ArrayType:
		return x.Len == nil, false
	}
	return false, false
}
