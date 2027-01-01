package extract

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"runtime"
	"strings"
	"unicode/utf8"

	"go.kenn.io/go2tla/internal/process"
	"go.kenn.io/go2tla/internal/syncshape"
	"go.kenn.io/go2tla/internal/tla"
)

// kind is the shape a Go type's values have in the model. Each Go type has
// one, so two values of one type can always be compared: the checker
// reports an error when asked whether an integer equals a string.
type kind int

const (
	// unheld is a type whose values the model cannot hold.
	unheld kind = iota
	boolean
	integer
	// duration is a time.Duration: <<days, seconds, nanoseconds>> (see
	// spans.go).
	duration
	text
	// pointer is the identity of a struct object, or "" for nil.
	pointer
	// mutex is a sync.Mutex: the name of the caller that holds it, or "".
	mutex
	// mapping is the identity of a map object, or "" for nil.
	mapping
	// record is a struct held by value: a function from the name of each
	// field the model holds to its value, as an object in the heap is.
	record
	// sequence is a slice: the identity of its array and its length.
	sequence
	// boxed is an interface: the type it holds and its value.
	boxed
	// callable is a function value: "" for nil, or the name of a function.
	callable
	// atomicKind is a typed atomic of sync/atomic: the integer or boolean it
	// holds, read and written only through its methods.
	atomicKind
	// channel is the identity of a channel object, or "" for nil.
	channel
	// waitGroup is a sync.WaitGroup: its count, read and written only
	// through its methods.
	waitGroup
	// opaque is a comparable value the model holds whole: an array, such
	// as a uuid.UUID, which is the sequence of its elements, or a struct of
	// another package whose fields it does not hold, which is a string (see
	// opaque.go).
	opaque
)

// beginType stops recursive maps, slices and structs at a back edge.
// Each successful entry stays in reading until its caller returns.
func (l *lowerer) beginType(t types.Type) bool {
	if l.reading[t] {
		return false
	}
	if l.reading == nil {
		l.reading = map[types.Type]bool{}
	}
	l.reading[t] = true
	return true
}

// kindOf classifies a type. why says what keeps an unheld type out.
func (l *lowerer) kindOf(t types.Type) (kind, string) {
	return l.classify(t, nil)
}

const recursiveReference = "a scenario check does not read recursive pointer or channel types"

// A pointer or channel can lead straight back to its own declaration.
// Maps and slices already have a representation at a back edge, so
// entering either starts a fresh chain.
func (l *lowerer) classify(t types.Type, chain map[*types.Named]bool) (kind, string) {
	if t == nil || t == types.Typ[types.Invalid] {
		return unheld, "the type check did not resolve its type"
	}
	if named, ok := types.Unalias(t).(*types.Named); ok {
		if obj := named.Obj(); obj.Pkg() != nil {
			switch packagePath(obj.Pkg()) + "." + obj.Name() {
			case "sync.Mutex", "sync.RWMutex":
				return mutex, ""
			case "sync.WaitGroup", "golang.org/x/sync/errgroup.Group", "sync.Once":
				return waitGroup, ""
			case "time.Duration":
				return duration, ""
			case "time.Time":
				// A time is held whole (see times.go).
				return opaque, ""
			}
			if v := l.atomicValue(named); v != nil {
				// An atomic.Pointer reads only where the pointer it holds
				// does.
				if k, why := l.classify(v, chain); k == unheld {
					return unheld, "a scenario check reads an " + types.TypeString(named, l.qualify) + " only where it reads the pointer it holds: " + why
				}
				return atomicKind, ""
			}
			if syncFamily(obj.Pkg()) {
				return unheld, "a scenario check does not read " + obj.Pkg().Name() + "." + obj.Name() + " yet"
			}
		}
		if named.TypeArgs().Len() > 0 && !l.ownInstance(named) {
			return unheld, "a scenario check does not read generic types"
		}
		switch named.Underlying().(type) {
		case *types.Pointer, *types.Chan:
			if chain[named] {
				return unheld, recursiveReference
			}
			if chain == nil {
				chain = make(map[*types.Named]bool)
			}
			chain[named] = true
		}
		// A struct of another package that has no field code outside it
		// could read, and that the model cannot hold field by field, is held
		// whole. One Go cannot compare, as diagnostics.Code with its map,
		// is held whole too: Go itself keeps code from comparing it. One
		// that holds a lock is not, since a copy of it copies the lock.
		if obj := named.Obj(); obj.Pkg() != nil && !l.ownPackage(obj.Pkg()) {
			if st, ok := t.Underlying().(*types.Struct); ok && sealed(st, nil) && !l.locks(st, nil) {
				// One Go cannot compare is held whole only for a package
				// outside the module: a package of the module may keep a
				// value of the scenario in it, and change it later.
				comparable := types.Comparable(t)
				if comparable && !l.heldWhole(st) || !comparable && !l.inModule(obj.Pkg().Path()) {
					return opaque, ""
				}
			}
		}
	}
	switch u := t.Underlying().(type) {
	case *types.Basic:
		switch {
		case u.Info()&types.IsBoolean != 0:
			return boolean, ""
		case u.Info()&types.IsInteger != 0 && (u.Kind() != types.Uintptr || isErrno(t)):
			// syscall.Errno is a uintptr that holds an error number.
			return integer, ""
		case u.Info()&types.IsString != 0:
			return text, ""
		case u.Info()&types.IsFloat != 0:
			// Held whole: see floats.go.
			return opaque, ""
		}
		return unheld, "a scenario check does not read values of type " + types.TypeString(t, l.qualify)
	case *types.Pointer:
		elem := u.Elem()
		if isNamed(elem, "sync", "Cond") || isNamed(elem, "golang.org/x/sync/semaphore", "Weighted") || l.handle(t) {
			return pointer, ""
		}
		k, why := l.classify(elem, chain)
		if k.cell() || k == record || k == waitGroup {
			return pointer, ""
		}
		if _, ok := elem.Underlying().(*types.Struct); !ok && why != recursiveReference {
			return unheld, "a scenario check reads a pointer only when it points to a struct, and this is a " + types.TypeString(t, l.qualify)
		}
		if k == mutex {
			return unheld, "a scenario check does not read a pointer to a " + l.lockName(elem) + " yet: hold the lock by value in the struct it guards"
		}
		return unheld, why
	case *types.Map:
		// A map may hold maps of its own type, as type tree map[string]tree
		// does. A type met again while it is being read is a map, whatever
		// its keys and values turn out to be.
		if !l.beginType(u) {
			return mapping, ""
		}
		defer delete(l.reading, u)
		// A key is one value the checker can compare with another.
		if comparesTime(u.Key()) {
			return unheld, "a scenario check does not read a map keyed by time.Time or a struct containing it, since == also compares the location and monotonic clock reading: key it by t.UnixNano() or similar"
		}
		if !l.validMapKey(u.Key()) {
			return unheld, "a scenario check reads a map whose keys are booleans, integers, strings, pointers, channels, values it holds whole, or structs of those, and this is a " + types.TypeString(t, l.qualify)
		}
		if _, why := l.kindOf(u.Elem()); why != "" {
			return unheld, why
		}
		return mapping, ""
	case *types.Struct:
		return record, ""
	case *types.Interface:
		return boxed, ""
	case *types.Signature:
		return callable, ""
	case *types.Array:
		// An array of no elements holds nothing, whatever its element. A
		// struct holds one, as [0]func(), to keep Go from comparing it.
		if u.Len() == 0 {
			return opaque, ""
		}
		// The element must be a basic type before kindOf reads it, so a
		// type such as [2]*links does not reach itself again.
		if _, ok := u.Elem().Underlying().(*types.Basic); ok {
			switch k, _ := l.kindOf(u.Elem()); k {
			case boolean, integer, duration, text:
				return opaque, ""
			}
		}
		// An array of structs of those is a sequence of records, which
		// TLA+'s = compares as Go's == does.
		const only = "a scenario check reads an array only of booleans, integers or strings, or of structs whose fields are those, and this is a "
		if st, ok := u.Elem().Underlying().(*types.Struct); ok {
			if why := l.flat(st); why != "" {
				return unheld, only + types.TypeString(t, l.qualify) + ": " + why
			}
			// The element must be a struct the model holds field by field,
			// not an instance of another package's generic struct.
			if k, why := l.kindOf(u.Elem()); k != record {
				return unheld, why
			}
			return opaque, ""
		}
		return unheld, only + types.TypeString(t, l.qualify)
	case *types.Chan:
		switch k, why := l.classify(u.Elem(), chain); {
		case k == mutex || k == atomicKind || k == waitGroup:
			return unheld, "a scenario check does not read a channel of " + types.TypeString(u.Elem(), l.qualify) + ": a value sent would be a copy of it"
		case why != "":
			return unheld, why
		}
		return channel, ""
	case *types.Slice:
		// A slice may hold slices of its own type, as a map may.
		if !l.beginType(u) {
			return sequence, ""
		}
		defer delete(l.reading, u)
		switch k, why := l.kindOf(u.Elem()); {
		case k == mutex:
			return unheld, "a scenario check does not read a slice of " + l.lockName(u.Elem()) + ": an element appended would be a copy of a lock"
		case why != "":
			return unheld, why
		}
		return sequence, ""
	}
	return unheld, "a scenario check does not read values of type " + types.TypeString(t, l.qualify) + " yet"
}

// A pointer or channel keys a map by identity. A struct key needs
// Go equality and a complete representation of all of its fields.
func (l *lowerer) validMapKey(t types.Type) bool {
	switch k, _ := l.kindOf(t); k {
	case boolean, integer, duration, text, pointer, opaque, channel:
		return true
	case record:
		st, ok := t.Underlying().(*types.Struct)
		return ok && types.Comparable(t) && l.heldWhole(st) && !l.holdsInterface(t)
	}
	return false
}

// isNamed matches the declaration after resolving aliases. A distinct
// defined type with the same underlying representation does not match.
func isNamed(t types.Type, path, name string) bool {
	n, ok := types.Unalias(t).(*types.Named)
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == path && n.Obj().Name() == name
}

// pointedType resolves *T and aliases of either the pointer or T.
// A defined pointer type is distinct from *T.
func pointedType(t types.Type) *types.Named {
	if p, ok := types.Unalias(t).(*types.Pointer); ok {
		n, _ := types.Unalias(p.Elem()).(*types.Named)
		return n
	}
	return nil
}

// pointerName gives the import path and name in *pkg.T.
func pointerName(t types.Type) (path, name string) {
	if n := pointedType(t); n != nil && n.Obj().Pkg() != nil {
		return n.Obj().Pkg().Path(), n.Obj().Name()
	}
	return "", ""
}

// isTime reports time.Time.
func isTime(t types.Type) bool {
	return isNamed(t, "time", "Time")
}

// flat says why an array of st cannot be held whole, or "" where it can:
// st has fields, and each is a boolean, an integer or a string that the
// model holds as one, so TLA+'s = compares the record as Go's == does the
// struct. A field the record would leave out, as one of an instance of
// another package's generic string type, would make two elements that
// differ in it equal.
func (l *lowerer) flat(st *types.Struct) string {
	if st.NumFields() == 0 {
		return "it has no fields"
	}
	for field := range st.Fields() {
		// Check the shape before recursing so a row such as
		// struct{ next *[1]row } cannot reach itself again.
		var why string
		if b, ok := field.Type().Underlying().(*types.Basic); ok && b.Info()&(types.IsBoolean|types.IsInteger|types.IsString) != 0 {
			var k kind
			k, why = l.kindOf(field.Type())
			if k == boolean || k == integer || k == duration || k == text {
				continue
			}
		}
		reason := "its field " + field.Name() + " is a " + types.TypeString(field.Type(), l.qualify)
		if why != "" {
			reason += " (" + why + ")"
		}
		return reason
	}
	return ""
}

// heldWhole reports a struct each of whose fields the model holds and can
// copy, at any depth.
func (l *lowerer) heldWhole(st *types.Struct) bool {
	if !l.beginType(st) {
		return true
	}
	defer delete(l.reading, st)
	for field := range st.Fields() {
		switch k, _ := l.kindOf(field.Type()); k {
		case unheld, mutex, atomicKind, waitGroup:
			return false
		case record:
			if inner, ok := field.Type().Underlying().(*types.Struct); ok && !l.heldWhole(inner) {
				return false
			}
		}
	}
	return true
}

// packagePath returns the import path of a package, which tells the standard
// library's packages apart from one of the same name: the package under
// check is type-checked under its own import path.
func packagePath(pkg *types.Package) string {
	if pkg == nil {
		return ""
	}
	return pkg.Path()
}

// Synchronization primitives are never read field by field.
func syncFamily(pkg *types.Package) bool { return syncshape.Family[packagePath(pkg)] != "" }

// selection is what the type checker says a selector selects, or nil for a
// name of another package.
func (l *lowerer) selection(x *ast.SelectorExpr) *types.Selection {
	if sel, ok := l.madeSelections[x]; ok {
		return sel
	}
	for scope := l.info.local; scope != nil; scope = scope.parent {
		if sel, ok := scope.Selections[x]; ok {
			return sel
		}
	}
	return l.info.base.Selections[x]
}

// qualify names a package in a type's text: nothing for the package under
// check, and the package's name for any other.
func (l *lowerer) qualify(p *types.Package) string {
	if p == l.home.Pkg {
		return ""
	}
	return p.Name()
}

// held reports whether the model can hold a value of type t, and refuses
// what when it cannot.
func (l *lowerer) held(pos token.Pos, t types.Type, what string) bool {
	if _, why := l.kindOf(t); why != "" {
		l.refuse(pos, "%s: %s", what, why)
		return false
	}
	return true
}

// copies refuses what where it would copy a sync.Mutex. A mutex is the lock
// itself, kept where it is declared and read only through its calls. A copy
// is another lock: Go leaves a caller that waits on the first one waiting,
// and a model that took the copy for the lock would let it go on.
func (l *lowerer) copies(pos token.Pos, t types.Type, what string) bool {
	switch k, _ := l.kindOf(t); k {
	case mutex:
		l.refuse(pos, "%s copies a %s, and a copy of a lock is another lock: a scenario check reads a lock only through its calls", what, l.lockName(t))
		return true
	case atomicKind:
		l.refuse(pos, "%s copies a %s, which Go says not to copy: a scenario check reads an atomic only through its methods", what, types.TypeString(t, l.qualify))
		return true
	case waitGroup:
		l.refuse(pos, "%s copies a %s, which Go says not to copy: a scenario check reads one only through its methods", what, types.TypeString(t, l.qualify))
		return true
	case record:
		if why := l.fieldIssue(t, forCopy); why != "" {
			l.refuse(pos, "%s copies a struct the check cannot copy as a whole: %s", what, why)
			return true
		}
	}
	return false
}

type structUse uint8

const (
	forCopy structUse = iota
	forComparison
)

// A copy can omit fields the model cannot read. Comparison needs every
// non-blank field, since a difference in any of them changes the result.
// A copy includes blank fields and must reject even unmodeled sync types.
func (l *lowerer) fieldIssue(recordType types.Type, use structUse) string {
	for field := range recordType.Underlying().(*types.Struct).Fields() {
		if use == forComparison && field.Name() == "_" {
			continue
		}
		t := field.Type()
		switch k, why := l.kindOf(t); k {
		case unheld:
			if use == forComparison {
				return "its field " + field.Name() + " is one the check does not hold (" + why + ")"
			}
			if !syncPackage(t) {
				continue
			}
			fallthrough
		case atomicKind, waitGroup:
			return "its field " + field.Name() + " is a " + types.TypeString(t, l.qualify) + ", which Go says not to copy"
		case mutex:
			return "its field " + field.Name() + " is a " + l.lockName(t) + ", and a copy of a lock is another lock"
		case record:
			if why := l.fieldIssue(t, use); why != "" {
				return "in its field " + field.Name() + ", " + why
			}
		}
	}
	return ""
}

// lacks says why the model cannot read a record as a whole.
func (l *lowerer) lacks(t types.Type) string {
	if k, _ := l.kindOf(t); k == record {
		return l.fieldIssue(t, forComparison)
	}
	return ""
}

// isRWMutex reports a sync.RWMutex. It is a kind of mutex: held where it is
// declared, never copied or compared, and read only through its calls.
func isRWMutex(t types.Type) bool {
	return isNamed(t, "sync", "RWMutex")
}

// lockName names a lock's type for a message.
func (l *lowerer) lockName(t types.Type) string {
	if isRWMutex(t) {
		return "sync.RWMutex"
	}
	return "sync.Mutex"
}

// rwFree is a sync.RWMutex nobody holds: w is the caller that holds it to
// write, or waits for the readers to leave so it can, and r is how many
// hold it to read.
const rwFree = `[w |-> "", r |-> 0]`

// zero is the zero value of a type the model holds.
func (l *lowerer) zero(t types.Type) string {
	switch k, _ := l.kindOf(t); k {
	case boolean:
		return "FALSE"
	case integer:
		return "0"
	case duration:
		return spanZero
	case mutex:
		if isRWMutex(t) {
			return rwFree
		}
		return `""`
	case atomicKind:
		return l.zero(l.atomicValue(t))
	case waitGroup:
		if isNamed(t, "golang.org/x/sync/errgroup", "Group") {
			return errGroupZero
		}
		return "0"
	case opaque:
		if a := l.heldArray(t); a != nil {
			return l.arrayZero(a)
		}
		if isFloat(t) {
			return `"0"`
		}
		if isTime(t) {
			return timeZero
		}
		return `"{}"`
	case callable:
		return nilFunc
	case text, pointer:
		return `""`
	case record:
		return l.object(t.Underlying().(*types.Struct), nil)
	case sequence:
		return nilSlice
	case boxed:
		return nilBox
	}
	return `""`
}

// object fills omitted fields of a struct literal with their zero values.
func (l *lowerer) object(st *types.Struct, given map[string]string) string {
	return l.recordValue(st, func(f *types.Var) string {
		if v, ok := given[f.Name()]; ok {
			return v
		}
		return l.zero(f.Type())
	})
}

// recordValue writes the fields the model holds. One field with a name
// that cannot appear in a TLA+ record requires function syntax throughout.
func (l *lowerer) recordValue(st *types.Struct, value func(*types.Var) string) string {
	type entry struct{ name, value string }
	var fields []entry
	bare := true
	size := 0
	for field := range st.Fields() {
		if field.Name() == "_" {
			continue
		}
		if k, _ := l.kindOf(field.Type()); k == unheld {
			continue
		}
		f := entry{field.Name(), value(field)}
		fields = append(fields, f)
		bare = bare && tla.RecordField(f.name)
		size += len(f.name) + len(f.value)
	}
	if len(fields) == 0 {
		return "<<>>"
	}
	open, bind, sep, close := "[", " |-> ", ", ", "]"
	if !bare {
		open, bind, sep, close = "(", " :> ", " @@ ", ")"
		for i := range fields {
			fields[i].name = quote(fields[i].name)
			size += 2
		}
	}
	var out strings.Builder
	out.Grow(size + 2 + len(bind)*len(fields) + len(sep)*(len(fields)-1))
	out.WriteString(open)
	for i, f := range fields {
		if i > 0 {
			out.WriteString(sep)
		}
		out.WriteString(f.name)
		out.WriteString(bind)
		out.WriteString(f.value)
	}
	out.WriteString(close)
	return out.String()
}

// place finds where an expression's value is kept. It adds the checks Go
// makes on the way, such as a pointer that is nil.
func (l *lowerer) place(e ast.Expr) (place, bool) {
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident:
		v, ok := l.info.ObjectOf(x).(*types.Var)
		switch {
		case !ok:
			l.refuse(x.Pos(), "%s is not a variable, and a scenario check does not read a function as a value yet", x.Name)
			return place{}, false
		case v.Parent() == l.home.Pkg.Scope() && l.sharedVar(v) && l.packageCode(x.Pos()):
			return l.sharedPlace(x, v)
		case !localVar(v):
			l.refuse(x.Pos(), "%s is a package variable, which a scenario check reads but does not assign", x.Name)
			return place{}, false
		}
		key, ok := l.slot(x, v)
		if ok && l.escapes(v) {
			// Where it is declared, it is given its value in its slot, and
			// moves to its object when the statement ends.
			if l.info.def(x) == v {
				l.declared = append(l.declared, v)
				return place{field: slotPath(key), typ: v.Type()}, true
			}
			return l.escaped(key, v.Type()), true
		}
		return place{field: slotPath(key), typ: v.Type()}, ok
	case *ast.SelectorExpr:
		sel := l.selection(x)
		if sel == nil || sel.Kind() != types.FieldVal {
			l.refuse(x.Pos(), "%s is not a field the check can read", types.ExprString(x))
			return place{}, false
		}
		return l.along(x, x.X, sel.Index())
	case *ast.StarExpr:
		return l.deref(x, e, "a scenario check cannot assign to %s")
	case *ast.IndexExpr:
		switch t := l.underlying(x.X).(type) {
		case *types.Map:
			return l.entry(x, t)
		case *types.Slice:
			return l.elementPlace(x, t)
		}
		if a := l.heldArray(l.info.TypeOf(x.X)); a != nil {
			return l.arrayElementPlace(x, a)
		}
	}
	l.refuse(e.Pos(), "a scenario check cannot assign to %s", types.ExprString(e))
	return place{}, false
}

// embeddedType gives the type reached by a selector and whether the
// path crosses a pointer before its last field.
func embeddedType(t types.Type, indexes []int) (types.Type, bool) {
	indirect := false
	for _, i := range indexes {
		if p, ok := t.Underlying().(*types.Pointer); ok {
			t, indirect = p.Elem(), true
		}
		f := process.StructField(t, i)
		if f == nil {
			return t, indirect
		}
		t = f.Type()
	}
	return t, indirect
}

// A field must have a resolved, representable type for both reads and writes.
func (l *lowerer) heldField(what ast.Expr, t types.Type, index int) *types.Var {
	field := process.StructField(t, index)
	if field == nil {
		l.refuse(what.Pos(), "the type check did not resolve %s", types.ExprString(what))
		return nil
	}
	if !l.held(what.Pos(), field.Type(), "field "+field.Name()) {
		return nil
	}
	return field
}

// along finds the target of a selector. A pointer on the path makes
// the target addressable even if the base is a map entry or a call.
func (l *lowerer) along(what, base ast.Expr, indexes []int) (place, bool) {
	t := l.info.TypeOf(base)
	root := "s"
	var p place
	if alias, ok := l.aliasOf(base); ok {
		p = alias
		p.typ = t.Underlying().(*types.Pointer).Elem()
	} else if pointer, ok := t.Underlying().(*types.Pointer); ok {
		object, ok := l.pointee(base)
		if !ok {
			return place{}, false
		}
		p = l.recordPlace(object, pointer.Elem())
	} else if _, indirect := embeddedType(t, indexes); indirect {
		root, p.typ = l.read(base), t
	} else {
		var ok bool
		if p, ok = l.place(base); !ok {
			return place{}, false
		}
		if p.mapOf != "" {
			l.refuse(what.Pos(), "a scenario check cannot assign to %s", types.ExprString(what))
			return place{}, false
		}
		p.typ = t
	}
	if !l.follow(&p, root, indexes, what.Pos(), what) {
		return place{}, false
	}
	return p, true
}

// follow resolves the embedded fields Go selects implicitly on reads and
// writes. The first nil check belongs to the base, later ones to the selector.
func (l *lowerer) follow(p *place, root string, indexes []int, at token.Pos, what ast.Expr) bool {
	for _, index := range indexes {
		if pointer, ok := p.typ.Underlying().(*types.Pointer); ok {
			object := p.at(root, "s.h")
			l.checkNil(at, object)
			*p = l.recordPlace(object, pointer.Elem())
		}
		field := l.heldField(what, p.typ, index)
		if field == nil {
			return false
		}
		p.selectField(field)
		at = what.Pos()
	}
	return true
}

// selected reads a field: through a pointer, of a struct held by value, or
// of a struct embedded by value in either. Where the pointer is nil, Go
// stops the program.
func (l *lowerer) selected(x *ast.SelectorExpr, sel *types.Selection) string {
	t := l.info.TypeOf(x.X)
	// A field read through another name for a place reads the place.
	if alias, ok := l.aliasOf(x.X); ok {
		value, _, ok := l.through(alias.read(), t.Underlying().(*types.Pointer).Elem(), sel.Index(), x.X.Pos(), x)
		if !ok {
			return "FALSE"
		}
		return value
	}
	if _, ok := t.Underlying().(*types.Pointer); ok && !l.held(x.X.Pos(), t, types.ExprString(x.X)) {
		return "FALSE"
	}
	value, t, ok := l.through(l.read(x.X), t, sel.Index(), x.X.Pos(), x)
	if !ok {
		return "FALSE"
	}
	if k, _ := l.kindOf(t); k == mutex {
		l.refuse(x.Pos(), "%s is a %s, which the check reads only through its calls", types.ExprString(x), l.lockName(t))
	}
	return value
}

// through follows a path of fields from a value of type t and returns the
// value it leads to and its type. at is where the first pointer on the way
// is written, and what the expression the path is of.
func (l *lowerer) through(value string, t types.Type, indexes []int, at token.Pos, what ast.Expr) (string, types.Type, bool) {
	p := place{typ: t}
	if !l.follow(&p, value, indexes, at, what) {
		return "", nil, false
	}
	return p.value(value, "s.h"), p.typ, true
}

// pointee reads a pointer expression whose object the code goes on to use,
// and adds Go's check that the pointer is not nil.
func (l *lowerer) pointee(e ast.Expr) (string, bool) {
	if !l.held(e.Pos(), l.info.TypeOf(e), types.ExprString(e)) {
		return "", false
	}
	p := l.expr(e)
	l.checkNil(e.Pos(), p)
	return p, true
}

// value reads an expression as a value of the type to, which is where Go
// says what an untyped nil is.
func (l *lowerer) value(e ast.Expr, to types.Type) string { return l.valueBy(l.expr, e, to) }

// carried is value for a use that only moves what it reads (see carry).
func (l *lowerer) carried(e ast.Expr, to types.Type) string { return l.valueBy(l.carry, e, to) }

func (l *lowerer) valueBy(read func(ast.Expr) string, e ast.Expr, to types.Type) string {
	if l.info.value(e).IsNil() {
		if to == nil || !l.held(e.Pos(), to, "nil") {
			return `""`
		}
		return l.zero(to)
	}
	from := l.info.TypeOf(e)
	if isInterface(from) && to != nil && !isInterface(to) {
		l.refuse(e.Pos(), "a scenario check does not read %s, an interface, where Go converts the other side to it, as a %s", types.ExprString(e), types.TypeString(to, l.qualify))
		return l.zero(to)
	}
	value := read(e)
	if isDuration(from) && to == types.Typ[types.Int] {
		// A duration can be an index, a bound of a slice or a size, which
		// each want an integer.
		return l.spanNumber(e.Pos(), value)
	}
	return l.box(e.Pos(), value, from, to)
}

// underlying returns nil for an expression without a resolved type.
func (l *lowerer) underlying(e ast.Expr) types.Type {
	if t := l.info.TypeOf(e); t != nil {
		return t.Underlying()
	}
	return nil
}

// expr reads an expression as a value the code keeps, passes or compares:
// it returns its value over the state s, and adds the checks Go makes while
// it evaluates it. A struct read this way is copied, so one the model
// cannot copy as a whole is refused.
//
// It is the one gate for what the check does not know, as the seconds since
// 1970: a use of such a value ends the check here. A use has to ask for the
// value as it is, with carry, to let one through. Those that do only move it: an
// assignment, a copy, an argument, a result, a field, an element, a send; put it
// in a text or an error, which is then unknown too; or are operations on
// durations and times that know what to do with one (see Gaps).
//
// A map the model does not hold is refused here too. A call of another package
// may give one, which the model has only as nil, and nil would read as empty.
func (l *lowerer) expr(e ast.Expr) string {
	if l.mapOf(e) != nil && !l.held(e.Pos(), l.info.TypeOf(e), types.ExprString(e)) {
		return `""`
	}
	value := l.carry(e)
	if !l.mayCarry(e) {
		return value
	}
	if k, _ := l.kindOf(l.info.TypeOf(e)); k == integer && l.wides() {
		// One past 32 bits is known, and this use does not compute with it.
		l.readable(e.Pos(), value)
		return value
	}
	l.knownSpans(e.Pos(), l.info.TypeOf(e), value)
	return value
}

// summand reads an operand of an arithmetic operator. A sum of durations or of
// texts may hold an unknown one, and is unknown then.
func (l *lowerer) summand(e ast.Expr) string {
	if k, _ := l.kindOf(l.info.TypeOf(e)); k == duration || k == text {
		return l.carry(e)
	}
	return l.numeric(e)
}

// mayCarry reports an expression that may give an unknown value. One computed
// from integers does not: its operands were read by expr.
func (l *lowerer) mayCarry(e ast.Expr) bool {
	e = ast.Unparen(e)
	t := l.info.TypeOf(e)
	if t == nil || l.info.value(e).Value != nil {
		return t != nil && l.isPast(e)
	}
	k, _ := l.kindOf(t)
	if k == integer && l.wides() {
		return true
	}
	switch x := e.(type) {
	case *ast.BinaryExpr, *ast.UnaryExpr:
		return k != integer && k != boolean
	case *ast.CallExpr:
		return k != integer || builtinName(l.info.base, x.Fun) == ""
	}
	return true
}

// carry reads an expression as expr does, for a use that lets an unknown value
// through.
func (l *lowerer) carry(e ast.Expr) string {
	if t := l.info.TypeOf(e); t != nil {
		if k, _ := l.kindOf(t); (k == record || k == atomicKind || k == waitGroup) && l.copies(e.Pos(), t, types.ExprString(e)) {
			return l.zero(t)
		}
	}
	return l.read(e)
}

// read reads an expression: a value, or a struct that the code goes on to
// take a field of.
func (l *lowerer) read(e ast.Expr) string {
	// An operand already evaluated, such as a receive or short circuit.
	if key, ok := l.temps[e]; ok {
		return read(key)
	}
	tv := l.info.value(e)
	if tv.Type == nil || tv.Type == types.Typ[types.Invalid] {
		l.refuse(e.Pos(), "the type check did not resolve %s", types.ExprString(e))
		return "FALSE"
	}
	if tv.Value != nil {
		return l.constant(e, tv)
	}
	if tv.IsNil() {
		l.refuse(e.Pos(), "a scenario check does not read nil here")
		return `""`
	}
	if fn := l.indexedFunction(e); fn != nil {
		return funcValue(l.functionCandidate(e, fn).name, nil)
	}
	switch x := e.(type) {
	case *ast.ParenExpr:
		return l.read(x.X)
	case *ast.SelectorExpr:
		if sel := l.selection(x); sel != nil && sel.Kind() == types.FieldVal {
			// A template is held as a library object the model does not
			// look into, as a handle is: no field of one is read, also one
			// promoted from a template a struct embeds.
			if l.throughTemplate(sel) {
				l.refuse(x.Pos(), "%s is a field of a %s, which the model holds without its fields: a scenario check reads a template only through its methods", types.ExprString(x), types.TypeString(sel.Recv(), l.qualify))
				return l.zero(l.info.TypeOf(x))
			}
			return l.selected(x, sel)
		}
		if sel := l.selection(x); sel != nil && sel.Kind() == types.MethodVal {
			return l.methodValue(x, sel)
		}
		if sel := l.selection(x); sel != nil && sel.Kind() == types.MethodExpr {
			return l.methodExprValue(x, sel)
		}
		// A function of another package used as a value is its name.
		if fn, ok := l.info.use(x.Sel).(*types.Func); ok && l.selection(x) == nil {
			return funcValue(l.functionCandidate(x, fn).name, nil)
		}
		if v, ok := l.info.use(x.Sel).(*types.Var); ok && l.selection(x) == nil {
			return l.packageValue(x, v)
		}
		l.refuse(x.Pos(), "%s is not a field the check can read", types.ExprString(x))
		return "FALSE"
	case *ast.Ident:
		// A function used as a value is its name.
		if fn, ok := l.info.ObjectOf(x).(*types.Func); ok {
			return funcValue(l.functionCandidate(x, fn).name, nil)
		}
		if v, ok := l.info.ObjectOf(x).(*types.Var); ok && v.Parent() != nil && v.Pkg() != nil && v.Parent() == v.Pkg().Scope() {
			return l.packageValue(x, v)
		}
		p, ok := l.place(e)
		if !ok {
			return "FALSE"
		}
		if k, _ := l.kindOf(p.typ); k == mutex {
			l.refuse(e.Pos(), "%s is a %s, which the check reads only through its calls", types.ExprString(e), l.lockName(p.typ))
		}
		return p.read()
	case *ast.UnaryExpr:
		return l.unary(x)
	case *ast.BinaryExpr:
		return l.binary(x)
	case *ast.IndexExpr:
		switch t := l.underlying(x.X).(type) {
		case *types.Map:
			return l.index(x, t)
		case *types.Slice:
			p, ok := l.elementPlace(x, t)
			if !ok {
				return "FALSE"
			}
			return p.read()
		}
		if a := l.heldArray(l.info.TypeOf(x.X)); a != nil {
			return l.arrayElement(x, a)
		}
		if isString(l.info.TypeOf(x.X)) {
			return l.textIndex(x)
		}
	case *ast.FuncLit:
		// A function literal used as a value is named by its place, and
		// carries the objects of the variables it captures.
		return l.literalValue(x)
	case *ast.SliceExpr:
		return l.sliced(x)
	case *ast.CompositeLit:
		switch u := tv.Type.Underlying().(type) {
		case *types.Slice:
			return l.literal(x, u)
		case *types.Map:
			return l.makeMap(x, x)
		case *types.Pointer:
			// An element of a literal, written without its &T.
			return l.allocate(x, x)
		case *types.Struct:
			if k, _ := l.kindOf(tv.Type); k == opaque {
				return l.opaqueLiteral(x)
			}
			// A struct held by value: nothing is made, and it has no
			// identity.
			return l.structOf(u, l.given(x, u))
		case *types.Array:
			return l.opaqueLiteral(x)
		}
	case *ast.CallExpr:
		if id, ok := ast.Unparen(x.Fun).(*ast.Ident); ok {
			if b, ok := l.info.use(id).(*types.Builtin); ok {
				// append is called in the order of the statement, and its
				// result is kept where the call left it.
				if keys, made := l.results[x]; made && len(keys) == 1 {
					return read(keys[0])
				}
				if value, ok := l.builtin(x, b); ok {
					return value
				}
				// What a built-in does depends on what it is given.
				if name := b.Name(); (name == "len" || name == "cap") && len(x.Args) == 1 {
					l.refuse(x.Pos(), "a scenario check does not read the built-in %s of a %s yet", name, types.TypeString(l.info.TypeOf(x.Args[0]), l.qualify))
				} else {
					l.refuse(x.Pos(), "a scenario check does not read the built-in %s yet", name)
				}
				return "FALSE"
			}
		}
		if keys, made := l.results[x]; made {
			if len(keys) == 1 {
				return read(keys[0])
			}
			return "FALSE"
		}
		if l.info.value(x.Fun).IsType() && len(x.Args) == 1 {
			return l.convert(x, tv.Type)
		}
		l.refuse(x.Pos(), "a scenario check does not read the call %s where it is written yet", types.ExprString(x))
		return "FALSE"
	}
	if star, ok := e.(*ast.StarExpr); ok {
		if p, ok := l.deref(star, e, "a scenario check does not read %s yet"); ok {
			return p.read()
		}
		return "FALSE"
	}
	l.refuse(e.Pos(), "a scenario check does not read %s yet", types.ExprString(e))
	return "FALSE"
}

// constant writes a constant the type checker evaluated.
func (l *lowerer) constant(e ast.Expr, tv types.TypeAndValue) string {
	// A constant of a float type, also one written as an integer, as the
	// 2 of Multiplier = 2.
	if tv.Type != nil && isFloat(tv.Type) {
		return floatText(tv.Value, tv.Type)
	}
	switch tv.Value.Kind() {
	case constant.Bool:
		return boolText(constant.BoolVal(tv.Value))
	case constant.Int:
		if n, exact := constant.Int64Val(tv.Value); exact {
			if isDuration(tv.Type) {
				return spanText(n)
			}
			return l.integer(n)
		}
		l.refuse(e.Pos(), "%s is above the largest integer the model holds", types.ExprString(e))
	case constant.String:
		value := constant.StringVal(tv.Value)
		if !l.printable(e, value) {
			return `""`
		}
		return quote(value)
	default:
		l.refuse(e.Pos(), "a scenario check does not read values of type %s", types.TypeString(tv.Type, l.qualify))
	}
	return "0"
}

// printable reports a string the model can keep: valid UTF-8 with no
// control character other than a newline or a tab. It refuses any other
// string at e.
func (l *lowerer) printable(e ast.Expr, value string) bool {
	if why := unkept(value); why != "" {
		l.refuse(e.Pos(), "%s %s", types.ExprString(e), why)
		return false
	}
	return true
}

// unkept says why the model cannot keep a string, or gives "".
func unkept(value string) string {
	if !utf8.ValidString(value) {
		return "holds bytes that are not UTF-8, which the model does not keep"
	}
	if strings.ContainsRune(value, nulRune) {
		return "holds U+E000, which the model uses for NUL"
	}
	return ""
}

// unary reads !x, -x, +x, ^x and the address of a new struct.
func (l *lowerer) unary(x *ast.UnaryExpr) string {
	switch x.Op {
	case token.ARROW:
		l.refuse(x.Pos(), "a scenario check reads a receive only as a statement of its own, as <-ch, v := <-ch or v, ok := <-ch, or as a case of a select: move %s out of this expression", types.ExprString(x))
		return l.zero(l.info.TypeOf(x))
	case token.NOT:
		return "(~" + l.expr(x.X) + ")"
	case token.ADD:
		return l.numeric(x.X)
	case token.XOR:
		return l.complement(x)
	case token.SUB:
		t := l.info.TypeOf(x)
		return l.arithmetic(x.Pos(), token.SUB, t, l.zero(t), l.summand(x.X), x.X)
	case token.AND:
		if lit, ok := ast.Unparen(x.X).(*ast.CompositeLit); ok {
			if l.cellPointer(l.info.TypeOf(x)) {
				// &ID{1} of a value held whole is a new cell, and so is
				// &atomic.Bool{}, which holds the zero value.
				value := ""
				if of := l.info.TypeOf(lit); l.atomicValue(of) != nil {
					value = l.zero(of)
				} else {
					value = l.expr(lit)
				}
				key := l.local("new", l.info.TypeOf(x))
				l.ownObject(x.Pos(), key, l.cellObject(l.info.TypeOf(lit), value), l.info.TypeOf(lit))
				return read(key)
			}
			if t := l.info.TypeOf(x); len(lit.Elts) == 0 && opaqueHandle(t) && l.handle(t) {
				if !l.canAllocate(x) {
					return `""`
				}
				// Like a constructor result, a handle has identity but no heap fields.
				key := l.local("handle", t)
				p := l.pool(x.Pos(), l.handleSite(t, 0), nil)
				l.check(p.full, p.halt)
				l.emit(x.Pos(), tla.Transition(l.next(), p.advance, write(key)+" = "+p.next))
				return read(key)
			}
			if _, isStruct := l.info.TypeOf(lit).Underlying().(*types.Struct); !isStruct || l.handle(l.info.TypeOf(x)) {
				l.refuse(x.Pos(), "%s takes the address of a value of another package the check holds whole, which it does not read yet", types.ExprString(x))
				return `""`
			}
			return l.allocate(x, lit)
		}
		// A variable whose address is taken lives in an object of its own,
		// and its address is that object.
		if id, ok := ast.Unparen(x.X).(*ast.Ident); ok {
			if v, ok := l.info.use(id).(*types.Var); ok && (l.cellPointer(l.info.TypeOf(x)) || l.recordPointer(l.info.TypeOf(x))) {
				if why, unshared := l.unshared[v]; unshared {
					l.refuse(x.Pos(), "%s takes the address of %s, %s, which a scenario check does not give an object of its own yet: copy it into a variable declared with := or var", types.ExprString(x), id.Name, why)
					return `""`
				}
			}
			if v, ok := l.info.use(id).(*types.Var); ok && l.escapes(v) {
				if key, ok := l.slot(id, v); ok {
					return read(key)
				}
				return `""`
			}
		}
		// The address of a field that lives in a cell is the cell, named
		// after the object the field is in (see fieldcells.go).
		if sel, ok := ast.Unparen(x.X).(*ast.SelectorExpr); ok {
			if s := l.selection(sel); s != nil && s.Kind() == types.FieldVal {
				if f, ok := s.Obj().(*types.Var); ok && l.inCell(f) {
					cell, _ := l.fieldCellAddress(x, sel)
					return cell
				}
			}
		}
		// The address of a value of another package that code outside it
		// cannot look into, and that Go cannot compare, as a bytes.Buffer,
		// is a handle (see handle). Code reads such a value only through
		// its package's methods, which follow the policy, so the model
		// keeps none of its state. One Go can compare, as a netip.Addr, is
		// held whole, and a write through its address would change it.
		if t := l.info.TypeOf(x); l.handle(t) && !types.Comparable(t.Underlying().(*types.Pointer).Elem()) {
			// Reaching the variable or the field has Go's checks, as a nil
			// pointer on the way.
			if _, ok := ast.Unparen(x.X).(*ast.Ident); !ok {
				if _, ok := l.place(x.X); !ok {
					return `""`
				}
			}
			return quote("{" + types.TypeString(t, l.qualify) + "}")
		}
		// The address of a field of a local struct nothing reads after it
		// is a new cell of a copy of the field (see fieldcopy.go).
		if l.cellPointer(l.info.TypeOf(x)) && l.fieldCopy(x) {
			value := l.numeric(x.X)
			key := l.local("new", l.info.TypeOf(x))
			l.ownObject(x.Pos(), key, l.cellObject(l.info.TypeOf(x.X), value), l.info.TypeOf(x.X))
			return read(key)
		}
		l.refuse(x.Pos(), "%s takes the address of a variable or a field, and a scenario check follows a pointer only to an object made by &T{...}", types.ExprString(x))
		return `""`
	}
	l.refuse(x.Pos(), "a scenario check does not read the operator %s", x.Op)
	return "FALSE"
}

// operators are the arithmetic operators the model reads, by the token of
// their assignment form.
var operators = map[token.Token]token.Token{
	token.ADD_ASSIGN: token.ADD, token.SUB_ASSIGN: token.SUB, token.MUL_ASSIGN: token.MUL,
	token.QUO_ASSIGN: token.QUO, token.REM_ASSIGN: token.REM,
}

// rightGuard is the condition under which Go evaluates x.Y.
func rightGuard(x *ast.BinaryExpr, left string) string {
	if x.Op == token.LOR {
		return "(~" + left + ")"
	}
	return left
}

// A panic on the right can stop execution only if Go gets that far.
// The left operand may already have been saved before a call.
func (l *lowerer) shortCircuit(x *ast.BinaryExpr, left string) string {
	l.guards = append(l.guards, rightGuard(x, left))
	right := l.expr(x.Y)
	l.guards = l.guards[:len(l.guards)-1]
	if x.Op == token.LAND {
		return "(IF " + left + " THEN " + right + " ELSE FALSE)"
	}
	return "(IF " + left + " THEN TRUE ELSE " + right + ")"
}

// binary reads an operator with two operands.
func (l *lowerer) binary(x *ast.BinaryExpr) string {
	switch x.Op {
	case token.LAND, token.LOR:
		return l.shortCircuit(x, l.expr(x.X))
	case token.EQL, token.NEQ:
		// One side may be nil, which has the other side's type. Where one
		// side is an interface, Go puts the other in it.
		t := l.info.TypeOf(x.X)
		if tv := l.info.value(x.X); tv.IsNil() || isInterface(l.info.TypeOf(x.Y)) {
			t = l.info.TypeOf(x.Y)
		}
		// What cannot be compared is refused once, for the comparison.
		k, ok := l.comparisonKind(x.Pos(), t)
		if !ok {
			return "FALSE"
		}
		a, b := l.comparand(x.X, t), l.comparand(x.Y, t)
		l.decided(x, t, a, b)
		equal := l.equal(x.Pos(), t, k, a, b)
		if x.Op == token.NEQ {
			return "(~" + equal + ")"
		}
		return equal
	case token.LSS, token.LEQ, token.GTR, token.GEQ:
		t := l.info.TypeOf(x.X)
		if isString(t) || isDuration(t) {
			// Where a duration may be unknown, the comparison is a step of
			// its own (see asksGap), and this one is not reached.
			a, b := l.value(x.X, t), l.value(x.Y, t)
			l.decided(x, t, a, b)
			return l.inOrder(t, x.Op, a, b)
		}
		if k, _ := l.kindOf(t); k != integer {
			why := ""
			if isFloat(t) {
				why = ": the model holds a float only to tell it equal to another or not"
			}
			l.refuse(x.Pos(), "a scenario check orders integers, strings and durations only, and %s is a %s%s", types.ExprString(x.X), types.TypeString(t, l.qualify), why)
			return "FALSE"
		}
		a, b := l.comparand(x.X, t), l.comparand(x.Y, l.info.TypeOf(x.Y))
		l.decided(x, t, a, b)
		if l.wides() {
			return l.inOrder(t, x.Op, a, b)
		}
		return "(" + a + " " + x.Op.String() + " " + b + ")"
	case token.ADD, token.SUB, token.MUL, token.QUO, token.REM:
		return l.arithmetic(x.Pos(), x.Op, l.info.TypeOf(x), l.summand(x.X), l.summand(x.Y), x.Y)
	}
	if isBitOperator(x.Op) {
		return l.bitwise(x.Pos(), x.Op, l.info.TypeOf(x), l.summand(x.X), l.bits(x.Op, x.Y), x.Y)
	}
	l.refuse(x.Pos(), "a scenario check does not read the operator %s", x.Op)
	return "FALSE"
}

// Go orders strings by their bytes, and durations by their length. Both
// rules and executable code use the same strict ordering, reversing the
// arguments for > and <=.
func (l *lowerer) inOrder(t types.Type, op token.Token, a, b string) string {
	if op == token.GTR || op == token.LEQ {
		a, b = b, a
	}
	if op == token.LEQ || op == token.GEQ {
		return "(~" + l.before(t, a, b) + ")"
	}
	return "(" + l.before(t, a, b) + ")"
}

// Validate the type before reading either operand of a comparison.
func (l *lowerer) comparisonKind(pos token.Pos, t types.Type) (kind, bool) {
	k, why := l.kindOf(t)
	if why != "" {
		l.refuse(pos, "this comparison: %s", why)
		return unheld, false
	}
	if k == record {
		if why := l.fieldIssue(t, forComparison); why != "" {
			l.refuse(pos, "this comparison is of a struct the check cannot compare as a whole: %s", why)
			return unheld, false
		}
	}
	return k, true
}

// equal compares two values of the type t.
func (l *lowerer) equal(pos token.Pos, t types.Type, k kind, a, b string) string {
	if isTime(t) {
		l.refuse(pos, "a scenario check does not compare times with == or !=, which also compares their location and monotonic clock reading: compare them with Equal")
		return "FALSE"
	}
	switch k {
	case mutex:
		l.refuse(pos, "a scenario check does not compare a %s", l.lockName(t))
		return "FALSE"
	case atomicKind:
		l.refuse(pos, "a scenario check does not compare a %s: compare what Load gives", types.TypeString(t, l.qualify))
		return "FALSE"
	case waitGroup:
		l.refuse(pos, "a scenario check does not compare a %s", types.TypeString(t, l.qualify))
		return "FALSE"
	case record:
		if comparesTime(t) {
			l.refuse(pos, "this comparison is of a struct with a time.Time field, whose == also compares the location and monotonic clock reading: compare the fields separately and use Equal for times")
			return "FALSE"
		}
		if l.holdsInterface(t) {
			l.refuse(pos, "a scenario check does not compare structs that hold an interface with == or !=: compare the fields you need one by one")
			return "FALSE"
		}
	}
	c := l.compareValues(t, a, b)
	if k == boxed {
		// An error a call outside the package returned has no identity the
		// check knows: it may be io.EOF, or another error of its own.
		o := quote(outsideError)
		l.halts(pos, "(("+boxedType(a)+" = "+o+" /\\ "+boxedType(b)+` # "") \/ (`+boxedType(b)+" = "+o+" /\\ "+boxedType(a)+` # ""))`, "this == or != compares an error a call outside the package returned, whose identity the check does not know: compare it with errors.Is, or give the call a stub,")
		// A value of another package the policy made up has no identity
		// the check knows either: every one is held as one value.
		v := quote(outsideValue)
		l.halts(pos, "(("+boxedType(a)+" = "+v+" /\\ "+boxedType(b)+` # "") \/ (`+boxedType(b)+" = "+v+" /\\ "+boxedType(a)+` # ""))`, "this == or != compares a value a call outside the package returned in an interface, whose identity the check does not know: give the call a stub,")
		if empty := t.Underlying().(*types.Interface).Empty(); empty || isContext(t) {
			// The model holds every context of a library as one value.
			ctx := quote(contextType)
			l.halts(pos, "(("+boxedType(a)+" = "+ctx+" /\\ "+boxedType(b)+` # "") \/ (`+boxedType(b)+" = "+ctx+" /\\ "+boxedType(a)+` # ""))`, "this == or != compares a context with another value, and the check does not know which call made it: compare it with nil, or keep what tells the two apart in a variable,")
		}
		// Two structs in interfaces compare their interface fields too.
		l.checkComparison(pos, c, "this == or != compares structs in interfaces whose fields hold an error or a value of unknown identity, or compares a time.Time: compare the fields separately and use Equal for times,")
	} else if k != record && (l.unknownIn(t, a) != "" || l.unknownIn(t, b) != "") {
		l.knownSpans(pos, t, a)
		l.knownSpans(pos, t, b)
	} else if c.blind != "FALSE" {
		// Two handles, also in fields of structs, of which one is a value
		// the policy made up whose identity the check does not know.
		holds := "a value another package gave whose identity the check does not know, as a method's result: compare one made by a function of its package, as a constructor, or give the call a stub,"
		if l.unknownIn(t, a) != "" {
			holds = "what the check does not know, as a number or a duration read from the machine's clock, or a value another package gave: compare the fields you need one by one, or give the call that gives it a stub,"
		}
		l.halts(pos, c.blind, "this == or != compares a "+types.TypeString(t, l.qualify)+" that holds "+holds)
	}
	return c.eq
}

// arithmetic reads a op b for integers of type t, with what Go does at the
// edges: a zero divisor stops the program, and a result outside the type's
// range wraps around. The model does not follow a value that wrapped in a
// type narrower than 64 bits, so that ends the check.
func (l *lowerer) arithmetic(pos token.Pos, op token.Token, t types.Type, a, b string, divisor ast.Expr) string {
	// Strings are joined.
	k, _ := l.kindOf(t)
	if k == text && op == token.ADD {
		return l.ifKnownScalar("("+a+" \\o "+b+")", a, b)
	}
	if k == duration {
		return l.spanArithmetic(pos, op, a, b, divisor)
	}
	if k != integer {
		l.refuse(pos, "a scenario check does arithmetic on integers only, and this is a %s", types.TypeString(t, l.qualify))
		return "0"
	}
	zero := b + " = 0"
	if l.wides() {
		zero = "GoIntSame(" + b + ", 0)"
	}
	var value string
	switch op {
	case token.ADD, token.SUB, token.MUL:
		value = "(" + a + " " + op.String() + " " + b + ")"
	case token.QUO, token.REM:
		l.panics(divisor.Pos(), zero, "panic: runtime error: integer divide by zero")
		value = "GoQuo(" + a + ", " + b + ")"
		if op == token.REM {
			value = "GoRem(" + a + ", " + b + ")"
		}
	}
	if l.wides() {
		value = l.wideArithmetic(op, t, a, b)
	}
	l.within(pos, t, value)
	return value
}

// within ends the check when an integer leaves the range of its type. The
// checker reports a result outside 32 bits as an error, which ends the check
// too, so a type at least that wide needs a test only where it has no sign. A
// scenario that holds an integer past 32 bits computes past them, and tests
// both ends of the type.
func (l *lowerer) within(pos token.Pos, t types.Type, value string) {
	if _, ok := t.Underlying().(*types.Basic); !ok {
		return
	}
	bits, unsigned := integerSize(t)
	if l.unknowns() && !literal(value) {
		// One the check does not know passes on as it is.
		if known := l.unknownIn(t, value); known != "" {
			l.guards = append(l.guards, "~"+known)
			defer func() { l.guards = l.guards[:len(l.guards)-1] }()
		}
	}
	var out []string
	switch {
	case l.wides():
		out = append(out, outside(t, value))
	case unsigned:
		out = append(out, value+" < 0")
		if bits < 32 {
			out = append(out, value+" > "+number(1<<bits-1))
		}
	case bits < 32:
		out = append(out, value+" < "+number(-1<<(bits-1)), value+" > "+number(1<<(bits-1)-1))
	}
	switch {
	case unsigned && bits == 64:
		// A negative number here is a value below 0, or one above the
		// largest signed number, which Go holds and the model does not.
		l.halts(pos, strings.Join(out, " \\/ "), fmt.Sprintf("a %s went below 0, where Go wraps around, or above 9223372036854775807, the largest number the model holds, and the model follows neither", types.TypeString(t, l.qualify)))
	case len(out) > 0:
		l.halts(pos, strings.Join(out, " \\/ "), fmt.Sprintf("a %s left the range of its type, where Go wraps around and the model does not follow", types.TypeString(t, l.qualify)))
	}
}

// convert reads a conversion between integer types, or between types with
// one underlying type.
func (l *lowerer) convert(x *ast.CallExpr, to types.Type) string {
	// []T(nil) is the nil slice of its type, and map[K]V(nil) the nil map.
	if tv := l.info.value(x.Args[0]); tv.IsNil() {
		return l.value(x.Args[0], to)
	}
	if isInterface(to) {
		return l.carried(x.Args[0], to)
	}
	if inner, ok := ast.Unparen(x.Args[0]).(*ast.CallExpr); ok && l.convertedSeconds(inner) {
		return l.wholeSeconds(x, to)
	}
	from := l.info.TypeOf(x.Args[0])
	a, _ := l.kindOf(from)
	b, why := l.kindOf(to)
	switch {
	case a == text && isBytes(to) && b != unheld:
		return l.textBytes(x)
	case b == text && isBytes(from) && a != unheld:
		return l.bytesText(x)
	case b == text && a == integer:
		return l.runeText(x)
	}
	value := l.carry(x.Args[0])
	switch {
	case b == unheld:
		l.refuse(x.Pos(), "%s: %s", types.ExprString(x), why)
	case a == duration && b == integer:
		value = l.spanNumber(x.Pos(), value)
		l.within(x.Pos(), to, value)
	case a == integer && b == duration:
		return l.spanOf(x.Args[0], value)
	case a == integer && b == integer:
		l.within(x.Pos(), to, value)
	case a != b || !types.IdenticalIgnoreTags(from.Underlying(), to.Underlying()):
		l.refuse(x.Pos(), "a scenario check does not read the conversion %s", types.ExprString(x))
	}
	return value
}

// typeName is the one name of a defined type in the model: its name for a
// type of the package pkg, and its import path and name for any other, so
// that two packages of one name do not share it.
func typeName(pkg *types.Package, t *types.Named) string {
	name := t.Obj().Name()
	if t.Obj().Pkg() != nil && t.Obj().Pkg() != pkg {
		name = t.Obj().Pkg().Path() + "." + name
	}
	// Each instance of a generic type is a type of its own, named with its
	// type arguments, as cache[string] or cache[example.com/p.Key].
	if t.TypeArgs().Len() > 0 {
		name += "[" + typeArguments(t.TypeArgs().Types(), types.RelativeTo(pkg), ",") + "]"
	}
	return name
}

// structSite is the name of a place that makes objects of a struct type
// with no name, in an object's identity. struct is a keyword, so no type
// has the name, and GoObjects does not take it.
const structSite = "struct"

// allocate reads &T{...}: it takes the next object from the pool of this
// place in the source and returns its identity.
func (l *lowerer) allocate(x ast.Expr, lit *ast.CompositeLit) string {
	// The literal has the struct's type, or the pointer's where an element
	// of another literal leaves the &T out.
	t := l.info.TypeOf(lit)
	if p, ok := t.Underlying().(*types.Pointer); ok {
		t = p.Elem()
	}
	// A typed atomic, as an element of []*atomic.Bool{{}}, is a cell
	// that holds its zero value, as &atomic.Bool{} is.
	if l.atomicValue(t) != nil && l.cellPointer(types.NewPointer(t)) {
		key := l.local("new", types.NewPointer(t))
		l.ownObject(x.Pos(), key, l.cellObject(t, l.zero(t)), t)
		return read(key)
	}
	if _, isStruct := t.Underlying().(*types.Struct); !isStruct {
		l.refuse(x.Pos(), "%s makes a pointer to a value that is no struct inside another literal, which a scenario check does not read yet: write &T{...} for it", types.ExprString(x))
		return `""`
	}
	if isNamed(t, "sync", "Cond") {
		l.refuse(x.Pos(), "a scenario check reads a sync.Cond made by sync.NewCond(&x.mu), and not %s", types.ExprString(x))
		return `""`
	}
	// A WaitGroup is the object it lives in: &sync.WaitGroup{} makes one
	// as a WaitGroup variable has.
	if waitGroupType(t) {
		if len(lit.Elts) > 0 {
			l.refuse(x.Pos(), "%s gives a %s fields, which a scenario check does not read", types.ExprString(x), types.TypeString(t, l.qualify))
			return `""`
		}
		key := l.local("group", types.Typ[types.String])
		l.ownObject(x.Pos(), key, l.cellObject(t, l.zero(t)), t)
		return read(key)
	}
	kind, ok := l.structObject(x, t)
	if !ok {
		return `""`
	}
	st := t.Underlying().(*types.Struct)
	given := l.given(lit, st)
	key := l.local("new", l.info.TypeOf(x))
	l.recordAt(x.Pos(), key, l.structOf(st, given), kind, t)
	return read(key)
}

// structObject checks that x, which makes an object of the struct type t,
// is one the model makes, and gives the kind its identity names. It
// refuses x where it is not.
func (l *lowerer) structObject(x ast.Expr, t types.Type) (string, bool) {
	if !l.held(x.Pos(), l.info.TypeOf(x), types.ExprString(x)) {
		return "", false
	}
	if !l.canAllocate(x) {
		return "", false
	}
	// An object is named by its type, and GoObjects finds the objects of a
	// type by that name. So the type has to have one name that is its own:
	// a type declared in a function can share its name with one declared
	// in another. A struct type with no name has only a spelling, which two
	// types can share and one type can have two of, so its objects are
	// made at a place no type is named by, and GoObjects does not list
	// them.
	named, ok := types.Unalias(t).(*types.Named)
	switch {
	case !ok:
	case named.TypeArgs().Len() > 0 && !l.ownInstance(named):
		l.refuse(x.Pos(), "%s makes a value of a generic type, which a scenario check does not read yet", types.ExprString(x))
		return "", false
	case l.ownPackage(named.Obj().Pkg()) && named.Obj().Parent() != named.Obj().Pkg().Scope():
		l.refuse(x.Pos(), "%s makes a value of a type declared inside a function, which a scenario check does not read yet: its name may be another type's too", types.ExprString(x))
		return "", false
	}
	// Go lets two pointers to values with no size be equal or not, and the
	// model gives every object an identity of its own. Given straight to a
	// decoder of another package that fills it, as &struct{}{} to one that
	// drops what it reads, the pointer is never compared.
	if types.SizesFor("gc", runtime.GOARCH).Sizeof(t) == 0 && !l.givenAway(x) {
		l.refuse(x.Pos(), "%s makes a value with no size, and Go does not say whether two pointers to such values are equal: a scenario check reads one only where it is given straight to a decoder or a reader of another package that fills it", types.ExprString(x))
		return "", false
	}
	// An alias names the type it stands for, and the objects are of that
	// type: a rule over GoObjects("node") holds for one made as &alias{}.
	if ok {
		return l.objectName(named), true
	}
	return structSite, true
}

// givenField is the value a struct literal gives a field. path leads to the
// field from the literal's struct, through the embedded structs that promote
// it.
type givenField struct {
	path  []*types.Var
	value string
}

// given reads the values a struct literal gives its fields, in the order
// they are written.
func (l *lowerer) given(lit *ast.CompositeLit, st *types.Struct) []givenField {
	var given []givenField
	for i, element := range lit.Elts {
		path, value, ok := l.literalPlace(st, i, element)
		if !ok {
			continue
		}
		field := path[len(path)-1]
		if l.held(value.Pos(), field.Type(), "field "+field.Name()) && !l.copies(value.Pos(), field.Type(), "the value of field "+field.Name()) {
			given = append(given, givenField{path, l.carried(value, field.Type())})
		}
	}
	return given
}

// literalPlace finds where the model keeps the element at i of a literal of
// st, and the value it is given. It refuses an element whose field it does
// not find, or whose embedded struct the model does not hold field by field:
// the value would have no place, and the field would read as zero.
func (l *lowerer) literalPlace(st *types.Struct, i int, element ast.Expr) (path []*types.Var, value ast.Expr, ok bool) {
	path, value = literalPath(l.info, st, i, element)
	if len(path) == 0 {
		l.refuse(element.Pos(), "the type check did not resolve this field")
		return nil, nil, false
	}
	for _, field := range path[:len(path)-1] {
		if !l.held(element.Pos(), field.Type(), "field "+field.Name()) {
			return nil, nil, false
		}
		// No struct held whole has a field to promote today. One that did
		// would lose the value without this.
		if k, _ := l.kindOf(field.Type()); k != record {
			l.refuse(element.Pos(), "%s is a field of the embedded %s, which a scenario check holds whole and does not read inside", path[len(path)-1].Name(), types.TypeString(field.Type(), l.qualify))
			return nil, nil, false
		}
	}
	return path, value, true
}

// structOf writes a struct object with the values given, each in the struct
// its path leads to. A field given no value holds its zero value.
func (l *lowerer) structOf(st *types.Struct, given []givenField) string {
	own := map[string]string{}
	inner := map[*types.Var][]givenField{}
	for _, g := range given {
		if len(g.path) == 1 {
			own[g.path[0].Name()] = g.value
			continue
		}
		inner[g.path[0]] = append(inner[g.path[0]], givenField{g.path[1:], g.value})
	}
	for field, values := range inner {
		own[field.Name()] = l.structOf(field.Type().Underlying().(*types.Struct), values)
	}
	return l.object(st, own)
}

// isErrno reports syscall.Errno, a number of an error the system gives,
// which the model holds as an integer though its type is a uintptr.
func isErrno(t types.Type) bool {
	return isNamed(t, "syscall", "Errno")
}

// syncPackage reports a named type of sync or sync/atomic.
func syncPackage(t types.Type) bool {
	named, ok := types.Unalias(t).(*types.Named)
	if !ok || named.Obj().Pkg() == nil {
		return false
	}
	path := named.Obj().Pkg().Path()
	return path == "sync" || path == "sync/atomic"
}
