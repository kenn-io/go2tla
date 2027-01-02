package extract

import (
	"go/ast"
	"go/constant"
	"go/types"
	"strconv"
	"strings"
)

// An opaque value is held whole: the model compares it, keys a map with
// it, copies it and keeps it in a field. A struct of another package is a
// string: "{}" for the zero value, and another text for a value a call of
// another package makes up. A time.Time is a record (see times.go).
//
// An array of booleans, integers or strings, as a uuid.UUID, is the
// sequence of its elements, so the model compares it, keys a map with it
// and copies it as Go does, and reads and stores one element, as id[0].
// A local variable whose array is sliced, as digest[:], lives in an array
// object of its own, [range |-> elements, const |-> length], the shape of the
// array a slice has, so the slice shares it: a call that fills value[:]
// writes into value. A slice of an array in a field or an element of a
// slice, as entry.ID[:], given to a call outside the package that does not
// write into it, is a copy. A slice of an array in a field given to any
// other call, as a query argument of a transaction the test fakes, shares
// the field's array, which then lives in a cell of its own, as a field
// whose address is kept does (see fieldcells.go): the callee may write
// into the slice or keep it, and the field and the slice stay one array.
// A slice of the array a pointer points to, as p[:] of a *[32]byte, shares
// the pointer's cell.

// heldArray gives the array type of t where the model holds it as the
// sequence of its elements, or nil.
func (l *lowerer) heldArray(t types.Type) *types.Array {
	if t == nil {
		return nil
	}
	a, ok := t.Underlying().(*types.Array)
	if !ok {
		return nil
	}
	if k, _ := l.kindOf(t); k != opaque {
		return nil
	}
	return a
}

// Array literals and outside calls both start with a zero-filled array.
func (l *lowerer) zeroElements(a *types.Array) []string {
	zero := l.zero(a.Elem())
	values := make([]string, a.Len())
	for i := range values {
		values[i] = zero
	}
	return values
}

func (l *lowerer) arrayZero(a *types.Array) string {
	return "<<" + strings.Join(l.zeroElements(a), ", ") + ">>"
}

// An outside call may also change the first element. The others keep their zero,
// but for a time or a duration in them, whose zero would be exact.
func (l *lowerer) arrayValues(a *types.Array) []string {
	values := l.zeroElements(a)
	zero := "<<" + strings.Join(values, ", ") + ">>"
	if len(values) == 0 {
		return []string{zero}
	}
	values[0], _ = nonzero(l.anyValues(a.Elem()), values[0])
	for i := range values[1:] {
		values[i+1] = l.unsureZero(a.Elem())
	}
	return []string{zero, "<<" + strings.Join(values, ", ") + ">>"}
}

// unsureZero is the zero value of t with each time and duration in it made up.
func (l *lowerer) unsureZero(t types.Type) string {
	k, _ := l.kindOf(t)
	switch {
	case !compares(t, computedType):
		return l.zero(t)
	case k == record:
		return l.recordValue(t.Underlying().(*types.Struct), func(f *types.Var) string { return l.unsureZero(f.Type()) })
	}
	other, _ := nonzero(l.anyValues(t), l.zero(t))
	return other
}

// opaqueLiteral reads a composite literal of an opaque type.
func (l *lowerer) opaqueLiteral(lit *ast.CompositeLit) string {
	t := l.info.TypeOf(lit)
	if !l.held(lit.Pos(), t, types.ExprString(lit)) {
		return `"{}"`
	}
	array := l.heldArray(t)
	if array == nil {
		if len(lit.Elts) > 0 {
			l.refuse(lit.Pos(), "%s gives fields to a %s, which a scenario check holds whole and does not read inside", types.ExprString(lit), types.TypeString(t, l.qualify))
		}
		return l.zero(t)
	}
	// A place the literal leaves out holds the element's zero value. The
	// elements are read in the order they are written, as Go reads them.
	values := l.zeroElements(array)
	next := 0
	for _, e := range lit.Elts {
		at := next
		if kv, ok := e.(*ast.KeyValueExpr); ok {
			key := l.info.value(kv.Key).Value
			if key == nil {
				l.refuse(e.Pos(), "a scenario check reads an array literal only with constant indexes")
				return l.arrayZero(array)
			}
			index, _ := constant.Int64Val(constant.ToInt(key))
			at, e = int(index), kv.Value
		}
		values[at] = l.carried(e, array.Elem())
		next = at + 1
	}
	return "<<" + strings.Join(values, ", ") + ">>"
}

// arrayIndex reads the index of a[i] for an array of n places, with Go's
// stop where it is not one, and gives the place in the sequence, counted
// from 1.
func (l *lowerer) arrayIndex(x *ast.IndexExpr, a *types.Array) string {
	return l.checkedIndex(x, strconv.FormatInt(a.Len(), 10)) + " + 1"
}

// arrayElement reads a[i] of an array the model holds.
func (l *lowerer) arrayElement(x *ast.IndexExpr, a *types.Array) string {
	array := l.read(x.X)
	return "(" + array + ")[" + l.arrayIndex(x, a) + "]"
}

// arrayElementPlace finds a[i] as a place to store into: the element of
// the array where it is kept, a variable, a field or an element of a
// slice.
func (l *lowerer) arrayElementPlace(x *ast.IndexExpr, a *types.Array) (place, bool) {
	p, ok := l.place(x.X)
	if !ok {
		return place{}, false
	}
	if p.mapOf != "" {
		l.refuse(x.Pos(), "a scenario check cannot assign to %s, an element of an array in a map", types.ExprString(x))
		return place{}, false
	}
	p.field += "[" + l.arrayIndex(x, a) + "]"
	p.typ = a.Elem()
	return p, true
}

// arraySlice reads a[lo:hi] of an array, or of a pointer to one. A local
// variable's array is the object it lives in, which the slice shares, and
// so are the array a pointer points to and the cell of a field given to a
// call that may write into the slice or keep it. Any other array in a
// field or an element is copied to a new array object, where the slice is
// given to a call outside the package that only reads it.
func (l *lowerer) arraySlice(x *ast.SliceExpr, a *types.Array) string {
	if key, ok := l.temps[x]; ok {
		return read(key)
	}
	// Go finds the array, with its stop on a nil pointer on the way, before
	// it checks the bounds.
	object, shared, ok := l.sharedArray(x)
	if !ok {
		return nilSlice
	}
	n := strconv.FormatInt(a.Len(), 10)
	low, high := l.sliceBounds(x, n, "")
	if shared {
		return sliceAt(object, low, high+" - "+low)
	}
	if id, ok := ast.Unparen(x.X).(*ast.Ident); ok {
		v, _ := l.info.use(id).(*types.Var)
		if !l.escapes(v) {
			l.refuse(x.Pos(), "a scenario check reads %s, a slice of the array %s, only where %s is a local variable, a parameter or a named result, and not a variable of a for loop with no post statement", types.ExprString(x), id.Name, id.Name)
			return nilSlice
		}
		p, ok := l.place(id)
		if !ok {
			return nilSlice
		}
		return sliceAt(p.object, low, high+" - "+low)
	}
	call, index := l.argumentOf(x)
	if !l.onlyRead(call, index, x) {
		if l.givenToCall(call) {
			l.refuse(x.Pos(), "a scenario check reads %s, a slice of an array in an element of a slice or an array, or in a field of a struct of another package that is not a local variable, only where it is given to a call outside the package that does not write into it, and this call may write into it or keep it, where the slice would share the array. This is a limit of the tool, not something to change in the code", types.ExprString(x))
			return nilSlice
		}
		l.refuse(x.Pos(), "a scenario check reads %s, a slice of an array in a field or an element, only where it is given to a call, and this one is kept, as in a variable or by a conversion to another slice type, where it would share the array. This is a limit of the tool, not something to change in the code", types.ExprString(x))
		return nilSlice
	}
	// A copy of the array from lo on, which nothing else holds.
	elements := "SubSeq(" + l.read(x.X) + ", " + low + " + 1, " + n + ")"
	if !l.canAllocate(x) {
		return nilSlice
	}
	key := l.arrayKey(x.Pos(), l.info.TypeOf(x), elements, high+" - "+low, n+" - "+low)
	// The operands of a call outside the package are read twice, once
	// where Go evaluates them and once where the call reads them: the
	// second read is the slice the first made.
	l.saveTemp(x, key)
	return read(key)
}

// sharedArray gives the object of an array that the slice x shares: the
// cell of the pointer x slices, or the cell of the field whose array x
// slices for a call that may write into the slice or keep it (see
// sharedSlice). It reports whether x shares one, and false where it
// refused x.
func (l *lowerer) sharedArray(x *ast.SliceExpr) (string, bool, bool) {
	if l.cellPointer(l.info.TypeOf(x.X)) {
		p := l.expr(x.X)
		l.checkCell(x.Pos(), x.X, p)
		return p, true, true
	}
	f := selectedField(l.pkg.Info, x.X)
	if f == nil || !l.inCell(f) {
		return "", false, true
	}
	if call, index := l.argumentOf(x); l.sharedSlice(x, call, index) == nil {
		return "", false, true
	}
	p, ok := l.place(x.X)
	if !ok {
		return "", false, false
	}
	if p.base == "" || p.index != "" || p.field != l.cellField(f.Type()) {
		l.refuse(x.Pos(), "a scenario check reads %s, a slice of an array in a field given to a call that may write into it or keep it, only where the struct is in an object of its own, as a local variable, a parameter, a field of an object or what a pointer points to. This one is in an element of a slice or an array, or in a variable of a for loop with no post statement or a parameter of a deferred function literal. This is a limit of the tool, not something to change in the code", types.ExprString(x))
		return "", false, false
	}
	return p.object, true, true
}

// sharedSlice gives the field whose array x slices where x is given, at
// index, to a call that may write into the slice or keep it: any call but
// one that only reads it (see onlyRead). Such a field lives in a cell,
// which the slice shares.
func (l *lowerer) sharedSlice(x *ast.SliceExpr, call *ast.CallExpr, index int) *types.Var {
	f := selectedField(l.pkg.Info, x.X)
	if f == nil || l.heldArray(f.Type()) == nil || !l.givenToCall(call) || l.onlyRead(call, index, x) {
		return nil
	}
	return f
}

// givenToCall reports a call that gives its argument to a function, a
// method or a built-in: a conversion, as []byte(a.ID[:]), keeps the slice
// where it is written.
func (l *lowerer) givenToCall(call *ast.CallExpr) bool {
	return call != nil && !l.info.value(call.Fun).IsType()
}

// onlyRead reports a slice expression whose elements are only read where
// it is used, as the argument of call at index: one given to a function of
// another package, not a method of an interface, that does not write into
// it and that no stub stands in for, appended with ..., or converted.
func (l *lowerer) onlyRead(call *ast.CallExpr, index int, x *ast.SliceExpr) bool {
	if call == nil {
		return false
	}
	// append(s, a.ID[:]...) and string(a.ID[:]) copy the elements. A
	// conversion to another slice type shares them.
	if tv := l.info.value(call.Fun); tv.IsType() {
		return isText(tv.Type)
	}
	if id, ok := ast.Unparen(call.Fun).(*ast.Ident); ok && id.Name == "append" && index == 1 && call.Ellipsis.IsValid() {
		_, builtin := l.info.use(id).(*types.Builtin)
		return builtin
	}
	if call.Ellipsis.IsValid() {
		return false
	}
	fn := l.outsideCallee(call)
	if fn == nil {
		return false
	}
	// A function the call runs, as slices.ContainsFunc runs, may write
	// into the array between the reads.
	for _, arg := range call.Args {
		if _, ok := l.info.TypeOf(arg).Underlying().(*types.Signature); ok {
			return false
		}
	}
	return l.writes(fn, x, index) == "" && !ruleFor(writerKey(fn)).fillsInto(fn, l.info.TypeOf(x), index)
}

// isText reports a string type.
func isText(t types.Type) bool {
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Info()&types.IsString != 0
}

// arrayIndexed reports an expression that indexes an array on the way to
// its place, as a[i] or a[i].n.
func (l *lowerer) arrayIndexed(e ast.Expr) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		if x, ok := n.(*ast.IndexExpr); ok && l.heldArray(l.info.TypeOf(x.X)) != nil {
			found = true
		}
		return !found
	})
	return found
}

// argumentOf finds the call of the function being read that is given e as
// an argument, and its index, or nil.
func (l *lowerer) argumentOf(e ast.Expr) (*ast.CallExpr, int) {
	if l.f == nil || l.f.node == nil {
		return nil, -1
	}
	var call *ast.CallExpr
	index := -1
	ast.Inspect(l.f.node, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok && call == nil {
			for i, arg := range c.Args {
				if ast.Unparen(arg) == e {
					call, index = c, i
				}
			}
		}
		return call == nil
	})
	return call, index
}

// outsideCallee returns the function for which the outside policy can
// judge a slice or pointer argument. An interface may call a local method.
func (l *lowerer) outsideCallee(call *ast.CallExpr) *types.Func {
	fn := l.functionOf(call.Fun)
	if fn == nil || fn.Pkg() == nil || fn.Pkg() == l.pkg.Pkg || l.stubFor(fn) != nil {
		return nil
	}
	if recv := fn.Signature().Recv(); recv != nil && types.IsInterface(recv.Type()) {
		return nil
	}
	return fn
}

// givenAway reports an expression given straight to a function or a
// method of a type of another package that fills it, as a decoder does,
// where nothing compares it.
func (l *lowerer) givenAway(e ast.Expr) bool {
	call, index := l.argumentOf(e)
	if call == nil {
		return false
	}
	fn := l.outsideCallee(call)
	if fn == nil {
		return false
	}
	// A writer that fills what it is given only writes through it; any
	// other call, as errors.Is or fmt's %p, may tell two pointers apart.
	return ruleFor(writerKey(fn)).fillsInto(fn, l.info.TypeOf(e), index)
}
