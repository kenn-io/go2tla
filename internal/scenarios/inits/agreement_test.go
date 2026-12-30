package inits

import (
	"fmt"
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func TestInitializersAgreeWithGo(t *testing.T) {
	before := delivered.n
	t.Cleanup(func() { delivered.n = before })
	scenariotest.AsGo(t, fresh, map[string]func(*box){
		"init and the caller share a closure": func(b *box) {
			deliver()
			b.out = delivered.n
		},
		"an initializer writes through an alias": func(b *box) {
			b.out = quota.n
		},
		"a helper changes what an error points to": func(b *box) {
			if p, ok := issue.(*problem); ok {
				b.out = p.code
			}
		},
		"an initializer reads a later variable before init changes it": func(b *box) {
			b.out = plusTwo(pending) - beforeInit
		},
		"only init calls the function variable": func(b *box) {
			b.out = hookCount
		},
		"registration and init both follow file order": func(b *box) {
			b.out = 100*registrations + order
		},
		"two calls return distinct pairs of aliases": func(b *box) {
			if left == right && owned == shared && left != owned {
				b.out = left.n + owned.n
			}
		},
	}, func(b *box) string {
		return fmt.Sprintf(`Box["out"] = %d`, b.out)
	})
}
