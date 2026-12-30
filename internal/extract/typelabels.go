package extract

import (
	"go/types"
	"slices"
	"strconv"

	"golang.org/x/tools/go/types/typeutil"
)

// typeLabels gives each class of identical types met in a scenario one label.
// Where a label or an identity in the model depends on a type, it comes from
// here and not from how the type prints. One type may print in two ways, as
// struct{ k byte } and struct{ k uint8 }, and two types in one, as two that
// functions declare under one name.
type typeLabels struct {
	labels typeutil.Map // from a type to its label
	taken  map[string]bool
}

// of gives the label of t. A type met for the first time is labelled as spell
// writes it, with a number where a type that is not identical has that label.
func (s *typeLabels) of(t types.Type, spell func() string) string {
	if label, ok := s.labels.At(t).(string); ok {
		return label
	}
	text := spell()
	label := text
	for n := 2; s.taken[label]; n++ {
		label = text + " #" + strconv.Itoa(n)
	}
	if s.taken == nil {
		s.taken = map[string]bool{}
	}
	s.taken[label] = true
	s.labels.Set(t, label)
	return label
}

// typeLabel labels a type.
func (l *lowerer) typeLabel(t types.Type) string {
	return l.typeLabels.of(t, func() string {
		return typeArguments(slices.Values([]types.Type{t}), types.RelativeTo(l.home.Pkg), "")
	})
}

// instanceLabel labels the type arguments a generic body is read with.
func (l *lowerer) instanceLabel(args []types.Type) string {
	vars := make([]*types.Var, len(args))
	for i, t := range args {
		vars[i] = types.NewParam(0, nil, "", t)
	}
	list := types.NewTuple(vars...)
	return l.instanceLabels.of(list, func() string { return typeArguments(slices.Values(args), nil, ",") })
}
