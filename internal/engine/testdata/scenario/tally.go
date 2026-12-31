// Package scenario is a fixture for a scenario whose functions a test names,
// as it has to for code the test binary does not build.
package scenario

import "sync"

type tally struct {
	mu sync.Mutex
	n  int
}
