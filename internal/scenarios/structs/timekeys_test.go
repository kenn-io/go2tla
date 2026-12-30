package structs

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

type event struct {
	id int
	at time.Time
}

func TestTimesComparedThroughOtherValues(t *testing.T) {
	check := func(run func(*tracer)) modelcheck.Scenario[*tracer] {
		return modelcheck.Scenario[*tracer]{
			Setup:  newTracer,
			Actors: map[string]func(*tracer){"A": run},
			Rules:  map[string]func(*tracer) bool{"Distinct": func(b *tracer) bool { return !modelcheck.Done("A") || b.ok }},
		}
	}
	for name, run := range map[string]func(*tracer){
		"struct": func(b *tracer) {
			a := event{1, time.Time{}.Add(time.Second)}
			c := event{1, time.Time{}.Add(2 * time.Second)}
			b.ok = a != c
		},
		"map key": func(b *tracer) {
			type key struct{ from event }
			seen := map[key]int{}
			seen[key{event{1, time.Time{}.Add(time.Second)}}] = 1
			seen[key{event{1, time.Time{}.Add(2 * time.Second)}}] = 2
			b.ok = len(seen) == 2
		},
	} {
		t.Run(name, func(t *testing.T) {
			b := newTracer()
			run(b)
			if !b.ok {
				t.Fatal("Go did not distinguish the times")
			}
			_, err := check(run).Generate("X")
			if err == nil || !strings.Contains(err.Error(), "time.Time") {
				t.Fatalf("want a refusal naming time.Time, got %v", err)
			}
		})
	}

	for name, test := range map[string]struct {
		run    func(*tracer)
		reason string
	}{
		"error": {func(b *tracer) {
			a := detailError{"timeout", event{1, time.Time{}.Add(time.Second)}}
			c := detailError{"timeout", event{1, time.Time{}.Add(2 * time.Second)}}
			b.ok = !errors.Is(a, c)
		}, "errors.Is"},
		"context key": {func(b *tracer) {
			ctx := context.WithValue(context.Background(), event{1, time.Time{}.Add(time.Second)}, 7)
			b.ok = ctx.Value(event{1, time.Time{}.Add(2 * time.Second)}) == nil
		}, "context.Value"},
		"interface": {func(b *tracer) {
			var a, c any = time.Time{}.Add(time.Second), time.Time{}.Add(2 * time.Second)
			b.ok = a != c
		}, "time.Time"},
		"struct in an interface": {func(b *tracer) {
			var a, c any = event{1, time.Time{}.Add(time.Second)}, event{1, time.Time{}.Add(2 * time.Second)}
			b.ok = a != c
		}, "time.Time"},
	} {
		t.Run(name, func(t *testing.T) {
			b := newTracer()
			test.run(b)
			if !b.ok {
				t.Fatal("Go did not distinguish the times")
			}
			stopped := scenariotest.Unfinished(t, check(test.run), "")
			if !strings.Contains(stopped.Reason, test.reason) {
				t.Fatal(stopped.Reason)
			}
		})
	}
}

func TestAComparisonThatDoesNotReachTheTimeAgreesWithGo(t *testing.T) {
	scenariotest.AsGo(t, newTracer, map[string]func(*tracer){
		"different first field": func(b *tracer) {
			var a, c any = event{1, time.Time{}.Add(time.Second)}, event{2, time.Time{}.Add(2 * time.Second)}
			b.ok = a != c
		},
		"different types": func(b *tracer) {
			var a, c any = time.Time{}.Add(time.Second), 1
			b.ok = a != c
		},
		"map keys compare pointers by address": func(b *tracer) {
			type key struct{ from *event }
			seen := map[key]int{}
			seen[key{&event{1, time.Time{}.Add(time.Second)}}] = 1
			seen[key{&event{1, time.Time{}.Add(2 * time.Second)}}] = 2
			b.ok = len(seen) == 2
		},
		"copy and read a field": func(b *tracer) {
			a := event{1, time.Time{}.Add(time.Second)}
			c := a
			c.id++
			b.ok = c.id == 2 && a.id == 1 && !c.at.IsZero()
		},
	}, func(b *tracer) string { return fmt.Sprintf(`Box["ok"] = %s`, scenariotest.Bool(b.ok)) })
}
