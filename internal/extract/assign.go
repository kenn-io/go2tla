package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strings"
)

// An assignment first finds its targets and reads its values, then
// writes each non-blank target from left to right. kept and restore
// fill and clear the slots that hold across those stores.
type assignment struct {
	stores        []store
	kept, restore []string
}

// A store takes the value at index i on the right. Its checks run
// just before it writes, after any earlier stores have taken effect.
type store struct {
	i      int
	place  place
	checks []check
}

// assign lowers an assignment or a short declaration.
// A select supplies the receive it has already performed.
func (l *lowerer) assign(s *ast.AssignStmt, recv *comm) {
	if l.declareAlias(s) {
		return
	}
	if s.Tok != token.ASSIGN && s.Tok != token.DEFINE {
		l.assignOp(s)
		return
	}
	// A receive on the right waits before anything else is read. Go finds
	// where the value goes first, which only a call on the left could tell
	// from that.
	x := received(s)
	if x != nil {
		if call := l.callIn(s.Lhs); call != nil {
			l.refuse(call.Pos(), "%s is a call on the left of an assignment from a receive, which a scenario check does not read: find the place in a statement of its own first", types.ExprString(call))
			return
		}
		if recv == nil {
			recv = l.communicate(s)
			if recv == nil {
				return
			}
		}
	}
	if !l.ready(s.Pos(), s.Rhs, s.Lhs) {
		return
	}
	a := assignment{stores: make([]store, 0, len(s.Lhs))}
	multiple := len(s.Lhs) > 1
	targets := make([]types.Type, len(s.Lhs))
	for i, target := range s.Lhs {
		if id, ok := target.(*ast.Ident); ok && id.Name == "_" {
			continue
		}
		waiting := len(l.checks)
		p, ok := l.place(target)
		if !ok || l.copies(target.Pos(), p.typ, "an assignment to "+types.ExprString(target)) {
			return
		}
		array := multiple && l.arrayIndexed(target)
		if array || multiple && p.index != "" {
			if other := l.locatedBy(target, s.Lhs, i); other != "" {
				kind := "a slice"
				if array {
					kind = "an array"
				}
				l.refuse(target.Pos(), "%s stores into an element of %s that %s, another store of the statement, helps find, which a scenario check does not read: give it a statement of its own", types.ExprString(target), kind, other)
				return
			}
		}
		targets[i] = p.typ
		checks := l.prepareStore(&a, &p, waiting, multiple)
		a.stores = append(a.stores, store{i, p, checks})
	}
	refused := l.refusals
	var values []string
	if recv != nil {
		l.wipe = append(l.wipe, write(recv.got)+" = "+l.zero(recv.elem))
		if recv.ok != "" {
			l.wipe = append(l.wipe, write(recv.ok)+" = FALSE")
			values = []string{l.box(x.Pos(), read(recv.got), recv.elem, targets[0]), l.box(x.Pos(), read(recv.ok), types.Typ[types.Bool], targets[1])}
		} else {
			l.saveTemp(x, recv.got)
		}
	}
	if values == nil {
		var ok bool
		if values, ok = l.values(s.Pos(), s.Rhs, targets); !ok {
			return
		}
	}
	if l.refusals != refused {
		return
	}
	l.assignValues(s, &a, values)
}

// assignOp lowers a compound assignment.
func (l *lowerer) assignOp(s *ast.AssignStmt) {
	// x op= y reads x once.
	op, ok := operators[s.Tok]
	bit, isBit := bitOperators[s.Tok]
	if !ok && !isBit || len(s.Lhs) != 1 {
		l.refuse(s.Pos(), "a scenario check does not read the operator %s", s.Tok)
		return
	}
	// The value x holds is read after the calls on the right, where
	// it is used.
	if !l.ready(s.Pos(), []ast.Expr{s.Lhs[0], s.Rhs[0]}, nil) {
		return
	}
	if p, ok := l.place(s.Lhs[0]); ok {
		l.knownPlace(s.Pos(), p)
		var value string
		if isBit {
			// The count of a shift keeps its own type.
			if k, _ := l.kindOf(p.typ); k == integer {
				l.knownSpans(s.Pos(), p.typ, p.read())
			}
			value = l.bitwise(s.Pos(), bit, p.typ, p.read(), l.bits(bit, s.Rhs[0]), s.Rhs[0])
		} else {
			read := l.numericAs
			if k, _ := l.kindOf(p.typ); k == duration || k == text {
				read = l.carried
			}
			value = l.arithmetic(s.Pos(), op, p.typ, p.read(), read(s.Rhs[0], p.typ), s.Rhs[0])
			if op == token.ADD || op == token.SUB {
				l.markChange(s.Lhs[0], p)
			}
		}
		l.update(s.Pos(), p.store(value)...)
	}
}

// keep saves a value before the first store and gives the expression
// that reads it until the last store.
func (a *assignment) keep(l *lowerer, name, value, zero string) string {
	key := l.temporary(name, zero)
	a.kept = append(a.kept, write(key)+" = "+value)
	a.restore = append(a.restore, write(key)+" = "+zero)
	return read(key)
}

// prepareStore saves what identifies a target before an earlier store
// can change it. For example, p, p.n = q, 1 writes to the old p.
func (l *lowerer) prepareStore(a *assignment, p *place, waiting int, multiple bool) []check {
	switch {
	case multiple && p.index != "":
		// All the checks run when we find the element.
		p.object = a.keep(l, "at", p.object, `""`)
		p.index = a.keep(l, "index", p.index, "0")
		return nil
	case multiple && (p.object != "" || p.mapOf != "") && len(l.checks) > waiting:
		// Keep the earlier checks with the instruction that finds
		// this target. At the store, test the saved pointer or map.
		last := l.checks[len(l.checks)-1]
		l.checks = l.checks[:len(l.checks)-1]
		var at string
		if p.mapOf != "" {
			at = a.keep(l, "at", p.mapOf, `""`)
			p.mapOf = at
			p.key = a.keep(l, "key", p.key, l.zero(p.keyType))
		} else if p.base != "" {
			// A field in a cell is named after the object Go checks.
			at = a.keep(l, "at", p.base, `""`)
			p.object, p.base = strings.Replace(p.object, p.base, at, 1), at
		} else {
			at = a.keep(l, "at", p.object, `""`)
			p.object = at
		}
		return []check{{at + ` = ""`, last.then}}
	default:
		checks := slices.Clone(l.checks[waiting:])
		l.checks = l.checks[:waiting]
		return checks
	}
}

// assignValues reads all the values before any store, as in x, y = y, x
// and v, ok := m[k]. A call already has slots for its results.
func (l *lowerer) assignValues(s *ast.AssignStmt, a *assignment, values []string) {
	wipe := l.settled()
	_, called := ast.Unparen(s.Rhs[0]).(*ast.CallExpr)
	several := len(s.Rhs) > 1 || len(s.Lhs) > 1 && !called
	if several {
		for _, st := range a.stores {
			values[st.i] = a.keep(l, "value", values[st.i], l.zero(st.place.typ))
		}
	}
	if several || len(a.kept) > 0 {
		l.update(s.Pos(), a.kept...)
		wipe = append(wipe, a.restore...)
	}
	if len(a.stores) == 0 {
		l.update(s.Pos(), wipe...)
		return
	}
	for i, st := range a.stores {
		l.checks = append(l.checks, st.checks...)
		if addsToItself(s) {
			l.markChange(s.Lhs[0], st.place)
		}
		clauses := st.place.store(values[st.i])
		if i == len(a.stores)-1 {
			clauses = append(clauses, wipe...)
		}
		l.update(s.Pos(), clauses...)
	}
}

// locatedBy gives another target of an assignment, as written, that the
// collection or index of the target at n reads, or "".
func (l *lowerer) locatedBy(target ast.Expr, targets []ast.Expr, n int) string {
	var finds []string
	// parts collects e and what it reads; the name after a selector's dot
	// is a field, not a variable of its own.
	var parts func(e ast.Expr)
	parts = func(e ast.Expr) {
		finds = append(finds, types.ExprString(e))
		ast.Inspect(e, func(m ast.Node) bool {
			switch x := m.(type) {
			case *ast.SelectorExpr:
				parts(x.X)
				return false
			case ast.Expr:
				if m != ast.Node(e) {
					finds = append(finds, types.ExprString(x))
				}
			}
			return true
		})
	}
	ast.Inspect(target, func(node ast.Node) bool {
		if x, ok := node.(*ast.IndexExpr); ok {
			parts(x.X)
			parts(x.Index)
		}
		return true
	})
	for i, other := range targets {
		if i == n {
			continue
		}
		if id, ok := other.(*ast.Ident); ok && id.Name == "_" {
			continue
		}
		written := types.ExprString(other)
		for _, find := range finds {
			if find == written || strings.HasPrefix(find, written+".") || strings.HasPrefix(find, written+"[") {
				return written
			}
		}
	}
	return ""
}
