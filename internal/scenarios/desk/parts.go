package desk

import (
	"context"
	"sync"
)

// Shelf has slices that others reach as well.
type Shelf struct {
	mu    sync.Mutex
	items []int
	count int
	deep  struct {
		a struct {
			b struct{ c struct{ d struct{ e []int } } }
		}
	}
	line chan []int
	ctx  context.Context
	flag bool
	row  struct {
		v struct{ mu sync.RWMutex }
	}
}

func newShelf() *Shelf { return &Shelf{items: []int{2}, line: make(chan []int, 2)} }

// Again gives a variable the same slice in each turn, and changes it after that.
func (s *Shelf) Again() {
	for i := range 2 {
		xs := s.items
		s.items[0] = i + 3
		s.mu.Lock()
		s.count += xs[0]
		s.mu.Unlock()
	}
}

// Sends sends one slice twice, and changes it after that.
func (s *Shelf) Sends() {
	s.line <- s.items
	s.line <- s.items
	s.items[0] = 5
	s.pause()
}

// Deep does the same to a slice in a struct in a struct.
func (s *Shelf) Deep() {
	s.deep.a.b.c.d.e = s.items
	s.items[0] = 6
	s.pause()
}

// Before changes a slice first, and hands it on then.
func (s *Shelf) Before() {
	s.items[0] = 7
	s.deep.a.b.c.d.e = s.items
	s.pause()
}

// Makes fills an array of its own.
func (s *Shelf) Makes() {
	xs := make([]int, 2)
	xs[0] = 8
	s.items = xs
	xs[1] = 9
	s.items = append(s.items, 1)
	s.pause()
}

// Lists makes a slice in one line.
func (s *Shelf) Lists() {
	s.items = []int{4, 5}
	s.pause()
}

func (s *Shelf) pause() {
	s.mu.Lock()
	s.mu.Unlock()
}

// Write takes a lock whose place has a field called v.
func (s *Shelf) Write() {
	s.row.v.mu.Lock()
	s.count++
	s.row.v.mu.Unlock()
}

// Carries puts a slice in a context, and changes it after that.
func (s *Shelf) Carries() {
	items := []int{1}
	s.ctx = context.WithValue(context.Background(), "k", items)
	items[0] = 9
	s.pause()
}

// Looks looks twice, and acts on the second look.
func (s *Shelf) Looks() {
	ok := false
	s.mu.Lock()
	if !ok {
		ok = s.flag
	}
	s.mu.Unlock()
	if !ok {
		s.count = 1
	}
}

// Takes gives a parameter a zero, which the function reads again from the shelf.
func (s *Shelf) Takes() {
	s.mu.Lock()
	s.take(0)
}

func (s *Shelf) take(n int) {
	n = s.count
	s.mu.Unlock()
	if n == 0 {
		s.pause()
	}
}

// Drop takes the second item out, in the array that others may hold.
func (s *Shelf) Drop() {
	s.mu.Lock()
	s.items = append(s.items[:1], s.items[2:]...)
	s.mu.Unlock()
}

// Send reads the items under the lock, and sends one of them later.
func (s *Shelf) Send() {
	s.mu.Lock()
	all := s.items
	s.mu.Unlock()
	s.mu.Lock()
	s.count = all[1]
	s.mu.Unlock()
}

// Hand passes a list on that it read under the lock, beside a call that waits.
func (s *Shelf) Hand() { s.count = second(s.snapshot(), s.wait()) }

func (s *Shelf) snapshot() []int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.items
}

func (s *Shelf) wait() int {
	s.mu.Lock()
	s.mu.Unlock()
	return 0
}

func second(list []int, by int) int { return list[1] + by }

// Get waits for a list, and reads the second item.
func (s *Shelf) Get() {
	list := <-s.line
	s.count = list[1]
}

// Give sends the list to somebody who waits for it, and takes an item out then.
func (s *Shelf) Give() {
	s.line <- s.items
	s.Drop()
}

// Peek keeps the first item alone, and later reads past it, in the same array.
func (s *Shelf) Peek() {
	s.mu.Lock()
	view := s.items[:1]
	s.mu.Unlock()
	s.mu.Lock()
	s.count = view[:3][1]
	s.mu.Unlock()
}

// Shrink takes the second item out through a variable that nothing reads after.
func (s *Shelf) Shrink() {
	xs := s.items
	s.mu.Lock()
	xs = append(xs[:1], xs[2:]...)
	s.count = len(xs)
	s.mu.Unlock()
}

// Second reads the second item where it is.
func (s *Shelf) Second() {
	s.mu.Lock()
	s.count = s.items[1]
	s.mu.Unlock()
}

// Widen keeps the first item, and makes its list longer again later.
func (s *Shelf) Widen() {
	s.mu.Lock()
	head := s.items[:1]
	s.mu.Unlock()
	s.mu.Lock()
	head = head[:2]
	s.count = head[1]
	s.mu.Unlock()
}

// Helps has a function take the second item out, which still has its lock when
// the step ends.
func (s *Shelf) Helps() { s.take2(s.items) }

func (s *Shelf) take2(xs []int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	xs = append(xs[:1], xs[2:]...)
	s.count = len(xs)
}
