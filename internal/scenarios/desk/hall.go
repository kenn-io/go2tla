package desk

import "sync"

// A step can start at a line of one file and change something at the same line of
// another, whose name is the end of the first one's. See own_hall.go.
var _ sync.Mutex

func (h *Hall) fill() {
	h.code = 3
	h.count = 5
}
