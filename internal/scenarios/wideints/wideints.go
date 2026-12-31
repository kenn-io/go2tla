// Package wideints holds the fixtures for integers past the 32 bits the
// checker computes in.
package wideints

import (
	"cmp"
	"fmt"
	"math"
	"os"
	"slices"
	"strconv"
	"sync/atomic"
	"time"
)

type box struct {
	limit int64
	small int
	key   uint32
	size  uint64
	text  string
	at    time.Time
	list  []int64
	pair  [2]int64
	inner limits
	held  any
	count atomic.Int64
	out   int64
}

type limits struct{ low, high int64 }

func fresh() *box { return &box{small: 7} }

// is stores 42 where the code computed what Go does, and nothing beside it.
func (b *box) is(got, want int64) {
	if got == want && got != want+1 && got > want-1 && !(got < want) {
		b.out = 42
	}
}

// The limit is compared with and never stored, so every integer the model
// holds is a number.
func (b *box) onlyCompares() {
	if b.small < math.MaxInt64 && math.MinInt64 <= b.small && b.small != 1<<40 {
		b.out = 42
	}
	if b.small > math.MaxInt32+1 || b.small == math.MaxUint32 {
		b.out = 1
	}
}

// The usual search for a least value starts from the largest.
func (b *box) least() {
	best := int64(math.MaxInt64)
	for _, n := range []int64{90, 42, 1 << 50} {
		if n < best {
			best = n
		}
	}
	b.is(best, 42)
}

func (b *box) keepsTheLargest() { b.limit = math.MaxInt64 }

func (b *box) overflowGuard() {
	size := int64(1 << 20)
	if int64(b.small) <= math.MaxInt64/size {
		b.is(int64(b.small)*size, 7_340_032)
	}
	if size > math.MaxInt64/size {
		b.out = 1
	}
}

func (b *box) arithmetic() {
	b.limit = 1 << 40
	b.limit += 5
	b.limit--
	b.limit = b.limit*3 - 7
	b.is(b.limit/1000+b.limit%1000, 3_298_535_216)
}

func (b *box) wraps() {
	b.limit = math.MaxInt64
	b.limit++
	b.is(-b.limit-1+int64(b.small), math.MinInt64+6)
}

func (b *box) masks() {
	b.size = 0xdeadbeefcafe
	b.is(int64(b.size&0xffffffff)^int64(b.size>>16)|1<<35, 35_974_706_193)
}

func (b *box) complements() {
	b.key = 5
	b.key = ^b.key
	b.is(int64(b.key), 4_294_967_290)
}

func (b *box) prints() {
	b.limit = math.MinInt64
	b.text = strconv.FormatInt(1<<40, 10)
	b.text = strconv.Itoa(1<<40) + fmt.Sprintf(" %d %v", b.limit, uint64(4294967295))
	if b.text == "1099511627776 -9223372036854775808 4294967295" {
		b.out = 42
	}
}

func (b *box) times() {
	b.limit = 1_700_000_000_123
	b.at = time.UnixMilli(b.limit)
	if b.at.Equal(time.Date(2023, 11, 14, 22, 13, 20, 123_000_000, time.UTC)) {
		b.out = 1
	}
	b.limit = 4_102_444_800
	if time.Unix(b.limit, 5).After(b.at) {
		b.out += 20
	}
	b.limit = 90_000_000_000
	if time.Duration(b.limit) == 90*time.Second {
		b.out *= 2
	}
}

func (b *box) structs() {
	b.inner = limits{low: -1, high: math.MaxInt64}
	b.pair = [2]int64{1, math.MaxInt64}
	b.held = int64(math.MaxInt64)
	if b.inner == (limits{-1, math.MaxInt64}) && b.inner != (limits{-1, 3}) && b.pair == [2]int64{1, math.MaxInt64} && b.held == any(int64(math.MaxInt64)) {
		b.out = 42
	}
}

func (b *box) lists() {
	b.list = []int64{1 << 40, 3, -1 << 40}
	slices.Sort(b.list)
	if slices.Contains(b.list, 1<<40) && slices.Index(b.list, 3) == 1 && cmp.Compare(b.list[0], b.list[2]) < 0 && max(b.list[0], b.list[1]) == 3 {
		b.out = 42
	}
}

func (b *box) atomics() {
	b.count.Store(1 << 40)
	b.count.Add(2)
	if b.count.CompareAndSwap(1<<40+2, 40) {
		b.out = b.count.Add(2)
	}
}

func (b *box) switches() {
	b.limit = 1 << 40
	switch b.limit {
	case 3:
		b.out = 1
	case 1 << 40:
		b.out = 42
	}
}

// oneStepTwoLimits may end its one step with a small limit or a large one, and
// nothing else in the state tells the two apart.
func (b *box) oneStepTwoLimits() {
	b.limit = limitOf("limit")
	b.count.Load()
	if b.limit == 3 || b.limit == math.MaxInt64 {
		b.out = 42
	}
}

func limitOf(name string) int64 {
	if os.Remove(name) != nil {
		return math.MaxInt64
	}
	return 3
}

// What the model does not follow.

func (b *box) index() {
	b.limit = 1 << 40
	b.list = []int64{1}
	b.out = b.list[b.limit]
}

func (b *box) mapKey() {
	seen := map[int64]bool{}
	b.limit = 1 << 40
	seen[b.limit] = true
	b.out = int64(len(seen))
}

func (b *box) product() {
	b.limit = 1 << 40
	b.out = b.limit * b.limit
}

func (b *box) unsignedPastInt64() {
	b.size = math.MaxInt64
	b.size += 10
	b.out = 1
}

func (b *box) narrow() {
	b.limit = 1 << 40
	b.out = int64(int32(b.limit))
}

func (b *box) computedPast() {
	n := int64(math.MaxInt32)
	n++
	b.out = n
}

// unknownInARow compares an array of arrays that holds a reading of the clock.
func (b *box) unknownInARow() {
	grid := [2][2]int64{{0, time.Now().Unix()}}
	if grid == [2][2]int64{} {
		b.out = 1
	}
}
