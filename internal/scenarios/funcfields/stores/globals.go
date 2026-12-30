package stores

import (
	"fmt"
	"strings"
)

type Global interface{ SaveGlobal(ref string) error }

func SaveGlobal(st Global) error { return st.SaveGlobal("1") }

var Saves int

type pkgcount struct{ bump func() }

func NewGlobal() Global { return &pkgcount{bump: func() { Saves++ }} }

func (s *pkgcount) SaveGlobal(string) error { s.bump(); return nil }

type Pointer interface{ SavePointer(ref string) error }

func SavePointer(st Pointer) error { return st.SavePointer("1") }

var Current = &Counter{}

type pkgptr struct{ bump func() }

func NewPointer() Pointer { return &pkgptr{bump: func() { Current.N++ }} }

func (s *pkgptr) SavePointer(string) error { s.bump(); return nil }

type Getter interface{ SaveGetter(ref string) error }

func SaveGetter(st Getter) error { return st.SaveGetter("1") }

var current = &Counter{}

func CurrentCounter() *Counter { return current }

type getter struct{ bump func() }

func NewGetter() Getter { return &getter{bump: func() { CurrentCounter().N++ }} }

func (s *getter) SaveGetter(string) error { s.bump(); return nil }

type Helper interface{ SaveHelper(ref string) error }

func SaveHelper(st Helper) error { return st.SaveHelper("1") }

var Seen = map[string]bool{}

type pkghelper struct{ record func(string) }

func NewHelper() Helper { return &pkghelper{record: record} }

func record(ref string) { remember(ref) }

func remember(ref string) { Seen[ref] = true }

func (s *pkghelper) SaveHelper(ref string) error { s.record(ref); return nil }

type MapRunes interface{ SaveMapRunes(ref string) error }

func SaveMapRunes(st MapRunes) error { return st.SaveMapRunes("1") }

var Runes int

func countRune(r rune) rune {
	Runes++
	return r
}

type mapfunc struct{ upper func(string) string }

func NewMapRunes() MapRunes {
	return &mapfunc{upper: func(ref string) string { return strings.Map(countRune, ref) }}
}

func (s *mapfunc) SaveMapRunes(ref string) error { _ = s.upper(ref); return nil }

type Generic interface{ SaveGeneric(ref string) error }

func SaveGeneric(st Generic) error { return st.SaveGeneric("1") }

var Shown int

type loud struct{}

func (loud) String() string {
	Shown++
	return "loud"
}

type generic struct{ show func() string }

func newOf[T any]() Generic {
	return &generic{show: func() string {
		var zero T
		return fmt.Sprint(zero)
	}}
}

func NewGeneric() Generic { return newOf[loud]() }

func (s *generic) SaveGeneric(string) error { _ = s.show(); return nil }
