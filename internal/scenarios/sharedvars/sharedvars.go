// Package sharedvars holds the fixtures for package variables the package
// assigns or changes in place, which every caller shares.
package sharedvars

import (
	"image"
	"sync"
	"sync/atomic"
	"time"
)

// writes serializes the writers, as a package-level lock does.
var writes sync.Mutex

// count is what the writers count.
var count int

// admissions is a lock and the map it guards, declared together.
var admissions = struct {
	sync.Mutex
	entries map[string]int
}{entries: make(map[string]int)}

// started is set once.
var started = false

// configured is assigned in init.
var configured = 1

// tuned is changed by a function init calls.
var tuned = 1

func init() {
	configured = 2
	tune()
}

func tune() { tuned = 2 }

// seen is a map of its own, made where it is declared.
var seen = make(map[string]int)

// guarded is a lock written as a literal.
var guarded = sync.Mutex{}

// sized is made with a size a call gives.
var sized = struct {
	m map[string]int
}{m: make(map[string]int, size())}

func size() int { return 4 }

// limit is changed by the package, and a table reads it.
var limit = 2

var limits = []int{limit}

var limitsByName = map[string]int{"a": limit}

// buffer is changed by the package, and a table reads only its length.
var buffer [4]int

var sizes = []int{len(buffer)}

func fill() { buffer[0] = 1 }

// group holds a WaitGroup written as a literal.
var group = struct{ wg sync.WaitGroup }{wg: sync.WaitGroup{}}

// origin is a struct of another package, written as a literal.
var origin = image.Point{X: 3}

// lastSeen is declared zero, and firstSeen as an explicit zero literal.
var (
	lastSeen  time.Time
	firstSeen = time.Time{}
	held      = struct{ at time.Time }{at: time.Time{}}
	// epoch is a zero time nothing assigns.
	epoch = time.Time{}
)

// touch sets the times.
func touch() {
	lastSeen = time.Now()
	firstSeen = time.Now()
	held.at = time.Now()
}

// listed holds an empty slice, which is not nil.
var listed = struct{ items []int }{items: []int{}}

func raise() { limit = 3 }

type box struct {
	n    int
	seen bool
}

func fresh() *box { return &box{} }

// bump counts under the package's lock.
func (b *box) bump() {
	writes.Lock()
	defer writes.Unlock()
	count++
	b.n = count
}

// bumpRacy reads the count before it locks.
func (b *box) bumpRacy() {
	n := count
	writes.Lock()
	count = n + 1
	b.n = count
	writes.Unlock()
}

// admit counts an entry under the lock of the struct that holds the map.
func (b *box) admit() {
	admissions.Lock()
	defer admissions.Unlock()
	admissions.entries["a"]++
	b.n = admissions.entries["a"]
}

// admitRacy reads the entry before it locks.
func (b *box) admitRacy() {
	n := admissions.entries["a"]
	admissions.Lock()
	admissions.entries["a"] = n + 1
	b.n = admissions.entries["a"]
	admissions.Unlock()
}

// start sets the flag and tells whether it was set before.
func (b *box) start() {
	writes.Lock()
	defer writes.Unlock()
	b.seen = started
	started = true
}

// readConfigured reads a variable init assigns.
func (b *box) readConfigured() { b.n = configured }

// pointed writes through a pointer to a package variable.
func (b *box) pointed() {
	p := &count
	*p = 5
	b.n = count
}

// hits counts with an atomic.
var hits atomic.Int64

func (b *box) hit() { b.n = int(hits.Add(1)) }

// note puts the first entry in the map, once.
func (b *box) note() {
	guarded.Lock()
	defer guarded.Unlock()
	if len(seen) == 0 {
		b.seen = true
	}
	seen["a"]++
	b.n = len(seen)
}

func (b *box) readTuned() { b.n = tuned }

// readSized gives 10 where the map is made and empty, and 0 where it is nil.
func (b *box) readSized() {
	if sized.m != nil {
		b.n = 10 + len(sized.m)
	}
}
func (b *box) readLimits() {
	raise()
	b.n = limits[0]
}

func (b *box) readSizes() {
	fill()
	b.n = sizes[0]
}

func (b *box) readListed() {
	listed.items = nil
	b.seen = listed.items == nil
}

// waited waits for a goroutine that counts.
func (b *box) waited() {
	group.wg.Add(1)
	go func() {
		defer group.wg.Done()
		b.mark()
	}()
	group.wg.Wait()
}

func (b *box) mark() { b.n = 7 }

func (b *box) readOrigin() { b.n = origin.X }

// unseen reports whether no time is set yet.
func (b *box) unseen() { b.seen = lastSeen.IsZero() && firstSeen.IsZero() && held.at.IsZero() }

// seenAfterTouch sets the times first.
func (b *box) seenAfterTouch() {
	touch()
	b.unseen()
}

// readEpoch reads a zero time nothing assigns.
func (b *box) readEpoch() { b.seen = epoch.IsZero() }

// readEpochLater reads a time after it.
func (b *box) readEpochLater() { b.seen = epoch.Add(time.Second).IsZero() }

func (b *box) readLimitsByName() {
	raise()
	b.n = limitsByName["a"]
}
