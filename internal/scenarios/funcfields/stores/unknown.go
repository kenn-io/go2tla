package stores

import "os"

func quiet(string)         {}
func syncDir(string) error { return nil }

type Hook interface{ SaveHook(ref string) error }

func SaveHook(st Hook) error { return st.SaveHook("1") }

type hooked struct{ hook func(string) }

func NewHook(hook func(string)) Hook { return &hooked{hook: hook} }

func QuietHook() Hook { return NewHook(quiet) }

func (s *hooked) SaveHook(ref string) error { s.hook(ref); return nil }

type Address interface{ SaveAddress(ref string) error }

func SaveAddress(st Address) error { return st.SaveAddress("1") }

type exposed struct{ sync func(string) error }

func NewAddress() Address { return &exposed{sync: syncDir} }

func HookAddress(st Address) *func(string) error { return &st.(*exposed).sync }

func (s *exposed) SaveAddress(ref string) error { return s.sync(ref) }

type Copied interface{ SaveCopied(ref string) error }

func SaveCopied(st Copied) error { return st.SaveCopied("1") }

type copied struct{ sync func(string) error }

func NewCopied() Copied { return &copied{sync: syncDir} }

func Fork(st Copied) Copied { return &copied{sync: st.(*copied).sync} }

func (s *copied) SaveCopied(ref string) error { return s.sync(ref) }

type Exported interface{ SaveExported(ref string) error }

func SaveExported(st Exported) error { return st.SaveExported("1") }

// Another package can construct a zero Hooked despite its private hook.
type Hooked struct{ hook func(string) }

func NewExported() Exported { return &Hooked{hook: quiet} }

func (s *Hooked) SaveExported(ref string) error { s.hook(ref); return nil }

type ByValue interface{ SaveByValue(ref string) error }

func SaveByValue(st ByValue) error { return st.SaveByValue("1") }

type byvalue struct{ hook func(string) }

// A slice of values can contain zero stores even if every literal sets hook.
type batch struct{ stores []byvalue }

func NewByValue() ByValue { return &byvalue{hook: quiet} }

func Batch(n int) int { return len(batch{stores: make([]byvalue, n)}.stores) }

func (s *byvalue) SaveByValue(ref string) error { s.hook(ref); return nil }

type Unset interface{ SaveUnset(ref string) error }

func SaveUnset(st Unset) error { return st.SaveUnset("1") }

type nilfield struct{ hook func(string) }

func NewUnset() Unset {
	s := &nilfield{}
	if os.Getenv("FUNCFIELDS_HOOK") != "" {
		s.hook = quiet
	}
	return s
}

func (s *nilfield) SaveUnset(ref string) error { s.hook(ref); return nil }

type Guarded interface{ SaveGuarded(ref string) error }

func SaveGuarded(st Guarded) error { return st.SaveGuarded("1") }

type nilguard struct{ hook func(string) }

func NewGuarded() Guarded {
	s := &nilguard{}
	if os.Getenv("FUNCFIELDS_HOOK") != "" {
		s.hook = quiet
	}
	return s
}

// A nil check does not establish which functions could be stored.
func (s *nilguard) SaveGuarded(ref string) error {
	if s.hook != nil {
		s.hook(ref)
	}
	return nil
}
