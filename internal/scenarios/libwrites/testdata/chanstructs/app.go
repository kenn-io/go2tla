// Package app holds scenarios that call helper, which gives the library
// structs that hold the scenario's channel.
package app

import (
	"example.com/dep"

	"app/helper"
)

type box struct {
	n    int
	done bool
	ch   chan int
}

func fresh() *box {
	ch := make(chan int, 1)
	ch <- 7
	return &box{ch: ch}
}

func (s *box) left() int {
	select {
	case <-s.ch:
		return 1
	default:
		return 0
	}
}

func (s *box) drain() { helper.Drain(dep.Events{Ch: s.ch}); s.n = s.left(); s.done = true }
func (s *box) drainGeneric() {
	helper.DrainGeneric(dep.Events{Ch: s.ch})
	s.n = s.left()
	s.done = true
}
func (s *box) counted() { helper.Counted(dep.Tally{N: 1}); s.n = s.left(); s.done = true }
func (s *box) direct()  { dep.Consume(dep.Events{Ch: s.ch}); s.n = s.left(); s.done = true }
