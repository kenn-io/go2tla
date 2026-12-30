package boundary

import (
	"context"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenarios/boundary/testdata/library"
	"go.kenn.io/go2tla/internal/scenariotest"
)

// One call here runs several functions. Those of this package must not hide
// what the check approximates in the others.
func provide(f func() context.Context) context.Context { return f() }
func provideAs[T any](f func() T) T                    { return f() }
func number(f func() int) int                          { return f() }
func read(r library.Reader) int                        { return r.Read() }

func same[T comparable](x, y T) bool { return x == y }

func noContext() context.Context { return nil }
func one() int                   { return 1 }

type localReader struct{}

func (localReader) Read() int { return 1 }

func ownTimeout(p context.Context, _ time.Duration) (context.Context, context.CancelFunc) {
	return p, func() {}
}
func ownCause(context.Context) error   { return nil }
func ownSort(any, func(i, j int) bool) {}
func ownLoad() int64                   { return 0 }
func provideTo(b *box, x, y func() context.Context, done chan bool) {
	b.ok = library.Two() == 2 && provide(x) == provide(y) && provide(noContext) == nil
	done <- true
}

var (
	ownReader = library.NoReader()
	ownItem   = library.NoItem()
)

// refusesMixing wants a refusal that names what is approximate and the
// followed call.
func refusesMixing[T any](t *testing.T, s modelcheck.Scenario[T], approximate string) {
	t.Helper()
	s.FollowLibrarySource = true
	err := s.Check(t.Context(), "")
	want := "cannot combine a followed value with a sampled or approximate value: " + approximate +
		" is approximate, and the check follows library.Two at "
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("want %q, got %v", want, err)
	}
}

func TestSharedCallOrigins(t *testing.T) {
	for name, tc := range map[string]struct {
		approximate string
		run         func(*box)
	}{
		"callback": {"f", func(b *box) {
			x := provide(context.Background)
			y := provide(library.Context)
			z := provide(noContext)
			b.ok = library.Two() == 2 && x == y && z == nil
		}},
		"generic": {"f", func(b *box) {
			x := provideAs(context.Background)
			y := provideAs(library.Context)
			z := provideAs(noContext)
			b.ok = library.Two() == 2 && x == y && z == nil
		}},
		"deferred": {"f", func(b *box) {
			defer func() {
				x := provide(context.Background)
				y := provide(library.Context)
				z := provide(noContext)
				b.ok = library.Two() == 2 && x == y && z == nil
			}()
		}},
		"goroutine": {"f", func(b *box) {
			done := make(chan bool)
			go provideTo(b, context.Background, library.Context, done)
			<-done
		}},
		"timeout": {"timeout", func(b *box) {
			background, timeout, cause := noContext, ownTimeout, ownCause
			if !b.reverse {
				background, timeout, cause = context.Background, context.WithTimeout, context.Cause
			}
			ctx, _ := timeout(background(), 0)
			b.ok = library.Two() == 2 && cause(ctx) == nil
		}},
		"dispatch": {"r.Read", func(b *box) {
			b.ok = library.Two() == 2 && read(localReader{}) == 1 && read(library.Open()) != 1
		}},
		"own interface": {"ownReader", func(b *box) { b.ok = library.Two() == 2 && ownReader != nil }},
		"own pointer":   {"ownItem", func(b *box) { b.ok = library.Two() == 2 && ownItem != nil }},
		"imported pointer": {"library.ClearedItem", func(b *box) {
			b.ok = library.Two() == 2 && library.ClearedItem != nil
		}},
	} {
		t.Run(name, func(t *testing.T) {
			b := fresh()
			tc.run(b)
			if b.ok {
				t.Fatal("Go observed true")
			}
			refusesMixing(t, scenariotest.One(fresh, tc.run, "Same", observed), tc.approximate)
		})
	}
}

// The model may agree with Go here. No fixture shows that it always does.
func TestApproximateCandidates(t *testing.T) {
	for name, tc := range map[string]struct {
		approximate string
		run         func(*box)
	}{
		"sort": {"order", func(b *box) {
			order := ownSort
			if !b.reverse {
				order = sort.Slice
			}
			order(b.n, func(i, j int) bool { return b.n[i] < b.n[j] })
			b.ok = library.Two() == 2
		}},
		"atomic": {"load", func(b *box) {
			n := new(atomic.Int64)
			load := ownLoad
			if !b.reverse {
				load = n.Load
			}
			b.ok = library.Two() == 2 && load() == 0
		}},
		"recover": {"recover", func(b *box) {
			defer func() { b.ok = library.Two() == 2 && recover() == nil }()
		}},
	} {
		t.Run(name, func(t *testing.T) {
			refusesMixing(t, scenariotest.One(fresh, tc.run, "Same", observed), tc.approximate)
		})
	}
}

func TestBoundCandidates(t *testing.T) {
	type hooks struct{ changed func() }
	for name, run := range map[string]func(*box){
		"callback": func(b *box) {
			b.ok = number(library.Two) == 2 && number(one) == 1 && number(library.Other) == 2
		},
		"dispatch": func(b *box) {
			b.ok = library.Two() == 2 && read(localReader{}) == 1
		},
		"deferred": func(b *box) {
			defer func() { b.ok = number(library.Two) == 2 && number(one) == 1 }()
		},
		"goroutine": func(b *box) {
			done := make(chan int)
			go func() { done <- library.Two() }()
			n := <-done
			b.ok = n == 2
		},
		"generic": func(b *box) { b.ok = same(library.Two(), 2) },
		"builtins": func(b *box) {
			counts := map[string]int{"two": library.Two()}
			b.n = append(b.n, int(int64(counts["two"])))
			b.ok = len(b.n) == 2 && b.n[1] == 2
		},
		"locked": func(b *box) {
			g := newGuard()
			g.mu.Lock()
			defer g.mu.Unlock()
			b.ok = library.Two() == 2
		},
		"nil hook": func(b *box) {
			h := hooks{}
			if h.changed != nil {
				h.changed()
			}
			b.ok = library.Two() == 2
		},
	} {
		t.Run(name, func(t *testing.T) {
			b := fresh()
			run(b)
			if !b.ok {
				t.Fatal("Go observed false")
			}
			s := scenariotest.One(fresh, run, "Bound", observed)
			s.FollowLibrarySource = true
			s.Stubs = map[string]any{
				"library.Other":       func() int { return 2 },
				"library.Reader.Read": func(library.Reader) int { return 1 },
			}
			s.Verify(t, "")
			s.Rules["Bound"] = opposite
			s.ExpectViolation(t, "", "Bound")
		})
	}
}

type counter struct {
	box
	n atomic.Int64
}

func newCounter() *counter { return &counter{} }
func (c *counter) follow() { c.ok = library.Two() == 2 }
func zero(c *counter) bool { return c.n.Load() == 0 }

func TestRuleReadsAtomic(t *testing.T) {
	s := scenariotest.One(newCounter, (*counter).follow, "Zero", zero)
	s.Verify(t, "")
	refusesMixing(t, s, "c.n.Load")
}

type pair struct{ followed, sampled int }

func newPair() *pair     { return &pair{} }
func (p *pair) follow()  { p.followed = library.Two() }
func (p *pair) sample()  { p.sampled = library.Other() }
func isTwo(p *pair) bool { return !modelcheck.Done("a") || p.followed == 2 }

// This refusal is conservative. Go agrees with the rule, which reads only the
// field the followed call sets, and the other actor never touches that field.
// The check does not work out which state each actor can reach.
func TestUnrelatedSample(t *testing.T) {
	p := newPair()
	p.follow()
	p.sample()
	if p.followed != 2 {
		t.Fatalf("Go stored %d", p.followed)
	}
	s := scenariotest.One(newPair, (*pair).follow, "Followed", isTwo)
	s.FollowLibrarySource = true
	s.Verify(t, "")
	s.Actors["b"] = (*pair).sample
	refusesMixing(t, s, "library.Other")
	s.Stubs = map[string]any{"library.Other": func() int { return 2 }}
	s.Verify(t, "")
	s.Rules["Followed"] = func(p *pair) bool { return p.followed != 2 }
	s.ExpectViolation(t, "", "Followed")
}
