package callees

import (
	"sync"
	"time"
)

type pool struct {
	mu sync.Mutex
	n  int
}

// grow adds to the pool, then starts a fill. The fill may run this
// package's code, so a model has to say what the go statement starts.
func (p *pool) grow() {
	p.mu.Lock()
	p.n++
	p.mu.Unlock()
	go p.fill()
	go time.Sleep(time.Millisecond)
}

func (p *pool) fill() {
	p.mu.Lock()
	p.n--
	p.mu.Unlock()
}
