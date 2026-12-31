package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"strconv"
	"strings"

	"go.kenn.io/go2tla/internal/tla"
)

// A slice is a record of the identity of its array, where in the array it
// starts and its length, and nil is the one with no array:
// [a |-> "", o |-> 0, n |-> 0]. A slice is the n elements of its array
// after the first o, and its capacity is the array's less o: s[lo:hi] is
// the same array with o + lo and hi - lo.
//
// An array is an object in the heap: [range |-> the elements, const |-> the
// capacity]. Two slices that share an array see each other's appends, as
// they do in Go. make and a literal fix the capacity. Go does not say how
// much room append leaves when it moves a slice to a new array, so such an
// array has const = -1, the capacity is open, and range holds as many elements as
// the array is known to have room for.

// nilSlice is the nil slice.
var nilSlice = sliceAt(`""`, "0", "0")

// arraySite is the name of a place that makes arrays, in an object's
// identity. No Go type can have it as its name, so GoObjects does not take
// it: "array" could be a struct's.
const arraySite = "[]array"

// sliceOf returns the slice type of an expression, or nil.
func (l *lowerer) sliceOf(e ast.Expr) *types.Slice {
	s, _ := l.underlying(e).(*types.Slice)
	return s
}

// checkedIndex reads a zero-based index. Go checks constant array
// indices at compile time. A slice or string has a runtime length.
func (l *lowerer) checkedIndex(x *ast.IndexExpr, n string) string {
	i := l.value(x.Index, types.Typ[types.Int])
	_, array := l.underlying(x.X).(*types.Array)
	if array && l.info.value(x.Index).Value != nil {
		return i
	}
	const out = `"panic: runtime error: index out of range [" \o ToString(`
	l.stops(x.Pos(), i+" < 0", out+i+`) \o "]"`)
	if array {
		l.stops(x.Pos(), i+" >= "+n, out+i+`) \o "] with length `+n+`"`)
	} else {
		l.stops(x.Pos(), i+" >= "+n, out+i+`) \o "] with length " \o ToString(`+n+")")
	}
	return i
}

// elementPlace reads s and i in Go order and checks the index against
// the slice's length. Reads, stores and &s[i] all use this place.
func (l *lowerer) elementPlace(x *ast.IndexExpr, st *types.Slice) (place, bool) {
	if !l.held(x.Pos(), st.Elem(), types.ExprString(x)) {
		return place{}, false
	}
	s := l.read(x.X)
	i := l.checkedIndex(x, s+".n")
	p := elementAt(s, i)
	p.typ = st.Elem()
	return p, true
}

// indexInArray translates a zero-based slice index to a zero-based array
// index. Only the access to the TLA+ sequence counts from one.
func indexInArray(s, i string) string { return s + ".o + " + i }

func elementField(index string) string { return "." + ArrayElements + "[" + index + " + 1]" }

// elementAt gives the place of s[i] for an index in range.
func elementAt(s, i string) place {
	return place{object: s + ".a", index: indexInArray(s, i)}
}

// elementsOf is the sequence of the elements of slice s.
func elementsOf(s string) string {
	return "(IF " + s + `.a = "" THEN <<>> ELSE SubSeq(s.h[` + s + ".a]." + ArrayElements + ", " + s + ".o + 1, " + indexInArray(s, s+".n") + "))"
}

// fillElements writes value into just the elements of s. The sequence
// index k counts from one, so the first offset elements stay as they are.
func fillElements(s, value string) string {
	path := ".h[" + s + ".a]." + ArrayElements
	end := indexInArray(s, s+".n")
	return "!" + path + " = [k \\in DOMAIN s" + path + " |-> IF " + s + ".o < k /\\ k <= " + end + " THEN " + value + " ELSE s" + path + "[k]]"
}

// sliceAt builds a slice of length n starting at offset in array a.
func sliceAt(a, offset, n string) string {
	return "[a |-> " + a + ", o |-> " + offset + ", n |-> " + n + "]"
}

func arrayObject(elements, capacity string) string {
	return "[" + ArrayElements + " |-> " + elements + ", " + ArrayLength + " |-> " + capacity + "]"
}

// array takes the next array from the pool of this place in the source,
// with the elements and the capacity given, and returns the slice of its
// first n elements.
func (l *lowerer) array(e ast.Expr, elements, n, capacity string) string {
	if !l.canAllocate(e) {
		return nilSlice
	}
	return l.arrayAt(e.Pos(), l.info.TypeOf(e), elements, n, capacity)
}

// arrayAt makes an array at pos for a slice of type t, as array does.
func (l *lowerer) arrayAt(pos token.Pos, t types.Type, elements, n, capacity string) string {
	return read(l.arrayKey(pos, t, elements, n, capacity))
}

// arrayKey makes an array at pos as arrayAt does, and gives the slot that
// holds the slice.
func (l *lowerer) arrayKey(pos token.Pos, t types.Type, elements, n, capacity string) string {
	key := l.local("new", t)
	l.makeObject(pos, key, allocation{kind: arraySite, holds: t.Underlying().(*types.Slice).Elem(), object: arrayObject(elements, capacity), result: sliceAt("new", "0", n)})
	return key
}

// literal reads a slice as it is written: its length and its capacity are
// the number of its elements.
func (l *lowerer) literal(lit *ast.CompositeLit, st *types.Slice) string {
	if !l.held(lit.Pos(), l.info.TypeOf(lit), types.ExprString(lit)) {
		return nilSlice
	}
	var elements []string
	for _, element := range lit.Elts {
		if _, keyed := element.(*ast.KeyValueExpr); keyed {
			l.refuse(element.Pos(), "a scenario check does not read a slice written with an index before an element yet")
			return nilSlice
		}
		elements = append(elements, l.carried(element, st.Elem()))
	}
	n := strconv.Itoa(len(elements))
	return l.array(lit, "<<"+strings.Join(elements, ", ")+">>", n, n)
}

// made reads make([]T, n) and make([]T, n, c): a new array of c zeros, and
// the slice of its first n. Go stops the program when n is below zero, and
// when c is below n.
func (l *lowerer) made(call *ast.CallExpr, st *types.Slice) string {
	if !l.held(call.Pos(), l.info.TypeOf(call), types.ExprString(call)) || len(call.Args) < 2 {
		return nilSlice
	}
	n := l.value(call.Args[1], types.Typ[types.Int])
	capacity := n
	if len(call.Args) > 2 {
		capacity = l.value(call.Args[2], types.Typ[types.Int])
	}
	l.panics(call.Pos(), n+" < 0", "panic: runtime error: makeslice: len out of range")
	l.panics(call.Pos(), capacity+" < "+n, "panic: runtime error: makeslice: cap out of range")
	return l.array(call, "[i \\in 1.."+capacity+" |-> "+l.zero(st.Elem())+"]", n, capacity)
}

// appended reads append(s, v...). With room in the array of s the values
// are written into it, where another slice of that array sees them, and the
// result is a longer slice of the same array. With none, the elements move
// to a new array, whose capacity Go does not say.
//
// An array whose capacity is open has room, or it has none: both are
// taken. Where it has none, how much it had is one of the numbers that are
// still possible, and each is taken, so that a later append to the old
// array is held to what this one found.
func (l *lowerer) appended(call *ast.CallExpr) bool {
	st := l.sliceOf(call)
	if st == nil || !l.held(call.Pos(), l.info.TypeOf(call), types.ExprString(call)) {
		return false
	}
	if len(l.guards) > 0 {
		l.refuse(call.Pos(), "%s is on the right of && or || where a scenario check does not read it yet. This is a limit of the tool, not something to change in the code", types.ExprString(call))
		return true
	}
	from := l.expr(call.Args[0])
	add := "<<>>"
	switch {
	case call.Ellipsis.IsValid() && len(call.Args) == 2 && l.sliceOf(call.Args[1]) != nil:
		// Each element is copied into the array.
		if l.copies(call.Args[1].Pos(), st.Elem(), "the elements of "+types.ExprString(call.Args[1])) {
			return true
		}
		other := l.expr(call.Args[1])
		add = elementsOf(other)
	case call.Ellipsis.IsValid() && len(call.Args) == 2 && isString(l.info.TypeOf(call.Args[1])):
		// Go allows append(b, s...) of a string to a []byte, and appends
		// its bytes.
		add, _ = l.bytesOf(call.Args[1])
	case call.Ellipsis.IsValid():
		l.refuse(call.Pos(), "a scenario check does not read %s yet: it appends something that is not a slice", types.ExprString(call))
		return true
	default:
		var values []string
		for _, arg := range call.Args[1:] {
			values = append(values, l.carried(arg, st.Elem()))
		}
		add = "<<" + strings.Join(values, ", ") + ">>"
	}
	pool := l.pool(call.Pos(), arraySite, st.Elem())
	key := l.local("appended", l.info.TypeOf(call))
	next := l.next()
	// The pool runs out only for an append that moves: one with nothing
	// to add, or with room, makes nothing.
	move := pool.put(arrayObject("SubSeq(elements, from.o + 1, end) \\o add", "-1"), "heap")
	// The slice's elements are the n after the first o of its array, and
	// its room is the array's capacity less o.
	l.emit(call.Pos(), "LET from == "+from+" add == "+add+" more == Len(add) end == from.o + from.n\n"+
		`        arr == IF from.a = "" THEN `+arrayObject("<<>>", "0")+" ELSE s.h[from.a]\n"+
		"        elements == arr."+ArrayElements+" size == arr."+ArrayLength+"\n"+
		"        room == (IF size = -1 THEN Len(elements) ELSE size) - from.o\n"+
		"        stay == [s EXCEPT !.h[from.a]."+ArrayElements+" = SubSeq(elements, 1, end) \\o add \\o SubSeq(elements, end + more + 1, Len(elements)), "+write(key)+" = "+sliceAt("from.a", "from.o", "from.n + more")+", !.pc = "+next+"]\n"+
		"        new == "+pool.next+"\n"+
		"        move(heap) == [s EXCEPT "+move+", "+write(key)+" = "+sliceAt("new", "0", "from.n + more")+", !.pc = "+next+"]\n"+
		"    IN IF more = 0 THEN "+tla.Transition(next, write(key)+" = from")+"\n"+
		"       ELSE IF from.n + more <= room THEN {stay}\n"+
		`       ELSE IF from.a = "" \/ size # -1 THEN (IF `+pool.full+" THEN "+pool.halt+" ELSE {move(s.h)})\n"+
		"       ELSE {stay} \\cup (IF "+pool.full+" THEN "+pool.halt+" ELSE {move([s.h EXCEPT ![from.a]."+ArrayLength+" = had]) : had \\in Len(elements)..(end + more - 1)})")
	l.setResults(call, key)
	return true
}

// sliced reads the operand before the bounds, including the nil
// check for a pointer to an array.
func (l *lowerer) sliced(x *ast.SliceExpr) string {
	t := l.info.TypeOf(x.X)
	a, _ := t.Underlying().(*types.Array)
	if a != nil {
		if !l.held(x.Pos(), t, types.ExprString(x)) {
			return nilSlice
		}
	} else if l.cellPointer(t) {
		a = l.heldArray(t.Underlying().(*types.Pointer).Elem())
	} else if isString(t) && !x.Slice3 {
		return l.textSlice(x)
	}
	if _, ok := t.Underlying().(*types.Slice); a == nil && !ok {
		l.refuse(x.Pos(), "a scenario check reads s[a:b] only of a slice, and %s is of a %s", types.ExprString(x), types.TypeString(t, l.qualify))
		return nilSlice
	}
	if x.Slice3 {
		l.refuse(x.Pos(), "a scenario check does not read a slice with a capacity, as %s, yet. This is a limit of the tool, not something to change in the code", types.ExprString(x))
		return nilSlice
	}
	if !l.held(x.Pos(), l.info.TypeOf(x), types.ExprString(x)) {
		return nilSlice
	}
	if a != nil {
		return l.arraySlice(x, a)
	}
	s := l.read(x.X)
	low, high := l.sliceBounds(x, s+".n", s)
	return sliceAt(s+".a", indexInArray(s, low), high+" - "+low)
}

// sliceBounds evaluates lo before hi, then checks hi before lo. Only
// a slice has a capacity distinct from its length. For arrays the Go
// compiler has already checked any pair of constant bounds.
func (l *lowerer) sliceBounds(x *ast.SliceExpr, length, slice string) (low, high string) {
	low, high = "0", length
	if x.Low != nil {
		low = l.value(x.Low, types.Typ[types.Int])
	}
	if x.High != nil {
		high = l.value(x.High, types.Typ[types.Int])
	}
	array := slice == "" && !isString(l.info.TypeOf(x.X))
	dynamicHigh := x.High != nil && (!array || l.info.value(x.High).Value == nil)
	const out = `"panic: runtime error: slice bounds out of range [`
	if dynamicHigh {
		limit := length
		if slice != "" {
			limit = l.sliceCapacity(x, slice, high)
		}
		l.stops(x.Pos(), high+" < 0", out+`:" \o ToString(`+high+`) \o "]"`)
		switch {
		case array:
			l.stops(x.Pos(), high+" > "+limit, out+`:" \o ToString(`+high+`) \o "] with length `+limit+`"`)
		case slice != "":
			l.stops(x.Pos(), high+" > "+limit, out+`:" \o ToString(`+high+`) \o "] with capacity " \o ToString(`+limit+")")
		default:
			l.stops(x.Pos(), high+" > "+limit, out+`:" \o ToString(`+high+`) \o "] with length " \o ToString(`+limit+")")
		}
	}
	if x.Low != nil && (!array || dynamicHigh || l.info.value(x.Low).Value == nil) {
		l.stops(x.Pos(), low+" < 0", out+`" \o ToString(`+low+`) \o ":]"`)
		l.stops(x.Pos(), low+" > "+high, out+`" \o ToString(`+low+`) \o ":" \o ToString(`+high+`) \o "]"`)
	}
	return low, high
}

func (l *lowerer) sliceCapacity(x *ast.SliceExpr, s, high string) string {
	array := "s.h[" + s + ".a]."
	size, length := array+ArrayLength, "Len("+array+ArrayElements+")"
	known := "(IF " + s + `.a = "" THEN 0 ELSE IF ` + size + " = -1 THEN " + length + " ELSE " + size + ") - " + s + ".o"
	// The model holds the elements an array is known to have. Where an
	// append moved a slice, the array it left may have more room than
	// that, open or found by a later append, and Go does not say what
	// the elements past them are. Past its capacity Go stops.
	open := s + `.a # "" /\ ` + high + " > " + length + " - " + s + ".o /\\ (" + size + " = -1 \\/ " + high + " <= " + size + " - " + s + ".o)"
	l.halts(x.Pos(), open, types.ExprString(x)+" reaches past the elements of a slice that an append moved, and Go does not say how much room it left")
	return known
}
