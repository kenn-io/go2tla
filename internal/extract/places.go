package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"strings"

	"go.kenn.io/go2tla/internal/oneway"
	"go.kenn.io/go2tla/internal/tla"
)

// A place is a local, a value in the heap or a map entry.
type place struct {
	typ types.Type
	// object holds the identity of a heap object. For a slice element
	// it is the array, and index is the zero-based index in the array,
	// including the slice's offset.
	object, index string
	// field leads from the object or element to the value. For a local
	// it starts at the frame slot, as .l["1.row"]["count"].
	field string
	// A map entry reads as zero where the map does not hold key.
	mapOf, key, zero string
	keyType          types.Type
	// base is set for a field that lives in a cell (see fieldcells.go):
	// the object the cell is named after, whose being nil is Go's check.
	base string
	// cells is set for a struct in an object some of whose fields live in
	// cells: reading it whole gathers them, and storing it scatters to
	// them (see fieldcells.go).
	cells  cellLayout
	prefix string // inline fields from the owning object, e.g. "A.B."
	// marks is set where the log wants to know which fields callers write, and
	// last is then the field the place ends in, or nil for a whole object.
	marks *oneway.Marks
	last  *types.Var
}

// path leads from the state to a local or heap value, as EXCEPT spells
// it. Saving the object or index in a slot leaves the fields untouched.
func (p place) path() string {
	p.written()
	return p.at("", ".h")
}

// at selects from root until a pointer takes the path into heap.
// An assignment starts at the state, a read at any expression.
func (p *place) at(root, heap string) string {
	if p.object == "" {
		return root + p.field
	}
	if p.index != "" {
		return heap + "[" + p.object + "]" + elementField(p.index) + p.field
	}
	return heap + "[" + p.object + "]" + p.field
}

func (p *place) value(root, heap string) string {
	v := p.at(root, heap)
	if len(p.cells) == 0 {
		return v
	}
	return p.cells.gather(v, heap, p.object, p.prefix)
}

func (p place) read() string {
	if p.mapOf != "" {
		// Finding the entry ended the check at a key past 32 bits.
		return "(IF " + holdsKey(p.mapOf, p.key) + " THEN s.h[" + p.mapOf + "][" + p.key + "] ELSE " + p.zero + ")"
	}
	return p.value("s", "s.h")
}

// store gives the clauses that put a value in the place.
func (p place) store(value string) []string {
	p.written()
	if p.mapOf != "" {
		return mapStore(p.mapOf, p.key, value)
	}
	if len(p.cells) == 0 {
		return []string{"!" + p.path() + " = " + value}
	}
	var clauses []string
	p.cells.split(p.object, p.prefix, value, func(id string, scalar fieldCell, v string) {
		field := scalar.slot
		if id == p.object {
			field = p.field
		}
		clauses = append(clauses, "!.h["+id+"]"+field+" = "+v)
	})
	return clauses
}

// isLocal reports an object held in a slot of the frame.
func isLocal(object string) bool { return strings.HasPrefix(object, "s.l[") }

// isSlot reports one that is all of a slot, and not a part of what it holds.
func isSlot(object string) bool {
	_, end, ok := flatIndexAt(object, len("s.l"))
	return isLocal(object) && ok && end == len(object)
}

// lockPlace says where the lock at a place is, for a trace. The way from there
// leads on to the name of who has it, or to the count of readers.
func (p place) lockPlace(on ...string) *LockPlace {
	at := &LockPlace{}
	field := p.field
	switch {
	case p.object == "":
		// The field of a local starts at its slot.
		key, end, ok := flatIndexAt(field, len(".l"))
		if !ok {
			return nil
		}
		at.Local, at.Slot, field = true, key, field[end:]
	case isSlot(p.object):
		at.Slot, _, _ = flatIndexAt(p.object, len("s.l"))
	default:
		id, ok := tla.Unquote(p.object)
		if !ok || p.index != "" {
			return nil
		}
		at.Object = id
	}
	for field != "" {
		if key, end, ok := flatIndexAt(field, 0); ok {
			at.Fields, field = append(at.Fields, key), field[end:]
			continue
		}
		name := fieldAt(field)
		if name == "" {
			return nil
		}
		at.Fields, field = append(at.Fields, name), field[1+len(name):]
	}
	at.Fields = append(at.Fields, on...)
	return at
}

// saveObject makes p use the object it names now and gives the clause
// that saves its identity in the frame.
func (l *lowerer) saveObject(p *place, name string) string {
	key := l.localWith(name, `""`)
	object := p.object
	p.object = read(key)
	return write(key) + " = " + object
}

// A pointer to an element of a slice or to a field, as r := &rows[i] in a
// range loop, has no object of its own the model can name. Where the
// pointer is only a way to reach that place, a local assigned it once, or a
// parameter of a function of the package given it, is read as another name
// for the place: r.Name is rows[i].Name, with the slice's array and the
// index as they were at the &. A pointer that is stored, compared,
// returned, captured, sent or assigned again is still refused.

// aliasOf gives the place a local or parameter that is another name for
// one stands for.
func (l *lowerer) aliasOf(e ast.Expr) (place, bool) {
	id, ok := ast.Unparen(e).(*ast.Ident)
	if !ok || l.f == nil || l.f.aliases == nil {
		return place{}, false
	}
	v, ok := l.info.use(id).(*types.Var)
	if !ok {
		return place{}, false
	}
	p, ok := l.f.aliases[v]
	return p, ok
}

// aliasTarget gives the field or slice element whose address is
// taken explicitly by & or implicitly by a pointer receiver.
func (l *lowerer) aliasTarget(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.IndexExpr:
		return l.sliceOf(x.X) != nil
	case *ast.SelectorExpr:
		sel := l.selection(x)
		return sel != nil && sel.Kind() == types.FieldVal
	}
	return false
}

func (l *lowerer) addressed(e ast.Expr) ast.Expr {
	if u, ok := ast.Unparen(e).(*ast.UnaryExpr); ok && u.Op == token.AND {
		if x := ast.Unparen(u.X); l.aliasTarget(x) && l.callIn([]ast.Expr{x}) == nil {
			return x
		}
	}
	return nil
}

// frozen finds the place e names as of now: the array of a slice and the
// index are copied into slots of the frame, and so is the object a field
// is in, so the place stays where it was when the address was taken.
func (l *lowerer) frozen(e ast.Expr) (place, bool) {
	// The index of an array held whole is written into the place's path,
	// where it is read again at each use, so one that may change is
	// refused.
	// Only the path counts: the index of a slice is read once, here.
	for path := e; path != nil; {
		switch x := ast.Unparen(path).(type) {
		case *ast.SelectorExpr:
			path = x.X
		case *ast.StarExpr:
			path = x.X
		case *ast.IndexExpr:
			if l.heldArray(l.info.TypeOf(x.X)) != nil && l.info.value(x.Index).Value == nil {
				l.refuse(e.Pos(), "a scenario check takes the address of %s only where %s indexes its array with a constant", types.ExprString(e), types.ExprString(x))
				return place{}, false
			}
			path = x.X
		default:
			path = nil
		}
	}
	p, ok := l.place(e)
	if !ok {
		return place{}, false
	}
	// The object the field is in, and the index of an element on the way,
	// are kept as they are now, whether a local or a heap object names
	// them.
	if p.object != "" {
		name := "at"
		if _, element := e.(*ast.IndexExpr); element {
			name = "array"
		}
		clauses := []string{l.saveObject(&p, name)}
		if p.index != "" {
			index := l.local("index", types.Typ[types.Int])
			clauses = append(clauses, write(index)+" = "+p.index)
			p.index = read(index)
		}
		l.update(e.Pos(), clauses...)
	}
	return p, true
}

// aliasable reports a variable whose every use in body is a field of the
// struct it points to, *v, or an argument to a function of the package
// whose parameter is aliasable in turn: a pointer only used to reach its
// place.
func (l *lowerer) aliasable(v *types.Var, body ast.Node, seen map[*types.Var]bool) bool {
	if seen[v] {
		return true
	}
	seen[v] = true
	ok := true
	ast.PreorderStack(body, nil, func(n ast.Node, stack []ast.Node) bool {
		if id, isID := n.(*ast.Ident); ok && isID && l.info.use(id) == v {
			// The body itself may be a literal. A nested one captures v.
			ok = !inClosure(stack[1:]) && l.aliasUse(id, stack, seen)
		}
		return ok
	})
	return ok
}

// aliasUse accepts dereferences and direct field access. A call must
// pass the same check for the parameter or receiver it binds.
func (l *lowerer) aliasUse(id *ast.Ident, stack []ast.Node, seen map[*types.Var]bool) bool {
	var fn *types.Func
	var param *types.Var
	switch p := stack[len(stack)-1].(type) {
	case *ast.StarExpr:
		return true
	case *ast.SelectorExpr:
		sel := l.selection(p)
		if p.X != id || sel == nil {
			return false
		}
		if sel.Kind() == types.FieldVal {
			return true
		}
		if sel.Kind() != types.MethodVal || len(sel.Index()) != 1 || len(stack) < 2 {
			return false
		}
		stack = stack[:len(stack)-1]
		if call, ok := stack[len(stack)-1].(*ast.CallExpr); !ok || call.Fun != p {
			return false
		}
		fn, _ = sel.Obj().(*types.Func)
		if fn == nil {
			return false
		}
		if _, pointer := receiverOf(fn.Signature().Recv()); !pointer {
			// Go copies what the pointer leads to, as *p does. A go or a defer
			// statement copies it before the call runs.
			if len(stack) >= 2 {
				switch stack[len(stack)-2].(type) {
				case *ast.GoStmt, *ast.DeferStmt:
					return false
				}
			}
			return true
		}
		param = fn.Origin().Signature().Recv()
	case *ast.CallExpr:
		fn = l.functionOf(p.Fun)
		if fn == nil || fn.Signature().Recv() != nil || p.Ellipsis.IsValid() {
			return false
		}
		for i, arg := range p.Args {
			if ast.Unparen(arg) == id {
				param = aliasParameter(fn, i)
				break
			}
		}
	default:
		return false
	}
	// Calls started or deferred do not receive the caller's place.
	if len(stack) >= 2 {
		switch stack[len(stack)-2].(type) {
		case *ast.GoStmt, *ast.DeferStmt:
			return false
		}
	}
	// Which instance of a generic function or type this is may not be known
	// yet.
	if param == nil || l.stubFor(fn) != nil || generic(fn) && l.hasInstanceStub(fn) {
		return false
	}
	d := l.pkg.decls[fn.Origin()]
	return d != nil && d.Body != nil && l.aliasable(param, d.Body, seen)
}

// Variadic arguments are packed into a slice and lose their places.
func aliasParameter(fn *types.Func, i int) *types.Var {
	sig := fn.Origin().Signature()
	params := sig.Params()
	if i >= params.Len() || sig.Variadic() && i == params.Len()-1 {
		return nil
	}
	return params.At(i)
}

func (l *lowerer) shortVar(s *ast.AssignStmt) *types.Var {
	if s.Tok == token.DEFINE && len(s.Lhs) == 1 && len(s.Rhs) == 1 {
		if id, ok := s.Lhs[0].(*ast.Ident); ok {
			v, _ := l.info.def(id).(*types.Var)
			return v
		}
	}
	return nil
}

// declareAlias reads v := &E as another name for E's place, where v is
// aliasable in the function, and reports whether it did.
func (l *lowerer) declareAlias(s *ast.AssignStmt) bool {
	v := l.shortVar(s)
	if v == nil {
		return false
	}
	e := l.addressed(s.Rhs[0])
	if e == nil || !l.aliasable(v, l.f.node, map[*types.Var]bool{}) {
		return false
	}
	p, ok := l.frozen(e)
	if !ok {
		return true
	}
	if l.f.aliases == nil {
		l.f.aliases = map[*types.Var]place{}
	}
	l.f.aliases[v] = p
	return true
}

// leavesPackage reports a call into a body of another package. What a name
// there is used for is not in the types the caller is read with, so nothing
// the caller passes is bound as another name for a place.
func (l *lowerer) leavesPackage(target inlineTarget) bool {
	return target.origin != nil && target.origin.Pkg() != l.pkg.Pkg
}

// Test the parameter in the original body, but bind its counterpart
// in the instantiated signature that will receive the argument.
func (l *lowerer) bindAliases(call *ast.CallExpr, target *inlineTarget) {
	if call.Ellipsis.IsValid() || l.leavesPackage(*target) {
		return
	}
	body := frameBody(target.node)
	for i, arg := range call.Args {
		param := aliasParameter(target.origin, i)
		if param == nil {
			break
		}
		p, ok := l.aliasOf(arg)
		e := l.addressed(arg)
		if (!ok && e == nil) || !l.aliasable(param, body, map[*types.Var]bool{}) {
			continue
		}
		if !ok {
			if p, ok = l.frozen(e); !ok {
				continue
			}
		}
		if target.aliases == nil {
			target.aliases = map[*types.Var]place{}
		}
		target.aliases[target.sig.Params().At(i)] = p
	}
}

// receiverAt gives the receiver a call of a method of the package passes.
// A method with a pointer receiver called on a value Go can take the
// address of, as x.f.M() or rows[i].M(), gets that address. Where the
// method uses its receiver only to reach the place, as an alias is used,
// the receiver is another name for the place: the call binds it, and
// passes nothing. A local whose address is taken elsewhere lives in an
// object, and the call passes that object. Any other receiver is read as
// receive reads it.
func (l *lowerer) receiverAt(fun *ast.SelectorExpr, target *inlineTarget) (string, types.Type, bool) {
	if fun == nil || target == nil || len(l.guards) > 0 || l.leavesPackage(*target) {
		return l.receive(fun)
	}
	body := frameBody(target.node)
	recv := target.origin.Signature().Recv()
	of, wants := receiverOf(target.sig.Recv())
	sel := l.selection(fun)
	if body == nil || recv == nil || !wants || sel == nil || sel.Kind() != types.MethodVal || len(sel.Index()) != 1 {
		return l.receive(fun)
	}
	if p, ok := l.aliasOf(fun.X); ok && l.aliasable(recv, body, map[*types.Var]bool{}) {
		target.aliases = map[*types.Var]place{target.sig.Recv(): p}
		return `""`, of, true
	}
	if _, pointer := l.info.TypeOf(fun.X).Underlying().(*types.Pointer); pointer {
		return l.receive(fun)
	}
	x := ast.Unparen(fun.X)
	addressable := l.aliasTarget(x)
	if id, ok := x.(*ast.Ident); ok {
		v, isVar := l.info.use(id).(*types.Var)
		if isVar && l.escapes(v) {
			if key, ok := l.slot(id, v); ok {
				return read(key), of, true
			}
			return "", nil, false
		}
		addressable = isVar && v.Parent() != v.Pkg().Scope()
	}
	if !addressable || l.callIn([]ast.Expr{x}) != nil || !l.aliasable(recv, body, map[*types.Var]bool{}) {
		return l.receive(fun)
	}
	p, ok := l.frozen(x)
	if !ok {
		return "", nil, false
	}
	target.aliases = map[*types.Var]place{target.sig.Recv(): p}
	return `""`, of, true
}
