package freshvalues

import (
	"fmt"
	"testing"

	"go.kenn.io/go2tla/internal/scenarios/freshvalues/lib"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func (b *box) mark(digit int) int {
	*b.counts = *b.counts*10 + digit
	return digit
}

func TestFreshLiteralsAgreeWithGo(t *testing.T) {
	scenariotest.AsGo(t, fresh, map[string]func(*box){
		"fields run in source order beside a captured logger": func(b *box) {
			logger := b.logger
			b.cache = lib.NewCache(lib.Factory{
				Strict: b.mark(1) > 0,
				Logger: logger,
				Name:   "abc"[:b.mark(2)],
			})
		},
		"fields run before the next argument with explicit nils": func(b *box) {
			b.cache = lib.NewCacheWithSize(lib.Factory{
				Counts: nil,
				Strict: b.mark(3) > 0,
				Store:  nil,
			}, b.mark(4))
		},
	}, func(b *box) string {
		return fmt.Sprintf(`goHeap[Box["counts"]].var = %d`, *b.counts)
	})
}
