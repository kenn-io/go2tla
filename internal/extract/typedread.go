package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strconv"
	"strings"

	"go.kenn.io/go2tla/internal/process"
)

// The write test follows a parameter through local variables by object
// and depth (see body.rootsFrom). The separate read test in readonly.go
// also rejects uses that keep the value without writing it.

// writeFunc tests a module function for writes to memory reached from
// its parameter at index (receiver at -1) after depth steps.
func (c *certifier) writeFunc(fn *types.Func, index, depth int) certified {
	// A generic function is read in its own types: a value of a type
	// parameter is judged by every type its constraint allows (see
	// coreOf), so one constrained by ~[]byte holds bytes, and one of any
	// may hold anything.
	fn = fn.Origin()
	sig := fn.Signature()
	if index >= 0 && sig.Variadic() && index >= sig.Params().Len()-1 {
		// A variadic parameter is the caller's slice where the call
		// spreads one, as f(name, s.reasons...) does, and otherwise holds
		// what it is given a step further: the test takes the nearer.
		index = sig.Params().Len() - 1
	}
	if index >= sig.Params().Len() {
		return certified{}
	}
	key := fn.FullName() + "\x00" + strconv.Itoa(index)
	key += "\x00w" + strconv.Itoa(depth)
	return c.certify(key, func() certified {
		c.budget--
		if b, _ := c.l.bodyOf(fn); b != nil {
			return c.writeBody(b, index, depth)
		}
		return certified{}
	})
}

// typedReader tests one body.
type typedReader struct {
	c *certifier
	b *body
	// held gives the depth at which each variable reaches root.
	root *types.Var
	held map[*types.Var]reach
	// why describes the call chain when a callee fails the test.
	why string
	// top is set for the function the policy calls (see writeRoot).
	top bool
	// shared are the locals set to a package's storage (see
	// body.packageAliases), lazily.
	shared map[*types.Var]bool
}

// depth gives the depth of the root in what e holds, or 0 where it holds
// none of it.
func (r *typedReader) depth(e ast.Expr) int { return r.b.carries(e, r.held).depth }

// writes reports a store into the location e names that is in the root's
// memory.
func (r *typedReader) writes(e ast.Expr) bool {
	d := r.b.loc(e, r.held)
	return d.ok && d.depth == 0
}

// publishes reports a place of targets that starts from a variable of a
// package: what goes there is published, where code the check does not
// read may write it.
func (r *typedReader) publishes(targets []ast.Expr) bool {
	for _, e := range targets {
		if e == nil || isBlank(e) {
			continue
		}
		v, _ := r.b.placeSteps(e)
		if v != nil && v.Pkg() != nil && v.Parent() == v.Pkg().Scope() {
			return true
		}
		if r.shared == nil {
			r.shared = r.b.packageAliases()
		}
		if r.shared[v] {
			return true
		}
	}
	return false
}

// recvDepth gives the depth of the root in the receiver a call of m on
// sel.X gets. It follows the selection's path from sel.X through each
// embedded field, with Go's implicit dereference of a pointer on the way,
// as Clear of struct{ *Counter } runs on the embedded pointer. At the end
// it applies Go's implicit address for a pointer receiver on a value, or
// its implicit dereference for a value receiver on a pointer, as
// p := new(b); p.Mark() copies *p, whose slices are the caller's.
func (r *typedReader) recvDepth(m *types.Func, sel *ast.SelectorExpr) int {
	loc := r.b.loc(sel.X, r.held)
	t := r.b.info.TypeOf(sel.X)
	if s := r.b.info.base.Selections[sel]; s != nil {
		var steps int
		t, steps = selectionPath(t, s.Index()[:len(s.Index())-1])
		loc = loc.step(steps)
	}
	recv := m.Signature().Recv()
	if recv == nil {
		return loc.value(0).depth
	}
	_, wantPointer := receiverOf(recv)
	_, isPointer := coreOf(t).Underlying().(*types.Pointer)
	switch {
	case wantPointer && !isPointer:
		return loc.value(1).depth
	case !wantPointer && isPointer:
		return loc.value(-1).depth
	}
	return loc.value(0).depth
}

// knownHandles are the library handles a helper may give back out of the
// parameter, as a pool's database: objects whose state the model does not
// follow and no code builds over the caller's values. A path to some other
// sealed library struct, as a *bytes.Buffer, shows nothing of what it
// holds.
var knownHandles = map[string]bool{
	"database/sql.DB": true, "database/sql.Tx": true, "database/sql.Conn": true, "database/sql.Stmt": true,
	"github.com/jackc/pgx/v5/pgxpool.Pool": true, "github.com/jackc/pgx/v5.Conn": true,
}

// knownHandle reports a pointer to one of the knownHandles.
func knownHandle(t types.Type) bool {
	path, name := pointerName(t)
	return knownHandles[path+"."+name]
}

// handleOfRoot reports a handle read straight out of the parameter, as
// p.db, where the parameter is a pointer the function never sets: the
// handle is the caller's. A function given a value owns a copy whose
// fields it may replace, and a handle kept in a local or built is no one
// the caller holds.
func (r *typedReader) handleOfRoot(e ast.Expr) bool {
	// Exactly p.f: a field of the pointer parameter, of the handle's own
	// declared type, with no type assertion, index or call in the path.
	sel, ok := ast.Unparen(e).(*ast.SelectorExpr)
	if !ok {
		return false
	}
	s := r.b.info.base.Selections[sel]
	if s == nil || s.Kind() != types.FieldVal || !knownHandle(s.Obj().Type()) {
		return false
	}
	id, ok := ast.Unparen(sel.X).(*ast.Ident)
	if !ok || r.b.info.use(id) != r.root {
		return false
	}
	if _, ok := r.root.Type().Underlying().(*types.Pointer); !ok {
		return false
	}
	for n := range ast.Preorder(r.b.decl.Body) {
		switch n.(type) {
		case *ast.AssignStmt, *ast.RangeStmt:
			for _, target := range process.Targets(n) {
				if id, ok := ast.Unparen(target).(*ast.Ident); ok && r.b.info.use(id) == r.root {
					return false
				}
			}
		}
	}
	return true
}

func (c *certifier) writeBody(b *body, index, depth int) certified {
	id, _ := paramAt(b.decl, index)
	if id == nil || id.Name == "_" {
		return certified{ok: true}
	}
	root, _ := b.info.def(id).(*types.Var)
	if root == nil {
		return certified{at: sourceLine(b.fset, b.decl)}
	}
	return c.writeRoot(b, root, max(depth, 1), depth == 0)
}

// writeRoot tests b for writes to memory reached from root, a variable it
// names, after depth steps. top is set for the function the policy calls.
func (c *certifier) writeRoot(b *body, root *types.Var, depth int, top bool) certified {
	r := &typedReader{c: c, b: b, root: root, held: b.rootsFrom(root, depth), top: top}
	bad := firstNonRead(b.decl.Body, func(id *ast.Ident, stack []ast.Node) bool {
		v, ok := b.info.use(id).(*types.Var)
		return !ok || v.IsField() || !r.held[v].ok || r.use(v, id, stack)
	})
	if bad == nil {
		return certified{ok: true}
	}
	return certified{at: sourceLine(b.fset, bad) + r.why}
}

// passedTo extends the diagnostic at a call site. Only the last
// location in a chain needs to say what went wrong.
func (result certified) passedTo(label string) string {
	prefix := ", where it passes it to " + label
	if result.at == "" {
		return prefix + ", which the check does not follow"
	}
	return prefix + ", which uses it at " + usesAt(result.at)
}

// usesAt ends where a callee uses a value other than to read it: at, a
// place, or a chain through the callee's own callees that already says
// what the last of them does.
func usesAt(at string) string {
	if strings.Contains(at, ", where it ") {
		return at
	}
	return at + " other than to read it"
}

func (r *typedReader) followCall(call ast.Expr, result certified) bool {
	if !result.ok {
		r.why = result.passedTo(types.ExprString(call))
	}
	return result.ok
}

// use reports a use of a tracked variable that only reads it, or that
// passes its value on into a local, whose uses are tested in turn.
func (r *typedReader) use(v *types.Var, top ast.Expr, stack []ast.Node) bool {
	for i := len(stack) - 1; i >= 0; i-- {
		t := r.b.info.TypeOf(top)
		if shapeless(t) {
			// A value of a type parameter whose constraint allows types of
			// more than one shape, as any, may be a pointer or a slice:
			// the test cannot tell what a use of it does.
			return false
		}
		if !pathStep(stack[i], top) && valueRead(t, top, stack[:i+1]) {
			// A string or a number copied out of it. On the path to a
			// place, as (*p)++, c.Values[0] = 1 or a method that may take
			// its address, it is no copy yet.
			return true
		}
		switch p := stack[i].(type) {
		case *ast.ParenExpr, *ast.StarExpr, *ast.TypeAssertExpr, *ast.KeyValueExpr:
			// The value, what it points to, or a part of a literal, which
			// the literal holds.
		case *ast.CompositeLit:
			// A literal holds it: follow the literal.
		case *ast.IndexExpr, *ast.IndexListExpr:
			if x, ok := p.(*ast.IndexExpr); ok && x.X != top {
				// An index or a key read from it.
				return valueRead(t, top, stack[:i+1])
			}
		case *ast.SliceExpr:
			if p.X != top {
				return valueRead(t, top, stack[:i+1])
			}
		case *ast.SelectorExpr:
			sel := r.b.info.base.Selections[p]
			if sel == nil {
				return false
			}
			if sel.Kind() != types.FieldVal {
				m, _ := sel.Obj().(*types.Func)
				if m == nil || sel.Kind() != types.MethodVal {
					return false
				}
				follow, ok := r.methodCall(m, p, t, stack[:i])
				if !ok || !follow {
					return ok
				}
				// What the method gives back may hold it: go on from the
				// call.
				i--
				top = stack[i].(ast.Expr)
				continue
			}
		case *ast.UnaryExpr:
			switch p.Op {
			case token.AND:
				// Its address: follow it.
			case token.NOT, token.SUB, token.XOR, token.ADD:
				return true
			default:
				return false
			}
		case *ast.CallExpr:
			if unindexed(p.Fun) == top {
				if !r.calledValue(v, p) && r.fieldCall(funcField(r.b.info.base, p.Fun), p) == nil {
					return false
				}
				if !r.resultMayHold(p, r.b.info.TypeOf(top)) {
					return true
				}
				// What the method value gives back may hold its receiver:
				// go on from the call.
				break
			}
			index := slices.Index(p.Args, top)
			if index < 0 {
				return false
			}
			if _, tuple := t.(*types.Tuple); tuple {
				// Results passed on whole, as sink(bytes.Cut(b, sep)): each
				// goes to a parameter of its own, which the test does not
				// match up.
				return false
			}
			follow, ok := r.passed(p, index, t)
			if !ok {
				return false
			}
			if !follow {
				return true
			}
			// What the call gives back may hold it: follow the result.
		default:
			return r.context(t, top, stack[:i+1])
		}
		top = stack[i].(ast.Expr)
	}
	return false
}

// context reports a use of top, of type t, whose parent is the last of
// stack, that only reads, or passes the value into a local.
func (r *typedReader) context(t types.Type, top ast.Expr, stack []ast.Node) bool {
	if valueRead(t, top, stack) {
		return true
	}
	switch p := stack[len(stack)-1].(type) {
	case *ast.BinaryExpr, *ast.ExprStmt:
		return true
	case *ast.IfStmt, *ast.SwitchStmt, *ast.ForStmt, *ast.CaseClause:
		return true
	case *ast.AssignStmt:
		if slices.Contains(p.Lhs, top) {
			return !r.writes(top)
		}
		if len(stack) >= 2 {
			if ts, ok := stack[len(stack)-2].(*ast.TypeSwitchStmt); ok && ts.Assign == ast.Stmt(p) {
				// switch v := x.(type): each v is tracked (see rootsFrom).
				return true
			}
		}
		return !r.publishes(p.Lhs)
	case *ast.IncDecStmt:
		return !r.writes(top)
	case *ast.ValueSpec:
		return true
	case *ast.RangeStmt:
		if p.X == top {
			switch coreOf(t).Underlying().(type) {
			case *types.Chan, *types.Signature, *types.Interface:
				// A receive, a call, or a type parameter whose types
				// differ.
				return false
			}
			return p.Tok != token.ASSIGN || !r.publishes([]ast.Expr{p.Key, p.Value})
		}
		// A store of a key or a value into it.
		return !r.writes(top)
	case *ast.ReturnStmt:
		// Giving back an error, or a library object such as an *sql.DB the
		// root holds, gives the caller nothing the model follows the state
		// of. One built of it, as bytes.NewBuffer(b), gives back what it
		// was built of.
		// A nested call returns to a caller that follows the result. A
		// closure's return does not: it gives the value to whatever calls
		// the closure, as a function it is passed to may, and writes
		// through.
		return !r.top && !inClosure(stack) || isError(t) || r.c.inert(t) && r.handleOfRoot(top)
	case *ast.DeferStmt:
		return true
	case *ast.SendStmt:
		// A send on it writes its buffer; a send of it on a package's
		// channel publishes it.
		if p.Chan == top {
			return r.depth(top) != 1
		}
		return !r.publishes([]ast.Expr{p.Chan})
	}
	return false
}

// resultMayHold reports a call whose result may hold a part of a value of
// type t, which the call was made on or given.
func (r *typedReader) resultMayHold(call *ast.CallExpr, t types.Type) bool {
	sig, ok := r.b.info.TypeOf(call.Fun).Underlying().(*types.Signature)
	if !ok {
		return true
	}
	for v := range sig.Results().Variables() {
		if !valueOnly(v.Type()) && mayAliasRoot(v.Type(), t) {
			return true
		}
	}
	return false
}

// calledValue reports a call of a tracked func value that only reads: a
// method value of the module that the function sets the variable to once,
// as total := b.Total, whose method passes the test on its receiver.
func (r *typedReader) calledValue(v *types.Var, call *ast.CallExpr) bool {
	if v == r.root {
		return false
	}
	value := ast.Unparen(r.b.singleAssignment(v, false))
	if _, isLit := value.(*ast.FuncLit); isLit {
		// A closure of the function, whose body the test reads where it
		// is: a call of it does what the body does.
		return true
	}
	sel, ok := value.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	s := r.b.info.base.Selections[sel]
	if s == nil || s.Kind() != types.MethodVal {
		return false
	}
	m, _ := s.Obj().(*types.Func)
	if m == nil || m.Pkg() == nil || !r.c.within(m.Pkg().Path()) || types.IsInterface(m.Signature().Recv().Type()) {
		return false
	}
	for k, arg := range call.Args {
		id, ok := ast.Unparen(arg).(*ast.Ident)
		if !ok {
			continue
		}
		if v, ok := r.b.info.use(id).(*types.Var); ok && r.held[v].ok {
			if !r.followCall(call.Fun, r.c.writeFunc(m, k, r.depth(arg))) {
				return false
			}
		}
	}
	return r.followCall(call.Fun, r.c.writeFunc(m, -1, r.recvDepth(m, sel)))
}

// methodCall reports a call of m on what sel is made on, a tracked value of
// type t, that only reads it.
func (r *typedReader) methodCall(m *types.Func, sel *ast.SelectorExpr, t types.Type, stack []ast.Node) (follow, ok bool) {
	if len(stack) == 0 {
		return false, false
	}
	call, isCall := stack[len(stack)-1].(*ast.CallExpr)
	if !isCall || unindexed(call.Fun) != ast.Expr(sel) {
		// A method value: followed where a local is set to it (see
		// rootsFrom), refused elsewhere. It is a func, whatever the receiver.
		return false, r.context(r.b.info.TypeOf(sel), sel, stack)
	}
	if types.IsInterface(m.Signature().Recv().Type()) {
		// A method of an interface of the module writes what each type of
		// the module that implements it may write (see implementersWrite).
		if !r.implementersWrite(r.b.info.TypeOf(sel.X), m.Name(), r.depth(sel.X)) {
			return false, false
		}
		return resultsAliasRoot(m.Signature(), t), true
	}
	w := ruleFor(writerKey(m))
	if w.at(-1) {
		return false, false
	}
	if pkg := m.Pkg(); pkg == nil || !r.c.within(pkg.Path()) {
		// A blocked library method can change its receiver. A method
		// in the module is judged by its body regardless of its name.
		if pkg != nil && blocksRead(pkg.Path(), m.Name()) && !r.freshSource(sel.X) {
			return false, false
		}
		if r.runsFunc(call, w) || !r.heldCode(call, m.Signature(), w, nil, r.b.info.TypeOf(sel.X)) {
			return false, false
		}
		// The write test takes a library method to write only a map or a
		// slice it is called on, as http.Header.Set or url.Values.Add do,
		// unless it is known to read; the scan judges the rest, as main
		// does.
		of, pointer := receiverOf(m.Signature().Recv())
		switch of.Underlying().(type) {
		case *types.Map, *types.Slice:
			// A pointer receiver reaches the map or the slice a step past
			// itself, as json.RawMessage's UnmarshalJSON does.
			d := r.recvDepth(m, sel)
			if pointer && d > 1 {
				d--
			}
			if w.kind != readsReceiver && d == 1 {
				return false, false
			}
		}
		return resultUsed(stack) && resultsAlias(m.Signature().Results(), t) && !r.keptLocally(stack), true
	}
	result := r.c.writeFunc(m, -1, r.recvDepth(m, sel))
	if !r.followCall(sel, result) {
		return false, false
	}
	return resultsAliasRoot(m.Signature(), t), true
}

// A getter may return a field of its receiver or argument. Follow the
// result whenever it could still reach the tracked root.
func resultsAliasRoot(sig *types.Signature, arg types.Type) bool {
	for v := range sig.Results().Variables() {
		if mayAliasRoot(v.Type(), arg) {
			return true
		}
	}
	return false
}

// keptLocally reports a call, the last of stack, whose results go only
// into locals of the function reached through no pointer, or nowhere.
func (r *typedReader) keptLocally(stack []ast.Node) bool {
	if len(stack) < 2 {
		return false
	}
	switch p := stack[len(stack)-2].(type) {
	case *ast.ExprStmt:
		return true
	case *ast.AssignStmt:
		for _, lhs := range p.Lhs {
			if isBlank(lhs) {
				continue
			}
			v, indirect := r.b.place(lhs)
			if indirect || !r.b.local(v) {
				return false
			}
		}
		return true
	case *ast.ValueSpec:
		return true
	}
	return false
}

// passed reports a tracked value of type t given to call at index that
// only reads it, and whether what the call gives back may hold it, so that
// the use goes on from the call.
func (r *typedReader) passed(call *ast.CallExpr, index int, t types.Type) (follow, ok bool) {
	fun := unindexed(call.Fun)
	if r.b.info.value(fun).IsType() {
		// A conversion keeps what it converts, unless it is to a string or
		// a number.
		return !copiedBasic(r.b.info.TypeOf(fun)), true
	}
	target, _ := callTarget(r.b.info.base, call.Fun)
	if obj, ok := target.(*types.Builtin); ok {
		switch obj.Name() {
		case "len", "cap", "min", "max", "print", "println":
			return false, true
		case "copy":
			// What it copies into a package's storage is published.
			if index == 1 {
				// Values copied out keep nothing of the source.
				return false, holdsNoReference(elemOf(coreOf(t)), map[types.Type]bool{}) || !r.publishes(call.Args[:1])
			}
			return false, r.depth(call.Args[index]) != 1
		case "clear", "delete", "close":
			return false, index == 0 && r.depth(call.Args[index]) != 1
		case "append":
			// append writes into the array of what it appends to where
			// it has room, as append(xs[:0], 7) does. What it appends
			// is copied, and goes on in what it gives back where it
			// holds a reference.
			if index == 0 {
				return true, r.depth(call.Args[index]) != 1
			}
			if call.Ellipsis.IsValid() && valueOnly(elemOf(coreOf(t))) {
				return false, true
			}
			// What it appends into the room of a package's slice is
			// published there, whatever the call gives back.
			return true, fullSlice(call.Args[0]) || !r.publishes(call.Args[:1])
		case "new":
			return true, true
		}
		return false, false
	}
	callee, _ := target.(*types.Func)
	if callee == nil {
		if field := funcField(r.b.info.base, fun); field != nil {
			return r.fieldPassed(field, call, index, t)
		}
		return false, false
	}
	if callee.Pkg() != nil && r.c.within(callee.Pkg().Path()) {
		if recv := callee.Signature().Recv(); recv != nil && types.IsInterface(recv.Type()) {
			return false, false
		}
		if !r.followCall(call.Fun, r.c.writeFunc(callee, index, r.depth(call.Args[index]))) {
			return false, false
		}
		return resultsAliasRoot(callee.Signature(), t), true
	}
	return r.outside(callee, call, index, t)
}

// outside reports a call of fn, of another package, given a tracked value
// of type t at index, that the test takes to read it, and whether what it
// gives back may hold it.
func (r *typedReader) outside(fn *types.Func, call *ast.CallExpr, index int, t types.Type) (follow, ok bool) {
	// A fresh source, which the call may consume, is the function's own
	// (see freshSource).
	arg := call.Args[min(index, len(call.Args)-1)]
	fresh := r.freshSource(arg)
	if !canReadOutside(fn, t) && !(fresh && passive(t)) {
		return false, false
	}
	w := ruleFor(writerKey(fn))
	// A check that follows library source takes only a listed call to read
	// what it is given (see writes). A call that logs changes nothing.
	if r.c.l != nil && r.c.l.plan != nil && w.kind == unlisted && !isLog(fn) && !isAttribute(fn) && !fresh && !valueOnly(t) {
		return false, false
	}
	// The write test takes a writer to write what is
	// one step from what it is given, as slices.SortFunc writes a slice's
	// array: a slice the function made, which holds the root further,
	// is its own. A filler fills all it reaches, but for a fresh source it
	// decodes from, as json.UnmarshalDecode(decoder, &v) does.
	if w.at(index) || w.fill != noFill && !fresh {
		if w.fill != noFill || r.depth(arg) <= 1 {
			return false, false
		}
	}
	if fn.Signature().Recv() != nil && w.writesArgument(fn, index) {
		return false, false
	}
	if r.runsFunc(call, w) {
		return false, false
	}
	if !r.heldCode(call, fn.Signature(), w, arg, t) {
		return false, false
	}
	param := paramType(fn.Signature(), index)
	if tp, generic := types.Unalias(param).(*types.TypeParam); generic {
		// A generic library function, as slices.Equal, takes the value as
		// itself; it may call only the methods its constraint names, as
		// Emit[T io.Writer] calls Write.
		param = nil
		if iface, ok := tp.Constraint().Underlying().(*types.Interface); ok && iface.NumMethods() > 0 {
			param = tp.Constraint()
		}
	}
	if param != nil && types.IsInterface(param) && !fresh && !r.givenAsInterface(param, t, r.depth(arg)) {
		return false, false
	}
	if holdsAny(t) {
		// A type parameter's value is judged by its constraint's type;
		// one whose types differ may be anything.
		if t = coreOf(t); holdsAny(t) {
			return true, true
		}
	}
	shares := w.shares(fn, t)
	if shares && w.kind != readsSlice && w.kind != shallowCopy && appendShape(fn.Signature(), index, t) {
		// What it gives back may share the slice: it may write into the
		// slice's room, as an Append function does.
		return false, false
	}
	return shares, true
}

// shapeless reports a type parameter with no core type (see coreOf) whose
// constraint allows a type that can hold a reference, as any or
// comparable. One that allows only values of one shape or of several, as
// ~int | ~string, holds none.
func shapeless(t types.Type) bool {
	tp, ok := types.Unalias(t).(*types.TypeParam)
	return ok && coreOf(t) == t && !valuesOnly(tp)
}

// pathStep reports a parent of top that goes on along the path to a place
// top is on: a paren, a dereference, a field or a method, an element of
// it, a slice of it, or its address.
func pathStep(parent ast.Node, top ast.Expr) bool {
	switch p := parent.(type) {
	case *ast.ParenExpr, *ast.StarExpr, *ast.SelectorExpr, *ast.IndexListExpr:
		return true
	case *ast.IndexExpr:
		return p.X == top
	case *ast.SliceExpr:
		return p.X == top
	case *ast.UnaryExpr:
		return p.Op == token.AND
	}
	return false
}

// implementersWrite reports a call of the method name on a value of t, an
// interface of the module, that writes none of the root's memory, depth
// steps from the value: each type of the interface's package, or of the
// scenario's, that implements it has a method of that name that passes
// the write test. One of a library, or a generic type that may implement
// it, may do anything.
func (r *typedReader) implementersWrite(t types.Type, name string, depth int) bool {
	named, ok := types.Unalias(t).(*types.Named)
	if !ok || named.Obj().Pkg() == nil || !r.c.within(named.Obj().Pkg().Path()) || named.TypeArgs().Len() > 0 {
		return false
	}
	iface, ok := named.Underlying().(*types.Interface)
	if !ok {
		return false
	}
	for _, pkg := range []*types.Package{named.Obj().Pkg(), r.c.l.pkg.Pkg} {
		for impl := range concreteTypes(pkg) {
			if impl.TypeParams().Len() > 0 {
				if implementsByName(impl, iface) {
					return false
				}
				continue
			}
			for _, it := range []types.Type{impl, types.NewPointer(impl)} {
				if !types.Implements(it, iface) {
					continue
				}
				m, ok := lookup(it, pkg, name).(*types.Func)
				if !ok || m.Pkg() == nil || !r.c.within(m.Pkg().Path()) {
					return false
				}
				if !r.followCall(ast.NewIdent(types.TypeString(it, nil)+"."+name), r.c.writeFunc(m, -1, depth)) {
					return false
				}
				break
			}
		}
	}
	return true
}

// givenAsInterface reports a value of type t, holding the root depth steps
// away, given to a library as param, an interface, whose methods the
// library may call and none of which writes the root's memory. A value of
// a type of the module is judged by every method of it the library may
// reach (see methodsWrite), as json.Marshal may call MarshalJSON. One of
// a library's type, by the methods param names, which must be known to
// read or get a copy of a value, as Write on a bytes.Buffer over the
// caller's bytes does not. One whose type is an interface the policy
// judges where the caller gives it, as it judges what it holds.
func (r *typedReader) givenAsInterface(param, t types.Type, depth int) bool {
	ct := coreOf(t)
	if ct == nil || types.IsInterface(ct) {
		return true
	}
	of := ct
	if p, ok := ct.Underlying().(*types.Pointer); ok {
		of = p.Elem()
	}
	if named, ok := types.Unalias(of).(*types.Named); ok && named.Obj().Pkg() != nil && r.c.within(named.Obj().Pkg().Path()) {
		return r.methodsWrite(ct, depth)
	}
	for m := range param.Underlying().(*types.Interface).Methods() {
		called, ok := lookup(ct, m.Pkg(), m.Name()).(*types.Func)
		if !ok {
			return false
		}
		if ruleFor(writerKey(called)).kind == readsReceiver {
			continue
		}
		if of, pointer := receiverOf(called.Signature().Recv()); pointer || !valueOnly(of) && !isTime(of) {
			return false
		}
	}
	return true
}

// methodsWrite reports a value of type t, holding the root depth steps
// away, whose methods of the module write none of its memory: each of a
// type of the module passes the write test, and each an interface of the
// module names, each type that implements it (see implementersWrite). A
// method of a library's type is the library's to read.
func (r *typedReader) methodsWrite(t types.Type, depth int) bool {
	if t == nil {
		return false
	}
	if named, ok := types.Unalias(t).(*types.Named); ok && types.IsInterface(named) {
		if named.Obj().Pkg() == nil || !r.c.within(named.Obj().Pkg().Path()) {
			return true
		}
		for m := range named.Underlying().(*types.Interface).Methods() {
			if !r.implementersWrite(named, m.Name(), depth) {
				return false
			}
		}
		return true
	}
	// Through an interface a value's pointer methods are not called; its
	// value methods are, on a copy.
	for sel := range types.NewMethodSet(t).Methods() {
		m, ok := sel.Obj().(*types.Func)
		if !ok {
			continue
		}
		iface, local := r.c.methodSource(m)
		if iface != nil {
			// A method of an interface it embeds runs on whatever that
			// holds.
			if !r.implementersWrite(iface, m.Name(), depth) {
				return false
			}
			continue
		}
		if !local {
			continue
		}
		if !r.followCall(ast.NewIdent(types.TypeString(t, nil)+"."+m.Name()), r.c.writeFunc(m, -1, depth)) {
			return false
		}
	}
	return true
}

// fullSlice reports a slice expression whose length is its capacity, as
// pending[:0:0], x[:n:n] or x[:len(x):len(x)]: append onto it must
// allocate. The bounds must be one constant, one name, or len or cap of
// one name, so they cannot differ between their two evaluations, as
// limit.Load() twice may.
func fullSlice(e ast.Expr) bool {
	x, ok := ast.Unparen(e).(*ast.SliceExpr)
	if !ok || !x.Slice3 || x.High == nil || x.Max == nil || types.ExprString(x.High) != types.ExprString(x.Max) {
		return false
	}
	switch b := ast.Unparen(x.High).(type) {
	case *ast.BasicLit, *ast.Ident:
		return true
	case *ast.CallExpr:
		f, ok := b.Fun.(*ast.Ident)
		if !ok || f.Name != "len" && f.Name != "cap" || len(b.Args) != 1 {
			return false
		}
		_, name := ast.Unparen(b.Args[0]).(*ast.Ident)
		return name
	}
	return false
}

// runsFunc reports a call of a library given a func it may run on what the
// call is given: an operand, the receiver's included, whose type holds a
// func at any depth, as a variadic ...func, an options struct with a
// callback, or a hook a receiver holds (see holdsFunc). A closure written
// in the call is read where it is, its parameters holding what the call
// is given (see rootsFrom), and nil runs nothing. The receiver is the value
// the method is called on, an embedded field's for a promoted method, and
// is left out where the policy knows the method to read it (w), as
// http.Request's UserAgent reads the request and runs no GetBody.
func (r *typedReader) runsFunc(call *ast.CallExpr, w libraryRule) bool {
	if sel, ok := unindexed(call.Fun).(*ast.SelectorExpr); ok && w.kind != readsReceiver {
		if s := r.b.info.base.Selections[sel]; s != nil && s.Kind() == types.MethodVal && r.holdsFunc(receiverType(s), map[types.Type]bool{}) {
			return true
		}
	}
	for _, e := range call.Args {
		if _, lit := ast.Unparen(e).(*ast.FuncLit); lit || r.b.info.value(e).IsNil() {
			continue
		}
		if r.holdsFunc(r.b.info.TypeOf(e), map[types.Type]bool{}) {
			return true
		}
	}
	return false
}

// receiverType gives the type of the value a method selection calls the
// method on: the operand's, or that of the embedded field a promoted
// method is selected through.
func receiverType(s *types.Selection) types.Type {
	t := s.Recv()
	for _, i := range s.Index()[:len(s.Index())-1] {
		f := process.StructField(process.Deref(t), i)
		if f == nil {
			return s.Recv()
		}
		t = f.Type()
	}
	return t
}

// holdsFunc reports a type whose values hold a func a call may run: a
// func, or one in a field, an element, behind a pointer or in a channel;
// a type parameter whose core type does, or whose constraint has methods,
// which the call may call; or a reflect.Value, which may hold anything.
// A library type's unexported fields are its own: the code read cannot
// put a func there but through a call of the library, which this test
// judges where it is. An embedded one is walked for the exported fields
// it promotes, which the code read can set.
func (r *typedReader) holdsFunc(t types.Type, seen map[types.Type]bool) bool {
	if t == nil || seen[t] {
		return false
	}
	seen[t] = true
	if tp, ok := types.Unalias(t).(*types.TypeParam); ok {
		if iface, ok := tp.Constraint().Underlying().(*types.Interface); ok && iface.NumMethods() > 0 {
			return true
		}
		if core := coreOf(tp); core != t {
			return r.holdsFunc(core, seen)
		}
		return false
	}
	if isNamed(t, "reflect", "Value") {
		return true
	}
	if _, ok := t.Underlying().(*types.Signature); ok {
		return true
	}
	var field func(*types.Var) bool
	if named, ok := types.Unalias(t).(*types.Named); ok && named.Obj().Pkg() != nil && !r.c.within(named.Obj().Pkg().Path()) {
		field = visibleField
	}
	return anyComponent(t.Underlying(), field, func(part types.Type) bool {
		return r.holdsFunc(part, seen)
	})
}

// inClosure reports a stack of ancestors that holds a function literal.
func inClosure(stack []ast.Node) bool {
	for _, n := range stack {
		if _, ok := n.(*ast.FuncLit); ok {
			return true
		}
	}
	return false
}

// Only these packages' NewReader constructors start a fresh chain.
func readerPackage(path string) bool { return path == "bytes" || path == "strings" }

func freshReader(path, name string, args []ast.Expr, fresh func(ast.Expr) bool) bool {
	return name == "NewReader" && readerPackage(path) ||
		len(args) > 0 && sourceReaders[path+"."+name] && fresh(args[0])
}

// sourceReaders read through the reader they are given first, and change
// only themselves and it as they are read. A decoder whose type has a
// func field, as xml.Decoder's CharsetReader, is left out: the callback
// check judges what holds a func.
var sourceReaders = map[string]bool{
	"encoding/json.NewDecoder": true, "encoding/json/jsontext.NewDecoder": true,
	"encoding/csv.NewReader": true, "bufio.NewReader": true, "bufio.NewScanner": true,
}

// freshSource reports a reader the function makes of what it holds and
// only reads through: bytes.NewReader or strings.NewReader of anything, a
// decoder or a buffered reader made of such a reader, or a local set once
// to one of those whose address it never takes, as decoder :=
// jsontext.NewDecoder(bytes.NewReader(raw)). Reading it, or decoding from
// it, moves only its own place, which is no one else's, and writes none
// of what it was made of.
func (r *typedReader) freshSource(e ast.Expr) bool {
	switch x := ast.Unparen(e).(type) {
	case *ast.CallExpr:
		sel, ok := unindexed(x.Fun).(*ast.SelectorExpr)
		if !ok {
			return false
		}
		fn, ok := r.b.info.use(sel.Sel).(*types.Func)
		if !ok || fn.Signature().Recv() != nil {
			return false
		}
		return fn.Pkg() != nil && freshReader(fn.Pkg().Path(), fn.Name(), x.Args, r.freshSource)
	case *ast.Ident:
		v, ok := r.b.info.use(x).(*types.Var)
		if !ok || !localVar(v) {
			return false
		}
		value := r.b.singleAssignment(v, true)
		return value != nil && r.freshSource(value)
	}
	return false
}
