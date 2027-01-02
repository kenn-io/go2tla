package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"strconv"
)

// A pointer to a boolean, an integer, a string or a value held whole, as
// *bool or *uuid.UUID, or to a typed atomic of one, as *atomic.Bool, is a
// cell: nil, or an object [var |-> value], or [range |-> value, const |-> length]
// for an array, which a slice of it shares (see opaque.go). It is
// made by new(T), new(value), or &x of a local, which then lives in that
// object as a variable a goroutine captures does. *p reads and writes the
// object's value, and stops the program where p is nil.

// The fields of the objects the model makes for itself are Go keywords, which no
// field of a Go struct can be called. So a struct with fields v, e and c is never
// taken for one of them.
const (
	// CellValue is the field of a cell that holds its value.
	CellValue = "var"
	// ArrayElements and ArrayLength are the fields of an array: its elements, and
	// its capacity, or -1 where Go does not fix one.
	ArrayElements = "range"
	ArrayLength   = "const"
)

// A cell stores a single value, including the value inside a typed atomic.
func (k kind) cell() bool {
	switch k {
	case boolean, integer, duration, text, opaque, sequence, mapping, boxed, pointer, atomicKind:
		return true
	}
	return false
}

// cellPointer reports a pointer to a cell.
func (l *lowerer) cellPointer(t types.Type) bool {
	elem := derefType(t)
	if elem == nil || l.handle(t) {
		return false
	}
	k, _ := l.kindOf(elem)
	return k.cell()
}

// cellField is the field of a cell's object that holds its value: that
// of the elements for an array, whose object is an array a slice can share.
func (l *lowerer) cellField(t types.Type) string {
	if l.heldArray(t) != nil {
		return `["` + ArrayElements + `"]`
	}
	return `["` + CellValue + `"]`
}

// cellObject is the object of a new cell of type t that holds value.
func (l *lowerer) cellObject(t types.Type, value string) string {
	if a := l.heldArray(t); a != nil {
		return arrayObject(value, strconv.FormatInt(a.Len(), 10))
	}
	return "[" + CellValue + " |-> " + value + "]"
}

// cellPlace gives the place of the value a cell holds.
func (l *lowerer) cellPlace(object string, elem types.Type) place {
	return place{typ: elem, object: object, field: l.cellField(elem)}
}

// deref resolves both reads and writes through *p. A record is the
// object itself. A cell holds a value in one field of the object.
func (l *lowerer) deref(star *ast.StarExpr, e ast.Expr, unsupported string) (place, bool) {
	if p, ok := l.aliasOf(star.X); ok {
		return p, true
	}
	t := l.info.TypeOf(star.X)
	elem := derefType(t)
	k, _ := l.kindOf(elem)
	if k.cell() {
		return l.readCell(star.Pos(), star.X), true
	}
	if k == record && !l.handle(t) {
		if pk, _ := l.kindOf(t); pk == pointer {
			if why := l.fieldIssue(elem, forCopy); why != "" {
				l.refuse(star.Pos(), "%s copies a struct the check cannot copy as a whole: %s", types.ExprString(star), why)
				return place{}, false
			}
			p := l.expr(star.X)
			l.checkNil(star.Pos(), p)
			return l.recordPlace(p, elem), true
		}
	}
	l.refuse(e.Pos(), unsupported, types.ExprString(e))
	return place{}, false
}

// An external call may have supplied a pointer with no object in the model.
func (l *lowerer) checkCell(pos token.Pos, x ast.Expr, p string) {
	l.checkNil(pos, p)
	l.halts(pos, p+` \notin DOMAIN s.h`, types.ExprString(x)+" points to a value a call of another package made, which the check does not hold,")
}

func (l *lowerer) readCell(pos token.Pos, x ast.Expr) place {
	if p, ok := l.aliasOf(x); ok {
		return p
	}
	p := l.expr(x)
	l.checkCell(pos, x, p)
	return l.cellPlace(p, derefType(l.info.TypeOf(x)))
}

// newPointer implements both new(T) and new(value).
func (l *lowerer) newPointer(call *ast.CallExpr) (string, bool) {
	t := l.info.TypeOf(call)
	cell := l.cellPointer(t)
	elem := derefType(t)
	var name string
	if !cell {
		if !l.recordPointer(t) && !anonymousStruct(t) {
			return "", false
		}
		var ok bool
		name, ok = l.structObject(call, elem)
		if !ok {
			return `""`, true
		}
	}
	value := l.zero(elem)
	if !l.info.value(call.Args[0]).IsType() {
		value = l.carried(call.Args[0], elem)
	}
	key := l.local("new", t)
	if cell {
		l.ownObject(call.Pos(), key, l.cellObject(elem, value), elem)
	} else {
		l.recordAt(call.Pos(), key, value, name, elem)
	}
	return read(key), true
}
