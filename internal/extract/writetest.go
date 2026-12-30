package extract

import "go/types"

// destIndex gives the index of the first parameter of a slice type, the
// destination an Append function grows, as strconv.AppendInt's dst or
// Encode(base int, dst []byte)'s; a later one, as hex.AppendEncode's src,
// it reads. A variadic parameter takes elements, not the slice. -1 when
// there is none.
func destIndex(sig *types.Signature) int {
	params := sig.Params()
	for i := range params.Len() {
		if sig.Variadic() && i == params.Len()-1 {
			break
		}
		if _, ok := coreOf(params.At(i).Type()).Underlying().(*types.Slice); ok {
			return i
		}
	}
	return -1
}

// appendShape reports a slice of type t given at the destination index
// (see destIndex), and results that hold a slice of its elements, which
// may be the slice grown in its own room. A slice given as an interface,
// as to json.Marshal, is boxed: the call cannot grow it.
func appendShape(sig *types.Signature, index int, t types.Type) bool {
	if t == nil || index < 0 || index != destIndex(sig) {
		return false
	}
	s, ok := coreOf(t).Underlying().(*types.Slice)
	if !ok {
		return false
	}
	for v := range sig.Results().Variables() {
		r, ok := coreOf(v.Type()).Underlying().(*types.Slice)
		if !ok {
			continue
		}
		// A generic function's result element is its type parameter, as
		// Add[T any](dst []T, v T) []T gives back.
		if _, generic := types.Unalias(r.Elem()).(*types.TypeParam); generic || types.Identical(r.Elem(), s.Elem()) {
			return true
		}
	}
	return false
}

// allTerms visits the underlying types of terms in unions and embedded interfaces.
// A constraint can contain just one term without a union wrapper.
func allTerms(t types.Type, visit func(types.Type) bool) bool {
	switch u := t.Underlying().(type) {
	case *types.Union:
		for term := range u.Terms() {
			if !allTerms(term.Type(), visit) {
				return false
			}
		}
	case *types.Interface:
		for embedded := range u.EmbeddedTypes() {
			if !allTerms(embedded, visit) {
				return false
			}
		}
	default:
		return visit(u)
	}
	return true
}

// coreOf gives the common underlying type of all explicit terms, or t
// when the constraint has no terms or they disagree.
func coreOf(t types.Type) types.Type {
	tp, ok := types.Unalias(t).(*types.TypeParam)
	if !ok {
		return t
	}
	iface, ok := tp.Constraint().Underlying().(*types.Interface)
	if !ok {
		return t
	}
	var core types.Type
	same := allTerms(iface, func(u types.Type) bool {
		if core == nil {
			core = u
			return true
		}
		return types.Identical(core, u)
	})
	if !same || core == nil {
		return t
	}
	return core
}

// valuesOnly reports a type parameter whose constraint lists types, each
// a value that holds no reference, as ~int or ~int | ~string.
func valuesOnly(tp *types.TypeParam) bool {
	iface, ok := tp.Constraint().Underlying().(*types.Interface)
	if !ok {
		return false
	}
	var values []*types.Term
	allTerms(iface, func(t types.Type) bool {
		if valueOnly(t) {
			values = append(values, types.NewTerm(true, t))
		}
		return true
	})
	// Let go/types intersect embedded constraints. The allowed types
	// must be a subset of the value-only underlying types we found.
	if len(values) == 0 {
		return false
	}
	allowed := types.NewInterfaceType(nil, []types.Type{types.NewUnion(values)}).Complete()
	return types.Satisfies(tp, allowed)
}
