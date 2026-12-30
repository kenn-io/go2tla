package app

import (
	"fmt"
	"reflect"
	"testing"

	"app/helper"
	"example.com/dep"
	"go.kenn.io/go2tla"
)

func equal[T comparable](a, b T) bool { return a == b }

// Each actor changes a library value, and then looks at all of it in another
// way. None may prove it unchanged.
func TestAWriteTheCodeSeesOnlyAsAWhole(t *testing.T) {
	for name, run := range map[string]func(*box){
		"conversion": func(b *box) { var v dep.ByConvert; v.Inc(); b.same = any(v) == any(dep.ByConvert{}) },
		"assignment": func(b *box) { var v dep.ByAssign; v.Inc(); var x any = v; b.same = x == any(dep.ByAssign{}) },
		"result": func(b *box) {
			var v dep.ByReturn
			v.Inc()
			f := func() any { return v }
			b.same = f() == any(dep.ByReturn{})
		},
		"field":   func(b *box) { var v dep.ByField; v.Inc(); h := struct{ v any }{v}; b.same = h.v == any(dep.ByField{}) },
		"element": func(b *box) { var v dep.ByElement; v.Inc(); l := []any{v}; b.same = l[0] == any(dep.ByElement{}) },
		"key":     func(b *box) { var v dep.ByKey; v.Inc(); m := map[dep.ByKey]bool{{}: true}; b.same = m[v] },
		"channel": func(b *box) {
			var v dep.ByChannel
			v.Inc()
			c := make(chan any, 1)
			c <- v
			b.same = <-c == any(dep.ByChannel{})
		},
		"type parameter": func(b *box) { var v dep.ByParam; v.Inc(); b.same = equal(v, dep.ByParam{}) },
		"switch": func(b *box) {
			var v dep.BySwitch
			v.Inc()
			switch v {
			case dep.BySwitch{}:
				b.same = true
			}
		},
		"panic": func(b *box) {
			var v dep.ByPanic
			v.Inc()
			func() { defer func() { b.same = recover() == any(dep.ByPanic{}) }(); panic(v) }()
		},
		"print":      func(b *box) { var v dep.ByPrint; v.Inc(); b.same = fmt.Sprintf("%v", v) == "{0}" },
		"deep equal": func(b *box) { var v dep.ByDeep; v.Inc(); b.same = reflect.DeepEqual(v, dep.ByDeep{}) },
		"array":      func(b *box) { var v dep.ByArray; v.Inc(); l := [1]dep.ByArray{v}; b.same = l == [1]dep.ByArray{} },
	} {
		t.Run(name, func(t *testing.T) { notProved(t, run, same) })
	}
	reads(t, setup, func(b *box) { var v dep.ByConvert; v.Look(); b.same = any(v) == any(dep.ByConvert{}) }, same, changed)
}

// notProved holds a check to anything but a pass for a rule that Go breaks.
func notProved(t *testing.T, run func(*box), rule func(*box) bool) {
	t.Helper()
	b := setup()
	if run(b); b.same {
		t.Fatal("Go did not change the value")
	}
	for _, follow := range modes {
		if err := scenario(follow, setup, run, rule).Check(t.Context(), ""); err == nil {
			t.Fatalf("following %v: the check proved what Go does not do", follow)
		}
	}
}

// caching keeps the text it was asked for.
type caching struct{ text string }

func (c *caching) Error() string {
	c.text = "text"
	return c.text
}

// plain only reads.
type plain struct{ text string }

func (p *plain) Error() string { return p.text }

type failures struct {
	same    bool
	caching *caching
	plain   *plain
}

func failing() *failures { return &failures{caching: &caching{}, plain: &plain{}} }

func cachingOf(f *failures) error { return f.caching }
func plainOf(f *failures) error   { return f.plain }

func sameText(f *failures) bool    { return !modelcheck.Done("a") || f.same }
func changedText(f *failures) bool { return !modelcheck.Done("a") || !f.same }

// A helper in another package of the module calls Error. One that changes the
// error stops the check, and one that reads does not.
func TestAHelperThatCallsAMethodThatWrites(t *testing.T) {
	run := func(f *failures) { helper.Message(cachingOf(f)); f.same = f.caching.text == "" }
	f := failing()
	if run(f); f.same {
		t.Fatal("Go did not change the error")
	}
	for _, follow := range modes {
		for _, rule := range []func(*failures) bool{sameText, changedText} {
			if err := scenario(follow, failing, run, rule).Check(t.Context(), ""); err == nil {
				t.Fatalf("following %v: the check went past a method that writes", follow)
			}
		}
	}
	reads(t, failing, func(f *failures) { helper.Message(plainOf(f)); f.same = f.plain.text == "" }, sameText, changedText)
}
