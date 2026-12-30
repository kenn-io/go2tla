package packagesync

import (
	"fmt"
	"sync"
	"testing"

	"golang.org/x/sync/errgroup"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func TestPackageSyncAgreeWithGo(t *testing.T) {
	t.Cleanup(func() {
		configure = sync.Once{}
		configured = 0
		workers = errgroup.Group{}
	})
	scenariotest.AsGo(t, fresh, map[string]func(*box){
		"changing the guarded value does not reset Once": func(b *box) {
			b.setup()
			b.setupEach()
			b.setup()
		},
		"reuse the group after the first wait": func(b *box) {
			b.waited()
			first := b.n
			b.n = 0
			b.waited()
			b.n += first
		},
		"wait returns the worker's error after its write": (*box).failed,
	}, func(b *box) string {
		return fmt.Sprintf(`Box["n"] = %d`, b.n)
	})
}
