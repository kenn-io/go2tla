package library

import (
	"fmt"
	"testing"
	"time"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func TestAddingADurationAgreesWithGo(t *testing.T) {
	scenariotest.AsGo(t, fresh, map[string]func(*box){
		"zero constant": func(b *box) {
			b.ok = b.when.Add(0).IsZero()
		},
		"configured zero": func(b *box) {
			d := time.Duration(b.n)
			b.ok = b.when.Add(d).IsZero()
		},
		"configured delay": func(b *box) {
			b.n = 1
			b.ok = b.when.Add(time.Duration(b.n)).IsZero()
		},
		"negative constant": func(b *box) {
			b.ok = b.when.Add(-time.Second).IsZero()
		},
	}, func(b *box) string {
		return fmt.Sprintf(`Box["ok"] = %s`, scenariotest.Bool(b.ok))
	})
}
