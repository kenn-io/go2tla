package desk

import (
	"sync"
	"time"
)

// Post has steps with more than one way through them.
type Post struct {
	mu          sync.Mutex
	left, right chan int
	since       time.Time
	mark, other int
	open        map[string]int
	made        map[string]int
	pair        *[2]int
}

func newPost() *Post {
	p := &Post{left: make(chan int), right: make(chan int), since: time.Now(), open: map[string]int{"a": 1, "b": 2, "c": 3, "d": 4, "e": 5, "f": 6}}
	close(p.left)
	close(p.right)
	return p
}

// Either does the same in both cases, and then one thing more.
func (p *Post) Either() {
	select {
	case <-p.left:
		p.mark = 5
	case <-p.right:
		p.mark = 5
	}
	p.other = 1
	p.pause()
}

// Differs leaves something else in each case.
func (p *Post) Differs() {
	select {
	case <-p.left:
		p.mark = 5
	case <-p.right:
		p.mark = 6
	}
	p.pause()
}

// Late does the same however a comparison comes out. No variable has the answer
// after it, but the model of the clock does.
func (p *Post) Late() {
	p.look()
	p.other = 1
	p.pause()
}

func (p *Post) look() {
	if time.Since(p.since) >= time.Hour {
		p.mark = 5
	} else {
		p.mark = 5
	}
}

// Empty takes the entries of a map, which come in any order.
func (p *Post) Empty() {
	for name, n := range p.open {
		p.mark += n
		delete(p.open, name)
	}
	p.pause()
}

// Order gives a place its value on the line of the entry that comes first.
func (p *Post) Order() {
	for _, n := range p.open {
		if n < 6 {
			p.mark = 1
		} else {
			p.mark = 1
			p.other = 2
		}
	}
	p.pause()
}

// Makes makes objects and changes them before anyone else sees them.
func (p *Post) Makes() {
	m := map[string]int{"a": 1, "b": 2}
	m["a"] = 3
	delete(m, "b")
	p.made = m
	pair := new([2]int)
	(*pair)[0] = 7
	(*pair)[1] = 8
	p.pair = pair
	p.other = 1
	p.pause()
}

func (p *Post) pause() {
	p.mu.Lock()
	p.mu.Unlock()
}
