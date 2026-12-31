// Package samestates holds a race whose two outcomes a checker can take for one
// state. Everystate 0.4.4 to 0.4.12 gave <<23, 33, 17, 29>> and
// <<40, 19, 37, 10>> one fingerprint, dropped the state it met second, and
// passed a rule that state breaks.
package samestates

import "sync"

type table struct {
	mu    sync.Mutex
	sizes [4]int
}

func fresh() *table { return &table{} }

func (t *table) small() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.sizes = [4]int{23, 33, 17, 29}
}

func (t *table) large() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.sizes = [4]int{40, 19, 37, 10}
}
