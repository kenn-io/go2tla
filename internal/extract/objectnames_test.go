package extract

import (
	"go/types"
	"slices"
	"testing"
)

// One type has one name, its first spelling. A spelling that two types share
// lists the objects of both, and a rule over either is told so.
func TestObjectNamesFollowIdentity(t *testing.T) {
	pkg := typed(t, `package p

type box[T any] struct{ n int }

type bytes = box[struct{ k byte }]
type uint8s = box[struct{ k uint8 }]
type plain struct{ n int }

func number() any { type key int; return box[key]{} }
func text() any { type key string; return box[key]{} }
`)
	named := func(name string) *types.Named {
		return types.Unalias(pkg.Pkg.Scope().Lookup(name).Type()).(*types.Named)
	}
	local := func(fn string) *types.Named {
		key := pkg.Pkg.Scope().Lookup(fn).(*types.Func).Scope().Lookup("key").Type()
		box, err := types.Instantiate(nil, named("box"), []types.Type{key}, false)
		if err != nil {
			t.Fatal(err)
		}
		return box.(*types.Named)
	}
	l := newLowerer(pkg, &Program{})
	if first, second := l.objectName(named("bytes")), l.objectName(named("uint8s")); first != "box[struct{k byte}]" || second != first {
		t.Errorf("one type is named %q and %q", first, second)
	}
	if got := l.objectName(named("plain")); got != "plain" {
		t.Errorf("a plain type is named %q", got)
	}
	for _, spelling := range []string{"box[struct{k byte}]", "box[struct{k uint8}]"} {
		if name, alike := l.p.of(named("uint8s"), spelling); name != "box[struct{k byte}]" || alike {
			t.Errorf("a rule that writes %s looks for %q, shared %v", spelling, name, alike)
		}
		if got := l.p.under(spelling); !slices.Equal(got, []string{"box[struct{k byte}]"}) {
			t.Errorf("a contract that writes %s asks for %q", spelling, got)
		}
	}
	number, text := local("number"), local("text")
	l.objectName(number)
	if _, alike := l.p.of(number, "box[key]"); alike {
		t.Error("one type alone is said to share its name")
	}
	if _, alike := l.p.of(text, "box[key]"); !alike {
		t.Error("a type that is not made is taken for one that prints the same")
	}
	l.objectName(text)
	for _, typ := range []*types.Named{number, text} {
		if _, alike := l.p.of(typ, "box[key]"); !alike {
			t.Error("two types that print the same are not told apart")
		}
	}
}
