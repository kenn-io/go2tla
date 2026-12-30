package structs

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenarios/sentinels/other"
	"go.kenn.io/go2tla/internal/scenariotest"
)

type detailError struct {
	kind   string
	detail any
}

func (e detailError) Error() string { return e.kind }

type requestKey struct{ id any }

// The outer type is comparable. Only reaching a slice in its interface
// field panics, so record how far Go got before the deferred recover.
func TestBoxedComparisonsAgreeWithGo(t *testing.T) {
	scenariotest.AsGo(t, newTracer, map[string]func(*tracer){
		"interface equality reaches the slice": func(b *tracer) {
			defer func() { b.ok = recover() != nil }()
			var e any = detailError{"bad", []string{"no"}}
			other := e
			if e == other {
				b.count++
			}
		},
		"errors.Is reaches the slice": func(b *tracer) {
			defer func() { b.ok = recover() != nil }()
			e := detailError{"bad", []string{"no"}}
			if errors.Is(e, e) {
				b.count++
			}
		},
		"errors.Is skips the slice after a different kind": func(b *tracer) {
			defer func() { b.ok = recover() != nil }()
			e := detailError{"bad", []string{"no"}}
			if !errors.Is(e, detailError{"other", e.detail}) {
				b.count++
			}
		},
		"errors.Is reaches the second joined error": func(b *tracer) {
			defer func() { b.ok = recover() != nil }()
			e := detailError{"bad", []string{"no"}}
			err := errors.Join(errors.New("first"), e)
			b.count = 1
			if errors.Is(err, e) {
				b.count++
			}
		},
		"WithValue rejects a nil key": func(b *tracer) {
			defer func() { b.ok = recover() != nil }()
			var key any
			_ = context.WithValue(context.Background(), key, 1)
			b.count++
		},
		"WithValue accepts the key but Value reaches the slice": func(b *tracer) {
			defer func() { b.ok = recover() != nil }()
			key := requestKey{[]byte{1}}
			ctx := context.WithValue(context.Background(), key, 1)
			b.count = 1
			if ctx.Value(key) != nil {
				b.count++
			}
		},
		"Value reaches an older binding past a different key": func(b *tracer) {
			var key *tracer
			ctx := context.WithValue(context.Background(), key, 3)
			ctx = context.WithValue(ctx, requestKey{[]byte{1}}, 5)
			b.count, b.ok = ctx.Value(key).(int)
		},
		"Value finds the newest key first": func(b *tracer) {
			ctx := context.WithValue(context.Background(), requestKey{1}, 3)
			ctx = context.WithValue(ctx, requestKey{[]byte{1}}, 5)
			ctx = context.WithValue(ctx, requestKey{1}, 7)
			b.count, b.ok = ctx.Value(requestKey{1}).(int)
		},
	}, func(b *tracer) string {
		return fmt.Sprintf(`Box["ok"] = %s /\ Box["count"] = %d`, scenariotest.Bool(b.ok), b.count)
	})
}

func (detailError) Code() int { return 1 }

func TestAnEarlierMatchCanAvoidAComparisonPanic(t *testing.T) {
	run := func(b *tracer) {
		defer func() { b.done = recover() != nil }()
		e := detailError{"bad", []string{"no"}}
		b.ok = errors.Is(errors.Join(other.ErrFailedCode, e), e)
	}
	b := newTracer()
	run(b)
	if !b.ok || b.done {
		t.Fatal("Go did not match the first error")
	}
	check := modelcheck.Scenario[*tracer]{Setup: newTracer, Actors: map[string]func(*tracer){"A": run}, Rules: map[string]func(*tracer) bool{
		"Recovered": func(b *tracer) bool { return !modelcheck.Done("A") || b.done },
	}}
	stopped := scenariotest.Unfinished(t, check, "")
	if !strings.Contains(stopped.Reason, "errors.Is") {
		t.Fatal(stopped.Reason)
	}
}

func recoverLookup(b *tracer) {
	defer func() { b.ok = recover() != nil }()
	key := requestKey{[]int{1}}
	_ = context.WithValue(context.Background(), key, 1).Value(key)
}

func TestSetupRecoversAComparisonPanic(t *testing.T) {
	setup := func() *tracer {
		b := newTracer()
		recoverLookup(b)
		return b
	}
	scenariotest.AsGo(t, setup, map[string]func(*tracer){
		"lookup": func(b *tracer) { b.done = b.ok },
	}, func(b *tracer) string { return "Box[\"done\"] = " + scenariotest.Bool(b.done) })
}
