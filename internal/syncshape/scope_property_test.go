//go:build (linux && !android && (amd64 || arm64)) || (darwin && !ios && arm64) || (windows && (amd64 || arm64))

package syncshape

import (
	"strings"
	"testing"

	"hegel.dev/go/hegel"
)

// A loop in the declaring function recreates the holder. A loop
// outside a function literal must not hide the separate restriction
// on calling a OnceFunc in a literal.
func TestOnceFuncScope(t *testing.T) {
	imp := testImporter(t)
	hegel.Test(t, func(ht *hegel.T) {
		before, after := hegel.Draw(ht, hegel.Integers(0, 3)), hegel.Draw(ht, hegel.Integers(0, 3))
		names := strings.Repeat("_, ", before) + "once" + strings.Repeat(", _", after)
		maker := hegel.Draw(ht, hegel.SampledFrom([]string{
			"sync.OnceFunc(func() {})",
			"(sync.OnceValue[int](func() int { return 1 }))",
			"sync.OnceValues[int, int](func() (int, int) { return 1, 2 })",
		}))
		values := strings.Repeat("0, ", before) + maker + strings.Repeat(", 0", after)
		body := names + " := " + values
		if hegel.Draw(ht, hegel.Booleans()) {
			body = "var " + names + " = " + values
		}
		body += hegel.Draw(ht, hegel.SampledFrom([]string{"; once()", "; (once)()"}))
		wrappers := hegel.Draw(ht, hegel.Lists(hegel.SampledFrom([]string{"for", "for range 2", "func()"})).MaxSize(8))
		for _, wrap := range wrappers {
			body = wrap + " { " + body + " }"
			if wrap == "func()" {
				body += "()"
			}
		}
		src := "package p\nimport \"sync\"\nfunc run() { " + body + " }"
		p := check(ht, imp, src, "")
		found := Hazards(p)
		if len(wrappers) == 0 {
			if len(found) != 0 {
				ht.Fatalf("unexpected hazards %v in %s", found, src)
			}
			return
		}
		reason, at := "inside a loop", strings.Index(src, "once")
		if wrappers[0] == "func()" {
			reason, at = "in a function literal", strings.LastIndex(src, "once")
		}
		if len(found) != 1 || found[0].Kind != KindOnceFunc || !strings.Contains(found[0].Reason, reason) ||
			p.Fset.Position(found[0].Pos).Offset != at {
			ht.Fatalf("expected %q at %d in %s, got %v", reason, at, src, found)
		}
	}, hegel.WithDatabase(t.TempDir()))
}

// A scan ignores test code, but a check of the whole package must see
// the first unsafe use there. Either may populate the index first.
func TestOnceHolderFileScope(t *testing.T) {
	imp := testImporter(t)
	hegel.Test(t, func(ht *hegel.T) {
		name := "once" + hegel.Draw(ht, hegel.Text().Alphabet("az_123").MaxSize(12))
		source := `package p
import "sync"
func run(){ ` + name + `(); ` + name + `Work() }
func ` + name + `Work() {}
var ` + name + ` = sync.OnceFunc(func(){})
`
		shadow := "{ " + name + " := func(){}; _ = " + name + " };"
		prefix := "package p; func probe(){" + strings.Repeat(shadow, hegel.Draw(ht, hegel.Integers(0, 6)))
		use := hegel.Draw(ht, hegel.SampledFrom([]string{"_ = &" + name, "_ = " + name, "go func(){ " + name + "() }()"}))
		offset := len(prefix) + strings.Index(use, name)
		p := check(ht, imp, source, prefix+use+"; _ = "+name+" }")
		if hegel.Draw(ht, hegel.Booleans()) {
			Hazards(p)
		}
		if h, why, at := OnceHolder(p, p.callee(ht, name+"Work"), Scope{}); h != nil || why != "" || at.IsValid() {
			ht.Fatalf("ordinary function treated as holder: %v, %q at %v", h, why, at)
		}
		h, why, at := OnceHolder(p, p.callee(ht, name), Scope{})
		if pos := p.Fset.Position(at); h != nil || why == "" || pos.Filename != "p_test.go" || pos.Offset != offset {
			ht.Fatalf("want first unsafe use at offset %d, got %v, %q at %s", offset, h, why, pos)
		}
		if found := Hazards(p); len(found) != 0 {
			ht.Fatalf("scan included test uses: %v", found)
		}
	}, hegel.WithDatabase(t.TempDir()))
}
