package desk

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// Store makes objects of the kinds the check has a form of its own for.
type Store struct {
	mu    sync.Mutex
	stop  func()
	value func() int
	timer *time.Timer
	ctx   context.Context
	end   context.CancelFunc
	line  chan int
	err   error
	left  int
	wait  time.Duration
}

func emptyStore() *Store { return &Store{} }

var errGone = errors.New("gone")

func (s *Store) once() func() {
	s.left++
	return sync.OnceFunc(func() { s.left = 0 })
}

// Fill makes one of each.
func (s *Store) Fill() {
	s.mu.Lock()
	s.stop = s.once()
	s.value = sync.OnceValue(func() int { return 4 })
	s.mu.Unlock()
	s.mu.Lock()
	s.timer = time.AfterFunc(time.Second, func() { s.left = 0 })
	s.mu.Unlock()
	s.mu.Lock()
	s.ctx, s.end = context.WithCancel(context.Background())
	s.line = make(chan int, 1)
	s.err = fmt.Errorf("no store: %w", errGone)
	s.mu.Unlock()
}

// Uses runs one that gives two results, once.
func (s *Store) Uses() {
	open := sync.OnceValues(func() (time.Duration, error) { return 4 * time.Second, errGone })
	s.mu.Lock()
	long, err := open()
	s.wait, s.err = long, err
	s.mu.Unlock()
}

// Marks has a map whose keys are the names the model gives the parts of a
// function that sync.OnceFunc made.
type Marks struct {
	mu sync.Mutex
	at map[string]int
}

func newMarks() *Marks { return &Marks{at: map[string]int{"o": 0, "r": 4}} }

// Moves changes both entries.
func (m *Marks) Moves() {
	m.mu.Lock()
	m.at["o"], m.at["r"] = 1, 5
	m.mu.Unlock()
}
