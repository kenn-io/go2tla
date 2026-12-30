// Package errgroups holds the fixtures for errgroup.Group in a scenario
// check.
package errgroups

import (
	"context"
	"errors"
	"sync"

	"golang.org/x/sync/errgroup"
)

var (
	errFail  = errors.New("fail")
	errLater = errors.New("later")
)

type batch struct {
	mu     sync.Mutex
	n      int
	active int
	peak   int
	err    error
	failed bool
	done   bool
}

func fresh() *batch { return &batch{} }

func (b *batch) count() error {
	b.mu.Lock()
	b.n++
	b.mu.Unlock()
	return nil
}

// both runs two functions in a group and waits for them.
func (b *batch) both() {
	var g errgroup.Group
	g.Go(b.count)
	g.Go(b.count)
	b.err = g.Wait()
	b.failed = b.err == errFail
	b.done = true
}

// noWait starts two and does not wait.
func (b *batch) noWait() {
	var g errgroup.Group
	g.Go(b.count)
	g.Go(b.count)
	b.done = true
}

// failing runs one function that fails and one that does not.
func (b *batch) failing() {
	var g errgroup.Group
	g.Go(func() error { return errFail })
	g.Go(b.count)
	b.err = g.Wait()
	b.failed = b.err == errFail
	b.done = true
}

// work counts itself in and out, and keeps the most that ran at once.
func (b *batch) work() error {
	b.mu.Lock()
	b.active++
	if b.active > b.peak {
		b.peak = b.active
	}
	b.mu.Unlock()
	b.mu.Lock()
	b.active--
	b.mu.Unlock()
	return nil
}

// limited runs two at most one at a time.
func (b *batch) limited() {
	var g errgroup.Group
	g.SetLimit(1)
	g.Go(b.work)
	g.Go(b.work)
	b.err = g.Wait()
	b.failed = b.err == errFail
	b.done = true
}

// unlimited runs two with no limit.
func (b *batch) unlimited() {
	var g errgroup.Group
	g.Go(b.work)
	g.Go(b.work)
	b.err = g.Wait()
	b.failed = b.err == errFail
	b.done = true
}

// tried uses TryGo.
func (b *batch) tried() {
	var g errgroup.Group
	g.TryGo(b.count)
	b.err = g.Wait()
}

// withContext makes a group with a context.
func (b *batch) withContext() {
	g, _ := errgroup.WithContext(context.Background())
	g.Go(b.count)
	b.err = g.Wait()
}

// relimited changes the limit while a function of the group runs.
func (b *batch) relimited() {
	var g errgroup.Group
	g.Go(b.count)
	g.SetLimit(1)
	b.err = g.Wait()
}

// pointed makes its group with &errgroup.Group{}.
func (b *batch) pointed() {
	g := &errgroup.Group{}
	g.Go(b.count)
	g.Go(b.count)
	b.err = g.Wait()
	b.done = true
}

// failTwice waits for one failure, then has another: Wait keeps the first.
func (b *batch) failTwice() {
	var g errgroup.Group
	g.Go(func() error { return errFail })
	_ = g.Wait()
	g.Go(func() error { return errLater })
	b.err = g.Wait()
	b.failed = b.err == errFail
	b.done = true
}
