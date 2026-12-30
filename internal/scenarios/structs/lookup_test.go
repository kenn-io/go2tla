package structs

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func TestBoxedLookupsAndComparisonsAgreeWithGo(t *testing.T) {
	scenariotest.AsGo(t, newTracer, map[string]func(*tracer){
		"lookup skips a different dynamic field type": func(b *tracer) {
			ctx := context.WithValue(context.Background(), requestKey{1}, 7)
			ctx = context.WithValue(ctx, requestKey{[]byte{1}}, 9)
			b.count, b.ok = ctx.Value(requestKey{1}).(int)
		},
		"nil value hides an older binding": func(b *tracer) {
			ctx := context.WithValue(context.Background(), requestKey{"user"}, 3)
			ctx = context.WithValue(ctx, requestKey{"user"}, nil)
			b.ok = ctx.Value(requestKey{"user"}) == nil
		},
		"typed nil slice is still uncomparable": func(b *tracer) {
			defer func() { b.ok = recover() != nil }()
			var ids []int
			key := requestKey{requestKey{ids}}
			ctx := context.WithValue(context.Background(), key, 4)
			b.count = 1
			_ = ctx.Value(key)
			b.count++
		},
		"nil pointer inside an error": func(b *tracer) {
			var p *tracer
			err := detailError{"retry", p}
			joined := errors.Join(nil, detailError{"retry", nil}, err)
			b.ok = errors.Is(joined, err) && !errors.Is(err, detailError{"retry", nil})
		},
		"nested join compares dynamic types before slices": func(b *tracer) {
			first := detailError{"input", []int{1}}
			want := detailError{"input", 7}
			err := errors.Join(errors.Join(first, nil), fmt.Errorf("read: %w", want))
			b.ok = errors.Is(err, want)
		},
		"boxed copies share a pointer": func(b *tracer) {
			one := requestKey{b}
			var a, c any = one, requestKey{b}
			b.ok = a == c
		},
		"an uncomparable target skips equality through a wrapper": func(b *tracer) {
			e := listErr{"retry", []int{1}}
			err := fmt.Errorf("read: %w", e)
			b.ok = !errors.Is(err, e)
		},
		"a skipped comparison cannot panic": func(b *tracer) {
			defer func() { b.ok = recover() == nil }()
			e := detailError{"retry", []int{1}}
			if b.done && errors.Is(e, e) {
				b.count++
			}
			b.count++
		},
		"lookup skips a time after the id differs": func(b *tracer) {
			a := event{1, time.Time{}.Add(time.Second)}
			c := event{2, time.Time{}.Add(2 * time.Second)}
			ctx := context.WithValue(context.Background(), requestKey{a}, 7)
			b.ok = ctx.Value(requestKey{c}) == nil
		},
		"comparison ignores a blank time field": func(b *tracer) {
			type marker struct {
				id int
				_  time.Time
			}
			a := marker{id: 7}
			c := marker{id: 7}
			seen := map[marker]int{a: 3}
			b.ok = a == c
			b.count = seen[c]
		},
		"new context hides an older time key": func(b *tracer) {
			ctx := context.WithValue(context.Background(), requestKey{time.Time{}.Add(time.Second)}, 5)
			ctx = context.WithValue(ctx, requestKey{"user"}, 7)
			b.count, b.ok = ctx.Value(requestKey{"user"}).(int)
		},
		"different kinds skip a time in an error": func(b *tracer) {
			a := detailError{"start", time.Time{}.Add(time.Second)}
			c := detailError{"end", time.Time{}.Add(2 * time.Second)}
			b.ok = !errors.Is(a, c)
		},
	}, func(b *tracer) string {
		return fmt.Sprintf(`Box["ok"] = %s /\ Box["count"] = %d`, scenariotest.Bool(b.ok), b.count)
	})
}
