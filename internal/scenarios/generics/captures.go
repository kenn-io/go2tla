package generics

import (
	"net/netip"
	"slices"
	"sync"
)

func makeCounter[T ~int](x T) func() int {
	return func() int { x++; return int(x) }
}

func intCounter(x int) func() int { return func() int { x++; return x } }

type count int

func (s *service) counters() {
	f := makeCounter(1)
	g := makeCounter[count](1)
	s.got = f() + g() + f()
}

func (s *service) concreteCounters() {
	f := intCounter(1)
	g := intCounter(1)
	s.got = f() + g() + f()
}

func (s *service) singleCounter() {
	f := makeCounter(1)
	s.got = f() + f() + f()
}

func viaWorker[T any](v T) T {
	var result T
	var wg sync.WaitGroup
	wg.Go(func() { result = v })
	wg.Wait()
	return result
}

func (s *service) workers() {
	n := viaWorker(7)
	if viaWorker("yes") == "yes" {
		s.got = n
	}
}

func runWorker[T any](v T, fn func(T)) {
	var wg sync.WaitGroup
	wg.Go(func() { fn(v) })
	wg.Wait()
}

func (s *service) callbackWorker() {
	runWorker[int](7, func(v int) { s.got = v })
}

func forwardWorker[T any](v T, fn func(T)) { runWorker(v, fn) }

func (s *service) forwardedWorker() {
	forwardWorker(7, func(v int) { s.got = v })
}

func (s *service) workerControl() {
	forwardWorker(8, func(v int) { s.got = v })
}

func sortedCounter[T ~int](x T, addrs []netip.Addr) func() int {
	slices.SortFunc(addrs, netip.Addr.Compare)
	return func() int { x++; return int(x) }
}

func (s *service) sorted() {
	f := sortedCounter(5, []netip.Addr{{}, {}})
	f()
	s.got = f()
}

func (s *service) sortedControl() {
	f := sortedCounter(5, []netip.Addr{{}, {}})
	s.got = f()
}
