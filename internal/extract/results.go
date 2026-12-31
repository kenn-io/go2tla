package extract

import (
	"go/ast"
	"go/types"
	"slices"
	"strings"
)

// outsideValues gives the choices for a result of a call outside the
// package or a value a decoder writes. It makes the objects a choice
// needs, unless Go drops the result (see mayGive). at is the place of the value
// (see madeUp).
func (l *lowerer) outsideValues(call *ast.CallExpr, at int, t types.Type, dropped bool) []string {
	l.approximate(call)
	if !dropped {
		l.makesNumbers(call, t)
		l.makesUp(madeUp{call: l.id(call), at: at}, l.supplierName(call), t)
	}
	if values := l.anyValues(t); values != nil {
		var more []string
		if !dropped {
			more = l.moreOf(call, l.placeAt(call, at), t, values...)
		}
		for i, v := range values {
			values[i] = l.ownLengths(v)
		}
		return append(values, more...)
	}
	if dropped {
		return []string{l.zero(t)}
	}
	if l.madeMap(t) || l.madeCell(t) {
		// nil, or a new map of one made-up entry, or a new cell of a
		// made-up value.
		return []string{l.zero(t), l.freshHeld(call, at, t, "")}
	}
	if l.freshPointer(t) {
		return []string{`""`, l.freshObject(call, at, t)}
	}
	if l.madeSlice(t) {
		values := []string{nilSlice}
		if element, ok := l.sliceElement(t); ok {
			values = append(values, l.freshSlice(call, at, t, element))
		}
		return values
	}
	return nil
}

// nilResult reports a nil pointer or a nil interface.
func nilResult(value string) bool {
	return value == `""` || value == nilBox
}

// commaOK reports a lookup whose first result is nil exactly when the
// second is false. A context, which is never nil, and a dropped pointer,
// which has no object, leave both bools possible.
func commaOK(results *types.Tuple, domains [][]string) bool {
	if results.Len() != 2 || !types.Identical(results.At(1).Type().Underlying(), types.Typ[types.Bool]) || !nillable(results.At(0).Type()) {
		return false
	}
	hasNil, hasValue := false, false
	for _, v := range domains[0] {
		if nilResult(v) {
			hasNil = true
		} else {
			hasValue = true
		}
	}
	return hasNil && hasValue
}

// choose takes every combination of results the policy allows. Only
// after the results agree with one another do they become assignments. kept
// is as guess says.
func (l *lowerer) choose(call *ast.CallExpr, results *types.Tuple, keys, kept []string) {
	// A call with no result can still change what the model does not.
	l.approximate(call)
	made := keys == nil
	domains := make([][]string, results.Len())
	errAt := -1
	for i := range results.Len() {
		t := results.At(i).Type()
		if made {
			keys = append(keys, l.local("result", t))
		}
		if kept != nil {
			l.keeping = kept[i]
		}
		domains[i] = l.outsideValues(call, i, t, l.discards(call, i))
		l.keeping = ""
		if isError(t) {
			errAt = i
		}
	}
	// A handle a constructor makes is a new object, with an identity of
	// its own (see handles.go).
	fresh := l.freshHandles(call, results, domains)

	// Library handles and interfaces are nil only with an error. A
	// pointer to a struct may also be an optional result where the
	// signature has no error. In a lookup the bool decides instead.
	paired := errAt < 0 && commaOK(results, domains)
	var needError []int
	for i := range results.Len() {
		if i == errAt || paired && i == 0 {
			continue
		}
		t := results.At(i).Type()
		if l.handle(t) || l.madeInterface(t) || errAt >= 0 && l.freshPointer(t) && !l.discards(call, i) {
			needError = append(needError, i)
		}
	}

	clauses := l.settled()
	next := l.next()
	var outcomes []outcome
	chosen := make([]string, len(keys))
	var pick func(int)
	pick = func(i int) {
		if i < len(keys) {
			for _, v := range domains[i] {
				chosen[i] = v
				pick(i + 1)
			}
			return
		}
		if paired && nilResult(chosen[0]) != (chosen[1] == "FALSE") {
			return
		}
		if errAt < 0 || chosen[errAt] == nilBox {
			for _, at := range needError {
				if nilResult(chosen[at]) {
					return
				}
			}
		}
		state := slices.Clone(clauses)
		for j, key := range keys {
			state = append(state, write(key)+" = "+chosen[j])
			if p, ok := fresh[j]; ok && chosen[j] == p.next {
				state = append(state, p.advance)
			}
		}
		outcomes = append(outcomes, outcome{"[s EXCEPT " + strings.Join(append(state, "!.pc = "+next), ", ") + "]", slices.Clone(chosen)})
	}
	pick(0)
	l.emit(call.Pos(), l.agreeing(slices.Concat(domains...), outcomes))
	l.setResults(call, keys...)
}

// madeInterface reports an interface result the policy makes up as a value
// of another package: one that is not an error or a context.
func (l *lowerer) madeInterface(t types.Type) bool {
	k, _ := l.kindOf(t)
	return k == boxed && !isError(t) && !isContext(t) && !types.Implements(t, errorInterface())
}

// nillable reports a pointer or an interface, which the policy may make
// up as nil.
func nillable(t types.Type) bool {
	_, pointer := t.Underlying().(*types.Pointer)
	return pointer || types.IsInterface(t)
}
