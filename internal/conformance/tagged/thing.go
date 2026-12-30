//go:build conformancetag

package tagged

import "sync"

type thing struct {
	mu sync.Mutex
	n  int
}
