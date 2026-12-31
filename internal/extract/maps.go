package extract

import (
	"go/ast"
	"go/types"
	"slices"
	"strconv"
	"strings"

	"go.kenn.io/go2tla/internal/tla"
)

// A map is the identity of a map object, or "" for nil. The object is a
// function from the keys the map holds to their values, so two values that
// share a map see each other's writes. Beside the heap each map has the
// marks of the range loops that an entry was created under: see ranges.go.

// mapOf returns the map type of an expression, or nil.
func (l *lowerer) mapOf(e ast.Expr) *types.Map {
	m, _ := l.underlying(e).(*types.Map)
	return m
}

// mapHolds says whether the map m, of type t, holds the key k. No map holds an
// integer past 32 bits, since a store under one ends the check, and the checker
// cannot compare one with the keys there are.
func (l *lowerer) mapHolds(t *types.Map, m, k string) string {
	if l.wideKey(t) {
		return "(GoIntHeld(" + k + ") /\\ " + holdsKey(m, k) + ")"
	}
	return holdsKey(m, k)
}

func holdsKey(m, k string) string {
	return "(" + m + ` # "" /\ ` + k + " \\in DOMAIN s.h[" + m + "])"
}

func (l *lowerer) wideKey(t *types.Map) bool {
	k, _ := l.kindOf(t.Key())
	return k == integer && l.wides()
}

// lookupKey is mapKey for a use that only asks whether the map holds the key.
func (l *lowerer) lookupKey(e ast.Expr, t *types.Map) string {
	if l.wideKey(t) {
		return l.numericAs(e, t.Key())
	}
	return l.mapKey(e, t.Key())
}

// mapRead reads m[k]. A nil map, and a key the map does not hold, give the
// zero value.
func (l *lowerer) mapRead(t *types.Map, m, k, zero string) string {
	return "(IF " + l.mapHolds(t, m, k) + " THEN s.h[" + m + "][" + k + "] ELSE " + zero + ")"
}

// mapStore gives the clauses that put v under k in the map m. A key the
// map did not hold is an entry created, which every loop that ranges over
// a map is told of: each has a mark on the map from then on, until it starts
// again.
func mapStore(m, k, v string) []string {
	return []string{
		"!.h[" + m + "] = (" + k + " :> " + v + ") @@ @",
		"!.w[" + m + "] = IF " + k + " \\in DOMAIN s.h[" + m + "] THEN @ ELSE GoRanges",
	}
}

// index reads m[k] as a value.
func (l *lowerer) index(x *ast.IndexExpr, m *types.Map) string {
	if !l.held(x.Pos(), m.Elem(), types.ExprString(x)) {
		return "FALSE"
	}
	m0, k := l.expr(x.X), l.lookupKey(x.Index, m)
	l.knownEntry(x.Pos(), m, m0, k)
	return l.mapRead(m, m0, k, l.zero(m.Elem()))
}

// Evaluate entries in Go order. Each later entry overrides the map
// built so far, so write the nested TLA+ overrides in reverse order.
type mapPair struct{ key, value string }

func mapLiteral(entries []mapPair) string {
	if len(entries) == 0 {
		return "<<>>"
	}
	size := len("<<>>")
	for _, e := range entries {
		size += len("(( :> ) @@ )") + len(e.key) + len(e.value)
	}
	var out strings.Builder
	out.Grow(size)
	for _, e := range slices.Backward(entries) {
		out.WriteString("((")
		out.WriteString(e.key)
		out.WriteString(" :> ")
		out.WriteString(e.value)
		out.WriteString(") @@ ")
	}
	out.WriteString("<<>>")
	for range entries {
		out.WriteByte(')')
	}
	return out.String()
}

// makeMap reads make(map[K]V) and a map literal: it takes the next object
// from the pool of this place in the source, as the making of a struct
// does, and returns its identity.
func (l *lowerer) makeMap(e ast.Expr, lit *ast.CompositeLit) string {
	t := l.info.TypeOf(e)
	if !l.held(e.Pos(), t, types.ExprString(e)) {
		return `""`
	}
	if !l.canAllocate(e) {
		return `""`
	}
	m := t.Underlying().(*types.Map)
	var entries []mapPair
	open := false
	if lit != nil {
		entries = make([]mapPair, 0, len(lit.Elts))
		for _, element := range lit.Elts {
			pair, ok := element.(*ast.KeyValueExpr)
			if !ok {
				l.refuse(element.Pos(), "the type check did not resolve this entry")
				continue
			}
			k := l.mapKey(pair.Key, m.Key())
			open = open || l.info.value(pair.Key).Value == nil
			entries = append(entries, mapPair{k, l.carried(pair.Value, m.Elem())})
		}
	}
	// Two entries with one key are a compile error where both keys are
	// constants. Where they are not, Go does not say which entry is put in
	// the map last, so the map may keep either value. The model keeps
	// neither: it cannot follow.
	if open && len(entries) > 1 {
		keys := make([]string, len(entries))
		for i, pair := range entries {
			keys[i] = pair.key
		}
		l.halts(e.Pos(), "Cardinality({"+strings.Join(keys, ", ")+"}) < "+strconv.Itoa(len(keys)), "two entries of this map literal have one key, and Go does not say which value the map keeps,")
	}
	key := l.local("new", t)
	l.objectAt(e.Pos(), key, mapLiteral(entries), mapSite, m)
	return read(key)
}

// mapSite is the name of a place that makes maps, in an object's identity.
// It is no type's name, so GoObjects does not take it.
const mapSite = "map"

// builtin reads a call of a built-in function that gives a value without
// modifying its arguments.
func (l *lowerer) builtin(call *ast.CallExpr, b *types.Builtin) (string, bool) {
	switch {
	case b.Name() == "len" && len(call.Args) == 1:
		arg := call.Args[0]
		switch t := l.underlying(arg).(type) {
		case *types.Map:
			m := l.expr(arg)
			return "(IF " + m + ` = "" THEN 0 ELSE Cardinality(DOMAIN s.h[` + m + "]))", true
		case *types.Slice:
			return l.read(arg) + ".n", true
		case *types.Basic:
			if t.Info()&types.IsString != 0 {
				return "GoLen(" + l.expr(arg) + ")", true
			}
		}
	case (b.Name() == "min" || b.Name() == "max") && len(call.Args) > 0 && isInteger(l.info.TypeOf(call)):
		return l.minMax(call, b.Name() == "min"), true
	case b.Name() == "new" && len(call.Args) == 1:
		return l.newPointer(call)
	case b.Name() == "make":
		switch t := l.underlying(call).(type) {
		case *types.Slice:
			return l.made(call, t), true
		case *types.Chan:
			return l.makeChan(call), true
		case *types.Map:
			// A size is a hint. Read it for its side effects.
			for _, size := range call.Args[1:] {
				l.expr(size)
			}
			return l.makeMap(call, nil), true
		}
	}
	return "", false
}

// inlineBuiltin reports a built-in function that only reads or makes something
// new, which is read as a value and is no call in the order of a statement.
func inlineBuiltin(name string) bool {
	switch name {
	case "len", "cap", "make", "new", "min", "max":
		return true
	}
	return false
}

// changes lowers a call of a built-in function that changes what it is
// given: append, copy, close, delete and clear. It reports whether the
// call was one.
func (l *lowerer) changes(call *ast.CallExpr, b *types.Builtin) bool {
	if len(call.Args) == 0 {
		return false
	}
	if b.Name() == "close" && len(call.Args) == 1 {
		l.closeChannel(call)
		return true
	}
	if b.Name() == "append" {
		return l.appended(call)
	}
	if b.Name() == "copy" {
		return l.copied(call)
	}
	t := l.underlying(call.Args[0])
	if st, ok := t.(*types.Slice); ok && b.Name() == "clear" {
		return l.cleared(call, st)
	}
	mt, _ := t.(*types.Map)
	if mt == nil {
		return false
	}
	m := l.expr(call.Args[0])
	var change string
	switch {
	case b.Name() == "delete" && len(call.Args) == 2:
		k := l.mapKey(call.Args[1], mt.Key())
		change = "[k \\in DOMAIN @ \\ {" + k + "} |-> @[k]]"
	case b.Name() == "clear" && len(call.Args) == 1:
		change = "<<>>"
	default:
		return false
	}
	// Neither does anything to a nil map.
	next := l.next()
	l.emit(call.Pos(), tla.If(m+` = ""`, tla.Transition(next), tla.Transition(next, "!.h["+m+"] = "+change)))
	return true
}

// entry finds the place m[k] names, for a store. Go stops a program that
// writes to a nil map, which the store's own check says.
func (l *lowerer) entry(x *ast.IndexExpr, mt *types.Map) (place, bool) {
	if !l.held(x.Pos(), mt.Elem(), types.ExprString(x)) {
		return place{}, false
	}
	m := l.expr(x.X)
	k := l.mapKey(x.Index, mt.Key())
	l.panics(x.Pos(), m+` = ""`, "panic: assignment to entry in nil map")
	return place{typ: mt.Elem(), mapOf: m, key: k, zero: l.zero(mt.Elem()), keyType: mt.Key()}, true
}

func isString(t types.Type) bool {
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Info()&types.IsString != 0
}

// mapKey reads a key of a map of the key type t. A handle whose identity
// the check does not know, also in a field of a struct key, keys an entry
// Go may hold under another handle or not, so the check ends there.
func (l *lowerer) mapKey(e ast.Expr, t types.Type) string {
	k := l.value(e, t)
	if unknown := l.unknownHandle(t, k); unknown != "" {
		l.halts(e.Pos(), unknown, types.ExprString(e)+" keys a map with a value another package gave whose identity the check does not know, as a method's result: key it by one a function of its package made, as a constructor, or give the call a stub,")
	}
	return k
}

// anonymousStruct reports a pointer to a struct type with no name, as
// new(struct{ N int }) makes, which &struct{...}{} makes too.
func anonymousStruct(t types.Type) bool {
	p, ok := types.Unalias(t).(*types.Pointer)
	if !ok {
		return false
	}
	if _, named := types.Unalias(p.Elem()).(*types.Named); named {
		return false
	}
	_, ok = p.Elem().Underlying().(*types.Struct)
	return ok
}
