// Package reached holds a shelf that two callers take items from, for checks
// that name the states they have to come to.
package reached

import (
	"fmt"
	"math"
	"strconv"
	"sync"
	"time"
)

type shelf struct {
	mu   sync.Mutex
	left int
}

// reserve takes one item. It reports false when none is left.
func (s *shelf) reserve() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.left == 0 {
		return false
	}
	s.left--
	return true
}

// reserveRelocked lets go of the lock between the look and the write.
func (s *shelf) reserveRelocked() bool {
	s.mu.Lock()
	left := s.left
	s.mu.Unlock()
	if left == 0 {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.left--
	return true
}

// receipt is what a caller that got an item keeps.
type receipt struct{ buyer string }

// sale is a shelf and what each caller was told.
type sale struct {
	shelf    *shelf
	ann, bob bool
	receipt  *receipt
	asked    int
	wait     time.Duration
	note     string
	price    int64
}

func (s *sale) annBuys() {
	if s.shelf.reserve() {
		s.ann = true
		s.receipt = &receipt{buyer: "Ann"}
	}
}

func (s *sale) bobBuys() { s.bob = s.shelf.reserve() }

func (s *sale) annRelocked() { s.ann = s.shelf.reserveRelocked() }
func (s *sale) bobRelocked() { s.bob = s.shelf.reserveRelocked() }

// order keeps a quantity of whole pairs.
func (s *sale) order(quantity string) {
	n, err := strconv.Atoi(quantity)
	if err == nil && n > 0 && n%2 == 0 {
		s.asked = n
	}
}

// crash writes through a pointer that is nil until someone buys.
func (s *sale) crash() { s.receipt.buyer = "nobody" }

// stuck takes the lock twice.
func (s *sale) stuck() { s.shelf.mu.Lock(); s.shelf.mu.Lock() }

// long runs more instructions than one step may.
func (s *sale) long() {
	for i := 0; i < 5000; i++ {
		s.asked = i
	}
}

// describe keeps a text the check does not know.
func (s *sale) describe() {
	s.shelf.mu.Lock()
	var held any = s.wait
	s.note = fmt.Sprint(held)
	s.shelf.mu.Unlock()
}

// tally counts one past the largest number of 32 bits, and names none past it.
func (s *sale) tally() { s.asked = math.MaxInt32; s.asked++ }

// raise sets a price past 32 bits.
func (s *sale) raise() { s.price = 5_000_000_000 }
