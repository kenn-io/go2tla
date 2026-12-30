package boundary

import (
	"context"
	"fmt"
	"testing"
	"time"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenarios/boundary/testdata/library"
	"go.kenn.io/go2tla/internal/scenariotest"
)

type contextKey struct{}

// The check counts every function the package gives to one that calls it, so this
// one is given no other.
func empty(f func() context.Context) context.Context { return f() }

func unread(_ context.Context) int    { return library.Two() }
func given(ctx context.Context) error { return ctx.Err() }

// An empty context is as Go makes it, so a check that follows library source may
// make one and ask it anything.
func TestEmptyContexts(t *testing.T) {
	for name, run := range map[string]func(*box){
		"unread":      func(b *box) { b.ok = unread(context.Background()) == 2 },
		"unread TODO": func(b *box) { b.ok = unread(context.TODO()) == 2 },
		"Err": func(b *box) {
			b.ok = library.Two() == 2 && given(context.Background()) == nil && given(context.TODO()) == nil
		},
		"Done": func(b *box) {
			b.ok = library.Two() == 2 && context.Background().Done() == nil && context.TODO().Done() == nil
		},
		"select": func(b *box) {
			select {
			case <-context.Background().Done():
			default:
				b.ok = library.Two() == 2
			}
		},
		"Value": func(b *box) {
			ctx := context.Background()
			b.ok = library.Two() == 2 && ctx.Value(contextKey{}) == nil && context.TODO().Value([]int{1}) == nil
		},
		"Deadline": func(b *box) {
			at, ok := context.Background().Deadline()
			_, also := context.TODO().Deadline()
			b.ok = library.Two() == 2 && at.IsZero() && !ok && !also
		},
		"compared with nil": func(b *box) {
			var x any = context.TODO()
			b.ok = library.Two() == 2 && context.Background() != nil && x != nil
		},
		"given by a function": func(b *box) {
			b.ok = library.Two() == 2 && empty(context.Background) != nil && empty(context.TODO) != nil && empty(noContext) == nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			b := fresh()
			if run(b); !b.ok {
				t.Fatal("Go observed false")
			}
			s := scenariotest.One(fresh, run, "Empty", observed)
			s.FollowLibrarySource = true
			s.Verify(t, "")
			s.Rules["Empty"] = opposite
			s.ExpectViolation(t, "", "Empty")
		})
	}
}

// A stub may run one of the functions it is given.
func TestAStubMakesAnEmptyContext(t *testing.T) {
	run := func(b *box) {
		b.ok = library.Two() == 2 && made(context.Background) != nil && made(context.TODO).Err() == nil
	}
	s := scenariotest.One(fresh, run, "Empty", observed)
	s.FollowLibrarySource = true
	s.Stubs = map[string]any{"made": func(f func() context.Context) context.Context { return f() }}
	s.Verify(t, "")
	s.Rules["Empty"] = opposite
	s.ExpectViolation(t, "", "Empty")
}

func made(f func() context.Context) context.Context { return f() }

// The model holds every context as one value, so it cannot say whether two are the
// same. A comparison that asks, a lookup by one, or the name of its type ends the
// check, whatever the rule says of it. Go breaks the rule Same in each.
func TestComparingContextsEndsTheCheck(t *testing.T) {
	for name, tc := range map[string]struct {
		run  func(*box)
		says string
	}{
		"Background and TODO": {func(b *box) { b.ok = context.Background() == context.TODO() }, comparing},
		"with itself":         {func(b *box) { ctx := context.TODO(); b.ok = ctx != keep(ctx) }, comparing},
		"given back by a library": {func(b *box) {
			ctx := context.TODO()
			b.ok = library.Give(ctx) != ctx
		}, comparing},
		"with its parent": {func(b *box) { b.ok = canceled(context.Background()) == context.Background() }, comparing},
		"a child of TODO": {func(b *box) {
			ctx := canceled(context.TODO())
			b.ok = ctx != context.Background() && ctx.Err() == nil
		}, comparing},
		"in an any": {func(b *box) {
			var x, y any = canceled(context.TODO()), context.TODO()
			b.ok = x == y
		}, comparing},
		"in a switch": {func(b *box) {
			switch canceled(context.TODO()) {
			case context.TODO():
				b.ok = true
			}
		}, comparing},
		"by a generic function": {func(b *box) { b.ok = same(canceled(context.TODO()), context.TODO()) }, comparing},
		"as a key": {func(b *box) {
			ctx := context.WithValue(context.Background(), context.TODO(), 1)
			ctx = context.WithValue(ctx, context.Background(), 2)
			b.ok = ctx.Value(canceled(context.TODO())) == 1
		}, "context.Value compares keys whose identity the check does not know"},
		"by the name of its type": {func(b *box) {
			b.ok = fmt.Sprintf("%T", context.TODO()) == "context.backgroundCtx"
		}, "%T prints the type of a context"},
	} {
		t.Run(name, func(t *testing.T) {
			b := fresh()
			if tc.run(b); b.ok {
				t.Fatal("Go observed true")
			}
			for _, follow := range []bool{false, true} {
				for _, rule := range []func(*box) bool{observed, opposite} {
					s := scenariotest.One(fresh, tc.run, "Same", rule)
					s.FollowLibrarySource = follow
					scenariotest.UnfinishedBecause(t, s, "", tc.says)
				}
			}
		})
	}
}

const comparing = "this == or != compares a context with another value"

func keep(ctx context.Context) context.Context { return ctx }

func canceled(parent context.Context) context.Context {
	ctx, cancel := context.WithCancel(parent)
	cancel()
	return ctx
}

// Any other context is one the model approximates, since it never ends one. None of
// these rules holds in Go.
func TestOtherContextsStayApproximate(t *testing.T) {
	for name, tc := range map[string]struct {
		approximate string
		run         func(*box)
	}{
		"WithTimeout": {"context.WithTimeout", func(b *box) {
			ctx, cancel := context.WithTimeout(context.Background(), 0)
			defer cancel()
			b.ok = library.Two() == 2 && ctx.Err() == nil
		}},
		"WithDeadline": {"context.WithDeadline", func(b *box) {
			ctx, cancel := context.WithDeadline(context.TODO(), time.Unix(1, 0))
			defer cancel()
			b.ok = library.Two() == 2 && ctx.Err() == nil
		}},
		"WithCancel": {"context.WithCancel", func(b *box) {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			b.ok = library.Two() == 2 && ctx.Err() == nil
		}},
		"WithValue": {"context.WithValue", func(b *box) {
			x := context.WithValue(context.Background(), contextKey{}, 1)
			y := context.WithValue(context.Background(), contextKey{}, 1)
			b.ok = library.Two() == 2 && x == y
		}},
		"of a library": {"library.Context", func(b *box) {
			b.ok = library.Two() == 2 && library.Context().Err() == nil
		}},
		"beside an unread one": {"context.WithTimeout", func(b *box) {
			ctx, cancel := context.WithTimeout(context.Background(), 0)
			defer cancel()
			b.ok = unread(ctx) == 2 && ctx.Err() == nil
		}},
	} {
		t.Run(name, func(t *testing.T) {
			b := fresh()
			if tc.run(b); b.ok {
				t.Fatal("Go observed true")
			}
			s := scenariotest.One(fresh, tc.run, "Same", observed)
			refusesMixing(t, s, tc.approximate)
		})
	}
}

// waiter keeps the context it was set up with.
type waiter struct {
	box
	ctx context.Context
}

func newWaiter() *waiter       { return &waiter{ctx: context.Background()} }
func (w *waiter) wait()        { w.ok = unread(w.ctx) == 2 && w.ctx.Err() == nil }
func waited(w *waiter) bool    { return !modelcheck.Done("a") || w.ok }
func notWaited(w *waiter) bool { return !modelcheck.Done("a") || !w.ok }
func newTimed() *waiter {
	ctx, cancel := context.WithTimeout(context.Background(), 0)
	cancel()
	return &waiter{ctx: ctx}
}

func TestAContextTheSetupKeeps(t *testing.T) {
	s := scenariotest.One(newWaiter, (*waiter).wait, "Waited", waited)
	s.FollowLibrarySource = true
	s.Verify(t, "")
	s.Rules["Waited"] = notWaited
	s.ExpectViolation(t, "", "Waited")
	refusesMixing(t, scenariotest.One(newTimed, (*waiter).wait, "Waited", waited), "context.WithTimeout")
}
