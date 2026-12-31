// Package stepwords holds a struct with a field of each kind, whose changes a
// counterexample's steps have to say in Go's words.
package stepwords

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

var errClosed = errors.New("closed")

type job struct {
	id   int
	next *job
}

type inner struct {
	pair [2]int
	name string
}

type desk struct {
	mu    sync.Mutex
	rw    sync.RWMutex
	hits  atomic.Int64
	open  atomic.Bool
	ids   []int
	old   []int
	count map[string]int
	named map[string][]int
	byID  map[int]*job
	calls chan int
	first *job
	in    inner
	any   any
	err   error
	run   func()
	at    time.Time
	wait  time.Duration
	big   int64
	done  bool
}

func (d *desk) appends() {
	d.mu.Lock()
	d.ids = append(d.ids, 6)
	d.mu.Unlock()
	d.mu.Lock()
	d.old = d.ids[1:]
	d.mu.Unlock()
}

func (d *desk) sets() {
	d.mu.Lock()
	d.ids[0] = 9
	d.mu.Unlock()
}

func (d *desk) link() {
	a := &job{id: 1}
	b := &job{id: 2, next: a}
	d.mu.Lock()
	d.first = b
	d.mu.Unlock()
	d.mu.Lock()
	a.next = b
	d.first = nil
	d.mu.Unlock()
}

func (d *desk) tally() {
	d.mu.Lock()
	d.count["a"]++
	d.byID[1] = &job{id: 7}
	d.mu.Unlock()
	d.mu.Lock()
	delete(d.count, "a")
	d.mu.Unlock()
}

func (d *desk) send() {
	d.calls <- 3
	close(d.calls)
}

func (d *desk) receive() {
	n, ok := <-d.calls
	d.mu.Lock()
	d.in.pair[0], d.done = n, ok
	d.mu.Unlock()
}

func (d *desk) values() {
	d.mu.Lock()
	d.in.pair[1] = 4
	d.any = d.in
	d.err = errClosed
	d.at = time.Unix(1000, 0)
	d.wait = 90 * time.Second
	d.big = 5_000_000_000
	d.run = func() { d.done = true }
	d.mu.Unlock()
	d.mu.Lock()
	d.any = 3
	d.err = fmt.Errorf("desk: %w", errClosed)
	d.wait -= time.Minute
	d.big++
	d.mu.Unlock()
}

func (d *desk) atomics() {
	d.hits.Add(2)
	d.open.Store(true)
}

func (d *desk) reads() {
	d.rw.RLock()
	defer d.rw.RUnlock()
	d.done = d.open.Load()
}

func (d *desk) writes() {
	d.rw.Lock()
	d.rw.Unlock()
}

func (d *desk) capture() {
	n := 1
	add := func() { n++ }
	d.mu.Lock()
	add()
	d.mu.Unlock()
	d.mu.Lock()
	d.done = n == 2
	d.mu.Unlock()
}

// split reads the count, lets go of the lock inside the statement, and writes
// back what it read.
func (d *desk) split() {
	d.in.pair[0] = d.in.pair[0] + d.locked()
	d.mu.Lock()
	d.done = true
	d.mu.Unlock()
}

func (d *desk) locked() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return 1
}

const long = "a text that goes on for much longer than anyone would want to read in one line of a counterexample, and then ends with the part that matters: "

func (d *desk) rename() {
	d.mu.Lock()
	d.in.name = long + "one"
	d.mu.Unlock()
	d.mu.Lock()
	d.in.name = long + "two"
	d.mu.Unlock()
}

// labels is a table the package only reads.
var labels = map[string]string{"s": "small"}

// share gives two fields one new array, and own gives each its own.
func (d *desk) share() {
	ids := []int{1}
	d.mu.Lock()
	d.old, d.ids = ids, ids
	d.mu.Unlock()
}

func (d *desk) own() {
	d.mu.Lock()
	d.old, d.ids = []int{1}, []int{1}
	d.mu.Unlock()
}

// bump changes its parameter before its first synchronization point.
func (d *desk) bump(n int) (sum int) {
	n++
	sum = n + 1
	d.mu.Lock()
	d.in.pair[0] = sum
	d.mu.Unlock()
	return sum
}

func (d *desk) bumps() { d.bump(1) }

func (d *desk) inMap() {
	d.mu.Lock()
	d.named = map[string][]int{"a": {1}}
	d.mu.Unlock()
	d.mu.Lock()
	d.named["a"][0]++
	d.mu.Unlock()
}

// shift moves a slice on and writes what it had into the new place.
func (d *desk) shift() {
	d.mu.Lock()
	d.ids = []int{1, 2}[:1]
	d.mu.Unlock()
	d.mu.Lock()
	d.ids = d.ids[1:2]
	d.ids[0] = 1
	d.mu.Unlock()
}

func (d *desk) captureTwo() {
	a, b := 1, 2
	add := func() { a++; b += 2 }
	d.mu.Lock()
	add()
	d.mu.Unlock()
}

func (d *desk) label() {
	d.mu.Lock()
	d.in.name = labels["s"]
	d.mu.Unlock()
}

// boxed keeps a slice in an interface and in a variable.
func (d *desk) boxed() {
	ids := []int{1}
	d.mu.Lock()
	d.any = ids
	d.mu.Unlock()
	d.mu.Lock()
	ids[0] = 2
	d.mu.Unlock()
}

// raise is given the address of a field, which the check reads as another name
// for the place.
func raise(d *desk, in *inner, by int) {
	d.mu.Lock()
	in.pair[0] = in.pair[0] + by
	d.mu.Unlock()
}

func (d *desk) raises() { raise(d, &d.in, 2) }

func (d *desk) none(j *job) {
	d.mu.Lock()
	d.first = j
	d.mu.Unlock()
}

func (d *desk) givesNil() { d.none(nil) }

// fill writes into the slice it is given before its first synchronization
// point.
func (d *desk) fill(ids []int) {
	ids[0] = 2
	d.mu.Lock()
	d.ids = ids
	d.mu.Unlock()
}

func (d *desk) fills() { d.fill([]int{1}) }

// look only reads a slice that was there before.
func (d *desk) look(ids []int) {
	d.mu.Lock()
	d.done = ids[0] == 5
	d.mu.Unlock()
}

func (d *desk) looks() { d.look(d.ids) }

func (d *desk) keep(ids []int, n int) { d.done = ids[0] == n }

// later defers a call that keeps a slice whose element changes after.
func (d *desk) later() {
	ids := []int{1}
	defer d.keep(ids, d.in.pair[0]+3)
	ids[0] = 2
	d.mu.Lock()
	d.mu.Unlock()
}
