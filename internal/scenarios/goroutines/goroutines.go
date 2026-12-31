// Package goroutines holds the fixtures for go statements in a scenario
// check.
package goroutines

import (
	"sync"
	"sync/atomic"
	"time"
)

type box struct {
	mu    sync.Mutex
	n     int
	jobs  chan int
	done  chan bool
	ticks chan bool
	total int
	ready bool
}

func fresh() *box {
	return &box{jobs: make(chan int), done: make(chan bool), ticks: make(chan bool, 4)}
}

// add counts one under the lock.
func (b *box) add() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.n++
}

// addRacy counts one in two steps: a read, and a write after the lock.
func (b *box) addRacy() {
	b.mu.Lock()
	v := b.n
	b.mu.Unlock()
	b.mu.Lock()
	b.n = v + 1
	b.mu.Unlock()
}

// twice starts two goroutines that each add one, and waits for both.
func (b *box) twice() {
	go b.addAndTell()
	go b.addAndTell()
	<-b.done
	<-b.done
}

func (b *box) addAndTell() {
	b.add()
	b.done <- true
}

// twiceRacy is twice with the racy add.
func (b *box) twiceRacy() {
	go func() {
		b.addRacy()
		b.done <- true
	}()
	go func() {
		b.addRacy()
		b.done <- true
	}()
	<-b.done
	<-b.done
}

// pool starts three workers that add up the jobs, sends them three jobs,
// closes the channel, and waits for every worker.
func (b *box) pool() {
	for range 3 {
		go b.worker()
	}
	for i := 1; i <= 3; i++ {
		b.jobs <- i
	}
	close(b.jobs)
	for range 3 {
		<-b.done
	}
}

func (b *box) worker() {
	for j := range b.jobs {
		b.mu.Lock()
		b.total += j
		b.mu.Unlock()
	}
	b.done <- true
}

// given passes each goroutine its own value, through a loop's variable.
func (b *box) given() {
	for i := 1; i <= 2; i++ {
		go func() {
			b.mu.Lock()
			b.total += i
			b.mu.Unlock()
			b.done <- true
		}()
	}
	<-b.done
	<-b.done
}

// background is made by a constructor that starts a goroutine.
func background() *box {
	b := fresh()
	go b.serve()
	return b
}

func (b *box) serve() {
	b.mu.Lock()
	b.ready = true
	b.mu.Unlock()
	b.done <- true
}

func (b *box) waitReady() { <-b.done }

// tooMany starts more goroutines than a check follows.
func (b *box) tooMany() {
	for range 5 {
		go b.add()
	}
}

// writesBack assigns to a variable of the function that started it, which
// reads it once the goroutine says it is done.
func (b *box) writesBack() {
	n := 0
	go func() {
		n = 1
		b.done <- true
	}()
	<-b.done
	b.n = n
}

// leaves starts a goroutine that waits for good, and returns.
func (b *box) leaves() {
	go b.waitReady()
	b.mu.Lock()
	b.n = 1
	b.mu.Unlock()
}

// worker is a package function a go statement starts.
func addOne(b *box) {
	b.add()
	b.done <- true
}

func (b *box) plainFunction() {
	go addOne(b)
	go addOne(b)
	<-b.done
	<-b.done
}

// gate is a box whose goroutines wait on a condition.
type gate struct {
	mu     sync.Mutex
	cond   *sync.Cond
	open   bool
	passed int
	done   chan bool
}

func closedGate() *gate {
	g := &gate{done: make(chan bool)}
	g.cond = sync.NewCond(&g.mu)
	return g
}

// pass waits until the gate is open.
func (g *gate) pass() {
	g.mu.Lock()
	for !g.open {
		g.cond.Wait()
	}
	g.passed++
	g.mu.Unlock()
	g.done <- true
}

// openAll starts two waiters from one go statement, opens the gate for
// all of them, and waits for both.
func (g *gate) openAll() {
	for range 2 {
		go g.pass()
	}
	g.mu.Lock()
	g.open = true
	g.cond.Broadcast()
	g.mu.Unlock()
	<-g.done
	<-g.done
}

// openOne wakes one waiter only, once both wait.
func (g *gate) openOne() {
	for range 2 {
		go g.waitOnce()
	}
	<-g.done
	<-g.done
	g.mu.Lock()
	g.cond.Signal()
	g.mu.Unlock()
	<-g.done
	<-g.done
}

// waitOnce says it waits, and waits for one wake.
func (g *gate) waitOnce() {
	g.mu.Lock()
	g.done <- true
	g.cond.Wait()
	g.mu.Unlock()
	g.done <- true
}

// child gives the box, and counts that it was asked.
func (b *box) child() *box {
	b.mu.Lock()
	b.total++
	b.mu.Unlock()
	return b
}

func (b *box) throughChild() {
	go b.child().addAndTell()
	<-b.done
}

// work is what a stub stands in for.
func (b *box) work() {
	b.add()
	b.done <- true
}

func (b *box) stubbedWork() {
	go b.work()
	<-b.done
}

type item struct{ v int }

// made sends an object each goroutine makes.
func (b *box) made(out chan *item) {
	out <- &item{v: 1}
}

// twoMade has two goroutines of one go statement make an object each.
func (b *box) twoMade() {
	out := make(chan *item)
	for range 2 {
		go b.made(out)
	}
	x := <-out
	y := <-out
	b.ready = x != y
}

// fieldWrite writes a field of a struct it captured, which the function
// that started it reads once the goroutine says it is done.
func (b *box) fieldWrite() {
	var it item
	go func() {
		it.v = 1
		b.done <- true
	}()
	<-b.done
	b.n = it.v
}

// Getter is an interface a goroutine is started on.
type Getter interface{ Get() }

type holderOf struct{ g Getter }

func (h *holderOf) startGet() { go h.g.Get() }

func (b *box) setsLocal() {
	go func() {
		time.Local = nil
	}()
}

// localCounter has two goroutines count under a local lock they capture.
// The send inside is a point where another goroutine could run.
func (b *box) localCounter() {
	var mu sync.Mutex
	for range 2 {
		go func() {
			mu.Lock()
			v := b.n
			b.ticks <- true
			b.n = v + 1
			mu.Unlock()
			b.done <- true
		}()
	}
	<-b.done
	<-b.done
}

// unlockedCounter counts the same way with no lock.
func (b *box) unlockedCounter() {
	for range 2 {
		go func() {
			v := b.n
			b.ticks <- true
			b.n = v + 1
			b.done <- true
		}()
	}
	<-b.done
	<-b.done
}

// parentAndChild count under one lock the function and its goroutine
// share.
func (b *box) parentAndChild() {
	var mu sync.Mutex
	go func() {
		mu.Lock()
		v := b.n
		b.ticks <- true
		b.n = v + 1
		mu.Unlock()
		b.done <- true
	}()
	mu.Lock()
	v := b.n
	b.ticks <- true
	b.n = v + 1
	mu.Unlock()
	<-b.done
}

// parentUnlocked counts in the function without the lock its goroutine
// takes.
func (b *box) parentUnlocked() {
	var mu sync.Mutex
	go func() {
		mu.Lock()
		v := b.n
		b.ticks <- true
		b.n = v + 1
		mu.Unlock()
		b.done <- true
	}()
	v := b.n
	b.ticks <- true
	b.n = v + 1
	<-b.done
}

// stored has a goroutine store into a captured counter with an atomic
// function, and reads it once the goroutine says it is done.
func (b *box) stored() {
	var n int64
	go func() {
		atomic.StoreInt64(&n, 1)
		b.done <- true
	}()
	<-b.done
	b.n = int(atomic.LoadInt64(&n))
}

// ranged starts a goroutine for each value, which reads its turn's.
func (b *box) ranged() {
	for _, v := range []int{1, 2} {
		go func() {
			b.mu.Lock()
			b.total += v
			b.mu.Unlock()
			b.done <- true
		}()
	}
	<-b.done
	<-b.done
}

// named captures its named result.
func (b *box) named() (r int) {
	go func() { b.n = r }()
	return 1
}

func (b *box) callsNamed() { b.named() }

// Flusher has a fake, memFlusher, and a production type, tickFlusher,
// whose Flush starts a goroutine that calls code the check cannot read.
type Flusher interface{ Flush(b *box) }

type memFlusher struct{ seen int }

func (m *memFlusher) Flush(b *box) {
	b.mu.Lock()
	b.n++
	b.mu.Unlock()
}

type tickFlusher struct{ seen int }

func (t *tickFlusher) Flush(b *box) {
	go func() {
		env := time.After(0)
		_ = env
		b.done <- true
	}()
}

type flushing struct {
	b *box
	f Flusher
}

func withFake() *flushing { return &flushing{b: fresh(), f: &memFlusher{}} }
func withTick() *flushing { return &flushing{b: fresh(), f: &tickFlusher{}} }

func (f *flushing) flush() { f.f.Flush(f.b) }

// nested starts a goroutine that starts another, which reads the first's
// parameter.
func (b *box) nested() {
	go func(k int) {
		go func() {
			b.mu.Lock()
			b.n = k
			b.mu.Unlock()
			b.done <- true
		}()
	}(5)
	<-b.done
}

// noPost captures the variable of a for loop with no post statement.
func (b *box) noPost() {
	for i := 0; i < 2; {
		go func() { b.n = i }()
		i++
	}
}

// deferredParameter captures a parameter of a deferred literal.
func (b *box) deferredParameter() {
	defer func(n int) {
		go func() { b.n = n }()
	}(1)
}

// deepFlusher's Flush starts a goroutine that starts another, which calls
// code the check cannot read.
type deepFlusher struct{ seen int }

func (d *deepFlusher) Flush(b *box) {
	go func() {
		go func() {
			env := time.After(0)
			_ = env
		}()
	}()
}

func withDeep() *flushing { return &flushing{b: fresh(), f: &deepFlusher{}} }

// allowed is a call inside the condition a goroutine is given.
func (b *box) allowed() bool { return true }

// gated starts a goroutine with a condition read through && and a call,
// as its last statement.
func (b *box) gated() {
	go b.report(b.ready && b.allowed())
}

// collect waits for two reports and keeps the count.
func (b *box) collect() {
	<-b.done
	<-b.done
	b.mu.Lock()
	b.total = b.n
	b.mu.Unlock()
}

func readyBox() *box {
	b := fresh()
	b.ready = true
	return b
}

// report counts one when it is told to.
func (b *box) report(ok bool) {
	if ok {
		b.mu.Lock()
		b.n++
		b.mu.Unlock()
	}
	b.done <- true
}

// relay starts two goroutines that each add two and tell.
func (b *box) relay() {
	for range 2 {
		go func() {
			b.add()
			b.ticks <- true
			b.add()
			b.ticks <- true
		}()
	}
}
