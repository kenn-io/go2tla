package extract

import (
	"go/types"
	"slices"

	"golang.org/x/tools/go/types/typeutil"
)

// objectNames gives each type whose objects GoObjects lists one name, the
// first spelling met. Go may write a type in several ways, as Box[struct{X
// byte}] and Box[struct{X uint8}], and its objects are one set. Two types may
// also share a spelling, as two that functions declare under one name.
type objectNames struct {
	names typeutil.Map // from a type to its name
	// spelled holds the types met under each spelling, each once.
	spelled map[string][]types.Type
}

// objectName names the objects of t, as objects of their own or as fields in
// cells.
func (l *lowerer) objectName(t *types.Named) string {
	spelling := typeName(l.home.Pkg, t)
	n := &l.p.objectNames
	if !slices.ContainsFunc(n.spelled[spelling], func(met types.Type) bool { return types.Identical(met, t) }) {
		if n.spelled == nil {
			n.spelled = map[string][]types.Type{}
		}
		n.spelled[spelling] = append(n.spelled[spelling], t)
	}
	if name, ok := n.names.At(t).(string); ok {
		return name
	}
	n.names.Set(t, spelling)
	return spelling
}

// of gives the name of t, which a rule spells as given, and whether another
// type the scenario makes prints the same.
func (n *objectNames) of(t types.Type, spelling string) (name string, alike bool) {
	name = spelling
	if met, ok := n.names.At(t).(string); ok {
		name = met
	}
	other := func(met types.Type) bool { return !types.Identical(met, t) }
	return name, slices.ContainsFunc(n.spelled[name], other) || slices.ContainsFunc(n.spelled[spelling], other)
}

// under lists the names of the types met under a spelling.
func (n *objectNames) under(spelling string) []string {
	var names []string
	for _, t := range n.spelled[spelling] {
		if name := n.names.At(t).(string); !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}
