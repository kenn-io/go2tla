package extract

import (
	"go/ast"
	"go/types"
	"slices"
)

// mapEntry reads a map entry or a field of it. A nil map and a missing
// key both give the zero value of the part the rule reads.
func (t *translator) mapEntry(x *ast.IndexExpr, path string, typ types.Type) string {
	// A rule cannot end the check where a key is a handle whose identity
	// the check does not know, so it does not look one up (see handles.go).
	if kt := t.info.TypeOf(x.Index); kt != nil && t.model.unknownHandle(kt, "k") != "" {
		t.refuse(x.Pos(), "a rule does not look up %s: its key holds a %s, a pointer of another package whose identity the check may not know; keep what the rule needs in a field of its own, or compare the handle with nil", types.ExprString(x), types.TypeString(kt, func(p *types.Package) string { return p.Name() }))
		return "FALSE"
	}
	table, key, held := t.expr(x.X), "", ""
	if t.wide(x.Index) {
		// No map has a key past 32 bits: the code that stores one ends the
		// check. The checker cannot compare one with the keys there are.
		key = t.expr(x.Index)
		held = "GoIntHeld(" + key + ") /\\ "
	} else {
		key = t.compared(x.Index)
	}
	zero := t.model.zero(typ)
	if m, ok := t.info.TypeOf(x.X).Underlying().(*types.Map); ok && compares(typ, computedType) && t.model.p != nil && holdsMap(t.model.p.madeMaps, m) {
		// As knownEntry has it for the code.
		zero = `Assert(FALSE, "` + UnknownEntry + `")`
	}
	return "(IF " + table + ` # "" /\ ` + held + key + " \\in DOMAIN goHeap[" + table + "] THEN goHeap[" + table + "][" + key + "]" + path + " ELSE " + zero + ")"
}

// read follows explicit and promoted fields as a single path. Only
// the final record needs its fields gathered from separate cells.
func (t *translator) read(x *ast.SelectorExpr, atomic bool) string {
	chain := []*ast.SelectorExpr{x}
	base := ast.Unparen(x.X)
	for {
		inner, ok := base.(*ast.SelectorExpr)
		if !ok {
			break
		}
		sel := t.info.Selections[inner]
		if sel == nil || sel.Kind() != types.FieldVal {
			break
		}
		chain = append(chain, inner)
		base = ast.Unparen(inner.X)
	}
	if sel := t.info.Selections[x]; sel == nil || sel.Kind() != types.FieldVal {
		t.refuse(x.Pos(), "a rule does not read %s: it reads fields", types.ExprString(x))
		return "FALSE"
	}

	p, root, entry, ok := t.placeOf(x, chain, base, atomic)
	if t.marks != nil {
		t.marks.watcher.found = nil
		if ok && entry == nil {
			t.marks.watcher.found = &p
		}
	}
	switch {
	case !ok:
		return "FALSE"
	case entry != nil:
		return t.mapEntry(entry, p.field, p.typ)
	}
	return p.value(root, "goHeap")
}

// placeOf finds the place a chain of selectors reads, from base on. root is
// where the place starts if it is in no object, and entry the map entry it is
// in, or nil.
func (t *translator) placeOf(x *ast.SelectorExpr, chain []*ast.SelectorExpr, base ast.Expr, atomic bool) (place, string, *ast.IndexExpr, bool) {
	// Keep m[k].A.B inside the lookup so a missing key needs only B's
	// zero value. A pointer on the way must be followed outside the lookup.
	var root string
	p := place{typ: t.info.TypeOf(base)}
	entry, _ := base.(*ast.IndexExpr)
	if entry != nil {
		if m, ok := t.info.TypeOf(entry.X).Underlying().(*types.Map); !ok || !simple(m.Key()) || !structValue(m.Elem()) {
			entry = nil
		}
	}
	if entry == nil {
		root = t.expr(base)
	}
	for _, part := range slices.Backward(chain) {
		sel := t.info.Selections[part]
		if entry != nil && sel.Indirect() {
			root = t.mapEntry(entry, p.field, p.typ)
			entry, p.field = nil, ""
		}
		for _, i := range sel.Index() {
			if pointer, ok := p.typ.Underlying().(*types.Pointer); ok {
				p = t.model.recordPlace(p.at(root, "goHeap"), pointer.Elem())
			}
			f := t.field(part, p.typ, i, atomic && part == x)
			if f == nil {
				return p, "", nil, false
			}
			p.selectField(f)
		}
	}
	return p, root, entry, true
}

// field checks one field on the path of a selector, including any
// embedded fields that Go selects implicitly.
func (t *translator) field(x *ast.SelectorExpr, typ types.Type, index int, atomic bool) *types.Var {
	st, ok := typ.Underlying().(*types.Struct)
	if !ok {
		t.refuse(x.Pos(), "a rule does not read %s: it reads fields of structs", types.ExprString(x))
		return nil
	}
	f := st.Field(index)
	if atomic && t.model.atomicValue(f.Type()) != nil {
		return f
	}
	_, isMap := f.Type().Underlying().(*types.Map)
	if !simple(f.Type()) && !structValue(f.Type()) && !isMap {
		t.refuse(x.Pos(), "a rule reads fields of booleans, integers, strings, pointers to structs and structs, and %s is of type %s", types.ExprString(x), f.Type())
		return nil
	}
	return f
}
