// Package clockmix runs small programs that mix clock readings, times,
// durations, counts and texts of them, and values a library makes up. Each is
// written twice from one text (see gen): for the check, and over a clock the
// test drives, which runs in Go many times. A check must not pass where any of
// those runs breaks its rule.
package clockmix

import (
	"encoding/json"
	"math"
	"math/rand/v2"
	"runtime"
	"strconv"
	"sync"
	"time"
	"unsafe"
)

type config struct {
	TTL  time.Duration
	Wait time.Duration
	N    int64
	At   time.Time
	Flag bool
}

type key struct {
	d time.Duration
	n int64
}

type state struct {
	mu     sync.Mutex
	ok     bool
	seen   bool
	raw    []byte
	text   string
	note   string
	at     time.Time
	t1, t2 time.Time
	fired  time.Time
	d      time.Duration
	n      int64
	now    func() time.Time
	byD    map[time.Duration]int64
	byN    map[int64]int64
	byS    map[string]int64
	err    error
}

func fixed() time.Time { return time.Unix(1000, 0) }

func fresh() *state {
	return &state{ok: true, at: time.Unix(1_000_000_000, 5), d: 90 * time.Second, n: 3, now: fixed,
		byD: map[time.Duration]int64{0: 1, time.Second: 2}, byN: map[int64]int64{0: 1, 2: 2}, byS: map[string]int64{"1970": 1, "1m30s": 2}}
}

// world is a clock the test drives. Between two readings it passes some time,
// and it may set its wall clock. A sleep of centuries returns at once, so what
// follows one runs too.
type world struct {
	mu         sync.Mutex
	random     *rand.Rand
	mono, wall int64
	// over is set once the programs slept past the last moment a reading holds.
	over bool
}

// A process starts its monotonic clock near zero, 292 years before the last
// moment a reading holds. Programs that sleep longer run again from the first
// one, where Go loses the monotonic reading of an earlier time.
var beginnings = []int64{1, math.MinInt64 + 1}

var steps = []int64{0, 0, 1, 1, 1000, 1e6, 1e9 - 1, 1e9, 1e9 + 1, 2e9, 60e9, 90e9, 3600e9, 86400e9, 40 * 86400e9}

// begin starts a run. A goroutine of the run before may still read the clock.
func (w *world) begin(seed uint64, mono int64) {
	w.mu.Lock()
	defer w.mu.Unlock()
	random := rand.New(rand.NewPCG(seed, 7))
	starts := []int64{1e9, 10e9, 1000e9, 1_000_000_000e9, 1_800_000_000e9}
	w.random, w.mono, w.wall, w.over = random, mono, starts[random.IntN(len(starts))], false
}

func (w *world) pick(from []int64) int64 { return from[w.random.IntN(len(from))] }

func (w *world) pass(d int64) {
	if w.mono > 0 && d > math.MaxInt64-w.mono {
		w.over = true
		return
	}
	w.mono += d
	if to := w.wall + d; to > w.wall && to < 5_000_000_000e9 {
		w.wall = to
	}
}

func (w *world) Now() time.Time {
	runtime.Gosched()
	w.mu.Lock()
	defer w.mu.Unlock()
	w.pass(w.pick(steps))
	if w.random.IntN(3) == 0 {
		if to := w.wall + w.pick([]int64{-1, -1e9, -3600e9, 1e9, 3600e9}); to > 0 {
			w.wall = to
		}
	}
	return reading(w.wall, w.mono)
}

func (w *world) Since(t time.Time) time.Duration { return w.Now().Sub(t) }
func (w *world) Until(t time.Time) time.Duration { return t.Sub(w.Now()) }

func (w *world) Sleep(d time.Duration) {
	runtime.Gosched()
	w.mu.Lock()
	defer w.mu.Unlock()
	if d > 0 {
		w.pass(int64(d))
	}
	w.pass(w.pick(steps))
}

// reading makes the time.Time that time.Now gives when the wall clock is at
// wall nanoseconds since 1970 and the monotonic one at mono. Package time has
// no function for it, so this writes the layout of its fields.
func reading(wall, mono int64) time.Time {
	const (
		hasMonotonic = 1 << 63
		from1885     = 2_682_288_000 // seconds from 1885 to 1970
	)
	t := time.Unix(0, 0)
	fields := (*struct {
		wall uint64
		ext  int64
		loc  *time.Location
	})(unsafe.Pointer(&t))
	fields.wall = hasMonotonic | uint64(wall/1e9+from1885)<<30 | uint64(wall%1e9)
	fields.ext = mono
	return t
}

var (
	durations = []int64{0, 1, -1, 2, 1e6, 1e9, -1e9, 2e9, 60e9, 90e9, 3600e9, 48 * 3600e9, 1<<63 - 1, -1 << 63}
	numbers   = []int64{0, 1, -1, 2, 3, 59, 60, 90, 999, 1000, 1001, 2000, 3600, 90000, 1_000_000_000, 1_000_000_001, 4_000_000_000, 1<<63 - 1}
	times     = []int64{0, 1, 999, 1000, 1001, 2000, 1_000_000_000, 1_000_000_001, 1_700_000_000}
	texts     = []string{"", "0", "1", "-1", "2", "60", "3600", "90000", "1s", "0s", "-1s", "1m30s", "48h", "x", "1970-01-01T00:16:40Z", "2024-01-02T00:00:00Z", "0001-01-01T00:00:00Z"}
)

// input gives a run what its library calls read.
func (w *world) input(b *state) {
	w.mu.Lock()
	defer w.mu.Unlock()
	b.text = texts[w.random.IntN(len(texts))]
	b.raw = []byte(b.text)
	if w.random.IntN(4) > 0 {
		b.raw, _ = json.Marshal(config{
			TTL: time.Duration(w.pick(durations)), Wait: time.Duration(w.pick(durations)), N: w.pick(numbers),
			At: time.Unix(w.pick(times), 0).UTC(), Flag: w.random.IntN(2) == 0,
		})
	}
	if w.random.IntN(8) == 0 {
		b.raw = []byte(`{"` + strconv.FormatInt(w.pick(durations), 10) + `":` + strconv.FormatInt(w.pick(numbers), 10) + `}`)
	}
	switch w.random.IntN(8) {
	case 0:
		b.raw = []byte(`"` + b.text + `"`)
	case 1:
		b.raw = []byte("[" + strconv.FormatInt(w.pick(durations), 10) + "]")
	case 2:
		b.raw = []byte(strconv.FormatInt(w.pick(durations), 10))
	case 3:
		b.raw = []byte(b.text)
	}
}
