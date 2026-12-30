package extract

import (
	"go/types"
	"testing"
)

// Identical types have one label, however they print, and other types have
// labels of their own, also where they print alike.
func TestATypeLabelFollowsIdentity(t *testing.T) {
	pkg := typed(t, `package p

type byteKey = struct{ k byte }
type uint8Key = struct{ k uint8 }
type runes = map[rune][]struct{ r rune }
type int32s = map[int32][]struct{ r int32 }
type anys = struct{ f func(any) }
type empties = struct{ f func(interface{}) }
type named = struct{ f func(id int) byte }
type unnamed = struct{ f func(int) uint8 }
type tagged = struct{ k byte `+"`json:\"k\"`"+` }

func number() any { type key int; return key(0) }
func text() any { type key string; return key("") }
`)
	alias := func(name string) types.Type { return pkg.Pkg.Scope().Lookup(name).Type() }
	local := func(name string) types.Type {
		return pkg.Pkg.Scope().Lookup(name).(*types.Func).Scope().Lookup("key").Type()
	}
	l := newLowerer(pkg, &Program{})
	for _, pair := range [][2]types.Type{
		{alias("byteKey"), alias("uint8Key")},
		{alias("runes"), alias("int32s")},
		{alias("anys"), alias("empties")},
		{alias("named"), alias("unnamed")},
	} {
		if a, b := l.typeLabel(pair[0]), l.typeLabel(pair[1]); a != b {
			t.Errorf("identical types are labelled %q and %q", a, b)
		}
		if a, b := l.instanceLabel(pair[:1]), l.instanceLabel(pair[1:]); a != b {
			t.Errorf("lists of identical types are labelled %q and %q", a, b)
		}
	}
	number, text := local("number"), local("text")
	if number.String() != text.String() {
		t.Fatalf("%s and %s print apart, so this shows nothing", number, text)
	}
	for _, pair := range [][2]types.Type{{number, text}, {types.NewSlice(number), types.NewSlice(text)}, {alias("byteKey"), alias("tagged")}} {
		for range 2 {
			if a, b := l.typeLabel(pair[0]), l.typeLabel(pair[1]); a == b {
				t.Errorf("two types share the label %q", a)
			}
			if a, b := l.instanceLabel(pair[:1]), l.instanceLabel(pair[1:]); a == b {
				t.Errorf("lists of two types share the label %q", a)
			}
		}
	}
}
