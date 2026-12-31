// Package oneway holds code whose conditions a check can see go only one way.
package oneway

import (
	"errors"
	"sync"

	lru "github.com/hashicorp/golang-lru/v2"
)

type shelf struct {
	mu   sync.Mutex
	left int
}

// Setup alone runs this condition.
func newShelf(left int) *shelf {
	if left < 0 {
		left = 0
	}
	return &shelf{left: left}
}

func (s *shelf) reserve() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.left == 0 {
		return false
	}
	s.left--
	return true
}

type sale struct {
	shelf    *shelf
	ann, bob bool
	big      int
}

// Each caller goes one way, and the two go both.
func (s *sale) order(n int) {
	if n >= 10 {
		s.big++
	}
}

var errSoldOut = errors.New("sold out")

func pay(price int) error {
	if price > 100 {
		return errSoldOut
	}
	return nil
}

func (s *sale) checkout(price int) {
	err := pay(price)
	if err != nil {
		if errors.Is(err, errSoldOut) {
			s.big = 0
		}
		return
	}
	if err == nil && price > 50 {
		s.big = price
	}
}

type kind int

const (
	small kind = iota
	large
)

func (s *sale) sort(k, own kind) {
	switch k {
	case small:
		s.big = 1
	case large:
		s.big = 2
	}
	switch k {
	case own:
		s.big = 3
	}
}

func (s *sale) unlimited() {
	const limited = false
	for i := 0; i < 2; i++ {
		if limited {
			s.big = i
		}
	}
}

type recent struct{ cache *lru.Cache[int, int] }

func (r *recent) add(n int) {
	r.cache.Add(n, n)
}

type refusal struct{ price int }

func (r *refusal) Error() string { return "no refund" }

func refuse(price int) *refusal { return nil }

func (s *sale) refund(price int) {
	if r := refuse(price); r != nil {
		s.big = r.price
	}
}
