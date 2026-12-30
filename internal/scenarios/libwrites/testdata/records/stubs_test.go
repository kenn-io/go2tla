package app

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"

	"app/helper"
	"example.com/dep"
	"go.kenn.io/go2tla"
)

func (b *box) incEvery()    { dep.IncEvery(b.row) }
func (b *box) keepAndInc()  { k := dep.NewKeeper(b.row); k.Inc() }
func (b *box) incPromoted() { b.promoted.Inc() }

// advised is a call the check refuses, or stops at, with the stub its message
// asks for. The stub does what Go does, so the rule that Go keeps holds with it,
// and the opposite does not.
type advised struct {
	run  func(*box)
	says string
	name string
	stub any
}

// The advice in a message is something a reader can do. Each case takes the
// name from the message, adds the stub, and gets the answer Go gives.
func TestTheAdviceOfAMessageWorks(t *testing.T) {
	const add, around = "add a stub for it, ", "call it from a function of the package"
	for name, tc := range map[string]advised{
		"an array": {
			func(b *box) { b.id.Inc(); b.same = b.id == dep.ID{} }, add, "dep.ID.Inc",
			func(id *dep.ID) { (*id)[0]++ },
		},
		"a pointer": {
			func(b *box) { b.row.Bump(); b.same = b.row.N == 0 }, add, "dep.Row.Bump",
			func(r *dep.Row) { r.N++ },
		},
		"a slice": {
			func(b *box) { dep.IncInts(b.ints); b.same = b.ints[0] == 0 }, add, "dep.IncInts",
			func(ns []int) { ns[0]++ },
		},
		"a map": {
			func(b *box) { dep.Rename(b.names); b.same = b.names[1] == "" }, add, "dep.Rename",
			func(n dep.Names) { n[1] = "new" },
		},
		"a generic function": {
			func(b *box) { dep.Fill(b.names, 1, "new"); b.same = b.names[1] == "" }, add, "dep.Fill",
			func(n dep.Names, k int, v string) { n[k] = v },
		},
		"a helper of the module": {
			func(b *box) { helper.Bump(b.row); b.same = b.row.N == 0 }, add, "helper.Bump",
			func(r *dep.Row) { r.N++ },
		},
		"a reader": {
			func(b *box) { _, _ = io.ReadFull(b.cursor, b.data); b.same = b.cursor.N == 0 }, add, "io.ReadFull",
			func(r io.Reader, p []byte) (int, error) {
				if c, ok := r.(*dep.Cursor); ok {
					c.N++
				}
				return len(p), nil
			},
		},
		"what an interface holds": {
			func(b *box) { dep.IncAny(rowOf(b)); b.same = b.row.N == 0 }, "Add a stub for it, ", "dep.IncAny",
			func(v any) {
				if r, ok := v.(*dep.Row); ok {
					r.N++
				}
			},
		},
		"what a context carries": {
			func(b *box) { dep.Visit(with(b.failure)); b.same = b.failure.N == 0 }, "Add a stub for it, ", "dep.Visit",
			func(ctx context.Context) {
				if f, ok := ctx.Value("failure").(*dep.Failure); ok {
					f.N++
				}
			},
		},
		"a kept reference": {
			func(b *box) { b.keepAndInc(); b.same = b.row.N == 0 }, "move both calls into a function of the package", "box.keepAndInc",
			func(b *box) { b.row.N++ },
		},
		"a method of a library's interface": {
			func(b *box) {
				if s := dep.NewSetter(); s != nil {
					s.Set(b.row)
				} else {
					b.row.N++
				}
				b.same = b.row.N == 0
			}, add, "dep.RowSetter.Set",
			func(_ dep.RowSetter, r *dep.Row) { r.N++ },
		},
		// A stub has no way to be given a list.
		"a variadic call": {
			func(b *box) { b.incEvery(); b.same = b.row.N == 0 }, around, "box.incEvery",
			func(b *box) { b.row.N++ },
		},
	} {
		t.Run(name, func(t *testing.T) {
			b := setup()
			if tc.run(b); b.same {
				t.Fatal("Go did not change the value")
			}
			for _, follow := range modes {
				s := scenario(follow, setup, tc.run, changed)
				err := s.Check(t.Context(), "")
				if err == nil {
					t.Fatalf("following %v: the call was not refused", follow)
				}
				if !follow && (!strings.Contains(err.Error(), tc.says) || strings.HasPrefix(strings.ToLower(tc.says), "add") && !strings.Contains(err.Error(), `"`+tc.name+`"`)) {
					t.Fatalf("want advice that says %q and %q, got %v", tc.says, tc.name, err)
				}
				s.Stubs = map[string]any{tc.name: tc.stub}
				s.Verify(t, "")
				s.Rules = map[string]func(*box) bool{"Same": same}
				s.ExpectViolation(t, "", "Same")
			}
		})
	}
}

// No test can write a private field. A stub that does nothing says that the call
// leaves the value as it was, and one that assigns what the library makes says
// that it may be another.
func TestAStubForPrivateState(t *testing.T) {
	const add, around = "add a stub for it, ", "call it from a function of the package, and give that function a stub"
	for name, tc := range map[string]struct {
		advised
		none any
	}{
		"a field": {advised{
			func(b *box) { b.own.Inc(); b.same = b.own == dep.Own{} }, add, "dep.Own.Inc",
			func(o *dep.Own) { *o = dep.New(1) },
		}, func(*dep.Own) {}},
		"a local": {advised{
			func(b *box) { var o dep.Own; o.Inc(); b.same = o == dep.Own{} }, add, "dep.Own.Inc",
			func(o *dep.Own) { *o = dep.New(1) },
		}, func(*dep.Own) {}},
		"an element": {advised{
			func(b *box) { b.owns[0].Inc(); b.same = b.owns[0] == dep.Own{} }, add, "dep.Own.Inc",
			func(o *dep.Own) { *o = dep.New(1) },
		}, func(*dep.Own) {}},
		"an address": {advised{
			func(b *box) { dep.Reset(&b.own); b.same = b.own == dep.Own{} }, add, "dep.Reset",
			func(o *dep.Own) { *o = dep.New(1) },
		}, func(*dep.Own) {}},
		// No test can name the type that declares the method.
		"a promoted method": {advised{
			func(b *box) { b.incPromoted(); b.same = b.promoted == dep.Promoted{} }, around, "box.incPromoted",
			func(b *box) { b.promoted = dep.NewPromoted() },
		}, func(*box) {}},
	} {
		t.Run(name, func(t *testing.T) {
			b := setup()
			if tc.run(b); b.same {
				t.Fatal("Go did not change the value")
			}
			for _, follow := range modes {
				s := scenario(follow, setup, tc.run, same)
				err := s.Check(t.Context(), "")
				if err == nil {
					t.Fatalf("following %v: the call was not refused", follow)
				}
				if !follow && (!strings.Contains(err.Error(), tc.says) || tc.says == add && !strings.Contains(err.Error(), `"`+tc.name+`"`)) {
					t.Fatalf("want advice that says %q and %q, got %v", tc.says, tc.name, err)
				}
				s.Stubs = map[string]any{tc.name: tc.stub}
				s.ExpectViolation(t, "", "Same")
				s.Stubs = map[string]any{tc.name: tc.none}
				s.Verify(t, "")
			}
		})
	}
}

// A stub that keeps the pointer it is given has no place to name, and the check
// says so.
func TestAStubThatKeepsAnAddress(t *testing.T) {
	s := scenario(false, setup, func(b *box) { b.own.Inc(); b.same = b.own == dep.Own{} }, same)
	s.Stubs = map[string]any{"dep.Own.Inc": func(o *dep.Own) { keepOwn(&holdsOwn{o}) }}
	if err := s.Check(t.Context(), ""); err == nil || !strings.Contains(err.Error(), "follows a pointer only to an object made by &T{...}") {
		t.Fatalf("want a refusal of the address, got %v", err)
	}
}

type holdsOwn struct{ own *dep.Own }

func keepOwn(h *holdsOwn) { h.own = nil }

var _ = bytes.NewBuffer
var _ modelcheck.Scenario[*box]
