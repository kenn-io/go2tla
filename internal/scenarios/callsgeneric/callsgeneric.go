// Package callsgeneric holds the fixture for a callback that asks an
// error for its text, where the only error type of the package is
// generic: an instance of it may be the error the callback is given.
package callsgeneric

import (
	"sync"

	"go.kenn.io/go2tla/internal/scenarios/callsany/rows"
)

// rendered counts the times a failure was turned into text.
var rendered int

type failure[T any] struct{ v T }

func (f failure[T]) Error() string {
	rendered++
	return "failed"
}

type box struct {
	mu    sync.Mutex
	store *rows.Store
	n     int
}

func fresh() *box { return &box{store: rows.Open()} }

// reportRendered gives Report a failure of the package and a literal
// that asks each error Report passes it for its text.
func (b *box) reportRendered() {
	b.mu.Lock()
	b.store.Report(failure[int]{}, func(name string, e error) { _ = e.Error() })
	b.n = rendered
	b.mu.Unlock()
}
