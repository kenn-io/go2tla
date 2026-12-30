package boundary

import (
	"strings"
	"sync"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenarios/boundary/testdata/library"
	"go.kenn.io/go2tla/internal/scenariotest"
)

type guard struct {
	mu    sync.Mutex
	rw    sync.RWMutex
	once  sync.Once
	n     int
	first int
}

func newGuard() *guard { return &guard{} }

func (g *guard) increment() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.rw.Lock()
	g.n += library.One()
	g.rw.Unlock()
}

func TestExclusiveOnce(t *testing.T) {
	for name, run := range map[string]func(*guard){
		"Once": func(g *guard) {
			g.once.Do(g.increment)
			g.first = g.n
			g.once.Do(g.increment)
		},
		"OnceFunc": func(g *guard) {
			f := sync.OnceFunc(g.increment)
			f()
			g.first = g.n
			f()
		},
	} {
		t.Run(name, func(t *testing.T) {
			g := newGuard()
			run(g)
			if g.first != 1 || g.n != 1 {
				t.Fatalf("Go counted %d then %d", g.first, g.n)
			}
			s := scenariotest.One(newGuard, run, "Once", func(g *guard) bool { return !modelcheck.Done("a") || g.n == 1 && g.first == 1 })
			s.FollowLibrarySource = true
			s.Verify(t, "")
			s.Rules["Once"] = func(g *guard) bool { return !modelcheck.Done("a") || g.n == 2 }
			s.ExpectViolation(t, "", "Once")
		})
	}
}

func TestOnceFuncOutsideDomain(t *testing.T) {
	for name, tc := range map[string]struct {
		run  func(*guard)
		want string
	}{
		"panic":  {func(g *guard) { f := sync.OnceFunc(func() { panic("boom") }); g.n = library.One(); f() }, "may panic"},
		"sample": {func(g *guard) { f := sync.OnceFunc(func() { g.n = library.Other() }); f(); g.first = library.Two() }, "cannot combine"},
	} {
		t.Run(name, func(t *testing.T) {
			s := scenariotest.One(newGuard, tc.run, "Same", func(g *guard) bool { return g.first == g.n })
			s.FollowLibrarySource = true
			if err := s.Check(t.Context(), ""); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want %s, got %v", tc.want, err)
			}
		})
	}
}
