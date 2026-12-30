// Package packagesync holds the fixtures for a sync.Once, a sync.WaitGroup
// and an errgroup.Group declared as package variables.
package packagesync

import (
	"errors"
	"sync"

	"golang.org/x/sync/errgroup"
)

var (
	// configure runs its setup once for every caller.
	configure  sync.Once
	configured int

	// pending waits for the goroutines the package starts.
	pending sync.WaitGroup

	// workers runs functions and waits for them.
	workers errgroup.Group

	// guarded wraps a Once with what it guards, as a struct with no name.
	guarded = struct {
		once sync.Once
		n    int
	}{}
)

type box struct{ n int }

func fresh() *box { return &box{} }

// setup configures once.
func (b *box) setup() {
	configure.Do(func() { configured++ })
	b.n = configured
}

// setupEach configures every time, with no Once.
func (b *box) setupEach() {
	configured++
	b.n = configured
}

// waited waits for a goroutine through a package WaitGroup.
func (b *box) waited() {
	pending.Add(1)
	go func() {
		defer pending.Done()
		b.n = 7
	}()
	pending.Wait()
}

// notWaited starts the goroutine and does not wait.
func (b *box) notWaited() {
	pending.Add(1)
	go func() {
		defer pending.Done()
		b.n = 7
	}()
}

// grouped runs a function through a package errgroup and waits.
func (b *box) grouped() {
	workers.Go(func() error {
		b.n = 7
		return nil
	})
	_ = workers.Wait()
}

// failed counts the error after the worker has set the count.
func (b *box) failed() {
	workers.Go(func() error {
		b.n = 3
		return errors.New("failed")
	})
	if workers.Wait() != nil {
		b.n++
	}
}

// notGrouped runs it and does not wait.
func (b *box) notGrouped() {
	workers.Go(func() error {
		b.n = 7
		return nil
	})
}

// wrapped configures once through the Once of a struct with no name.
func (b *box) wrapped() {
	guarded.once.Do(func() { guarded.n++ })
	b.n = guarded.n
}
