package recovers

import (
	"fmt"
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func TestRecoverOrderAgreesWithGo(t *testing.T) {
	scenariotest.AsGo(t, fresh, map[string]func(*box){
		"only the first direct recover gets the panic": func(b *box) {
			defer func() {
				if recover() == nil {
					b.out = b.out*10 + 3
				}
			}()
			defer func() {
				if recover() != nil {
					b.out = b.out*10 + 2
				}
			}()
			defer func() { b.out = 1 }()
			panic("stop")
		},
		"an indirect recover leaves the panic for the next defer": func(b *box) {
			defer b.stopPanic()
			defer func() {
				b.keep()
				if b.got == nil {
					b.n++
				}
			}()
			b.out = b.next.n
		},
	}, func(b *box) string {
		return fmt.Sprintf(`Box["n"] = %d /\ Box["out"] = %d`, b.n, b.out)
	})
}
