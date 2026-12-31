// Package compared holds code with a branch that only some results of a library
// call take. The tests run each function in Go with an input that takes the
// branch, and hold the check to finding it.
package compared

import (
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"go.kenn.io/go2tla/internal/scenarios/compared/fill"
)

type box struct {
	mu      sync.Mutex
	in      string
	limit   int
	n       int
	known   map[string]bool
	names   []string
	tally   map[string]int
	numbers []int
	accept  func(int) bool
	level   leveled
	last    atomic.Int64
	hit     bool
}

func (b *box) setHit(hit bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.hit = hit
}

func number(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

func (b *box) above()   { b.setHit(number(b.in) > 5) }
func (b *box) equals()  { b.setHit(number(b.in) == 404) }
func (b *box) between() { n := number(b.in); b.setHit(n > 3 && n < 5) }
func (b *box) below()   { b.setHit(number(b.in) < -7) }
func (b *box) text()    { b.setHit(strings.TrimSpace(b.in) == "ready") }
func (b *box) after()   { b.setHit(strings.TrimSpace(b.in) > "~") }

// middle needs a number between two thresholds that are not in one condition.
func (b *box) middle() {
	switch n := number(b.in); {
	case n > 40:
	case n > 10:
		b.setHit(true)
	}
}

func (b *box) cases() {
	switch strings.ToLower(b.in) {
	case "ready", "done":
		b.setHit(true)
	}
}

func big(n int) bool { return n >= 100 }

func (b *box) argument() { b.setHit(big(number(b.in))) }
func (b *box) shifted()  { b.setHit(number(b.in)+1 > 5) }
func (b *box) field()    { b.setHit(number(b.in) > b.limit) }

// stored compares the number after the lock was let go and taken again.
func (b *box) stored() {
	n := number(b.in)
	b.mu.Lock()
	b.n = n
	b.mu.Unlock()
	b.mu.Lock()
	defer b.mu.Unlock()
	b.hit = b.n > 5
}

// value calls the function a field holds.
func (b *box) value() { b.setHit(b.accept(number(b.in))) }

type leveled interface{ over(n int) bool }

type high struct{ at int }

func (h high) over(n int) bool { return n > h.at }

func (b *box) method() { b.setHit(b.level.over(number(b.in))) }

func same[T comparable](x, y T) bool { return x == y }

func (b *box) generic() { b.setHit(same(number(b.in), 12)) }

func (b *box) literal() {
	n := number(b.in)
	over := func(least int) bool { return n >= least }
	b.setHit(over(9))
}

func (b *box) deferred() {
	n := number(b.in)
	defer func(n int) { b.setHit(n > 5) }(n)
}

func (b *box) sent() {
	c := make(chan int, 1)
	c <- number(b.in)
	n := <-c
	b.setHit(n > 5)
}

func (b *box) started() {
	n := number(b.in)
	var wg sync.WaitGroup
	wg.Go(func() { b.setHit(n > 5) })
	wg.Wait()
}

func (b *box) atomic() {
	b.last.Store(int64(number(b.in)))
	b.setHit(b.last.Load() > 5)
}

func (b *box) looked()   { b.setHit(b.known[strings.TrimSpace(b.in)]) }
func (b *box) listed()   { b.setHit(slices.Contains(b.names, strings.TrimSpace(b.in))) }
func (b *box) unsigned() { n, _ := strconv.ParseUint(b.in, 10, 64); b.setHit(n > 5) }

type message struct {
	Kind string `json:"kind"`
	Size int    `json:"size"`
}

func (b *box) decoded() {
	var m message
	if json.Unmarshal([]byte(b.in), &m) == nil {
		b.setHit(m.Kind == "stop")
	}
}

// two needs two fields of one struct at values of their own.
func (b *box) two() {
	var m message
	if json.Unmarshal([]byte(b.in), &m) == nil {
		b.setHit(m.Kind == "stop" && m.Size == -1)
	}
}

// into decodes through a pointer it is given.
func into(s string, n *int) error { return json.Unmarshal([]byte(s), n) }

func (b *box) through() {
	var n int
	if into(b.in, &n) == nil {
		b.setHit(n > 5)
	}
}

func (b *box) status() {
	resp, err := http.Get(b.in)
	if err != nil {
		return
	}
	b.setHit(resp.StatusCode == http.StatusTooManyRequests)
}

func (b *box) failure() {
	_, err := os.Stat(b.in)
	if path, ok := errors.AsType[*os.PathError](err); ok {
		b.setHit(path.Op == "stat")
	}
}

// flagged needs the zero of one field beside another that is not zero.
func (b *box) flagged() {
	var m struct {
		Count   int
		Enabled bool
	}
	if json.Unmarshal([]byte(b.in), &m) == nil {
		b.setHit(m.Count == 0 && m.Enabled)
	}
}

type part struct{ Code int }

// both needs two values of one nested type to differ.
func (b *box) both() {
	var m struct{ Before, After part }
	if json.Unmarshal([]byte(b.in), &m) == nil {
		b.setHit(m.Before.Code == 200 && m.After.Code == 429)
	}
}

// predicate gives the number to a named function through a library.
func (b *box) predicate() { b.setHit(slices.ContainsFunc([]int{number(b.in)}, big)) }

func (b *box) explicit() {
	b.setHit(slices.Contains[[]string](b.names, strings.TrimSpace(b.in)))
}

func (b *box) less() { b.setHit(cmp.Less(10, number(b.in))) }

func (b *box) order() { b.setHit(cmp.Compare(number(b.in), 10) > 0) }

func (b *box) raised() {
	n := number(b.in)
	n++
	b.setHit(n == 5)
}

func (b *box) lowered() {
	n := number(b.in)
	n--
	b.setHit(n == 5)
}

// boxed compares the number in an interface.
func (b *box) boxed() {
	var x any = number(b.in)
	b.setHit(x == 404)
}

// keyed gives the number to a library's callback as a key of a map.
func (b *box) keyed() {
	m := map[int]bool{number(b.in): true}
	maps.DeleteFunc(m, func(k int, _ bool) bool { return k >= 100 })
	b.setHit(len(m) == 0)
}

type limit int

func (l limit) above(n int) bool { return n > int(l) }

// held gives it to a method value, which holds the number it is compared with.
func (b *box) held() { b.setHit(slices.ContainsFunc([]int{number(b.in)}, limit(100).above)) }

// holding keeps the method value before it gives it to the library.
func (b *box) holding() {
	over := limit(100).above
	b.setHit(slices.ContainsFunc([]int{number(b.in)}, over))
}

func (l limit) reached() bool { return l >= 100 }

// expressed gives a method whose receiver is the element.
func (b *box) expressed() {
	b.setHit(slices.ContainsFunc([]limit{limit(number(b.in))}, limit.reached))
}

// throughCopy reads the number from a copy of the map it was put in.
func (b *box) throughCopy() {
	to := map[string]int{}
	maps.Copy(to, map[string]int{"n": number(b.in)})
	b.setHit(to["n"] > 5)
}

func (b *box) counts() map[string]int { return b.tally }

// throughGetter copies it into a map a method gives.
func (b *box) throughGetter() {
	b.tally = map[string]int{}
	maps.Copy(b.counts(), map[string]int{"n": number(b.in)})
	b.setHit(b.tally["n"] > 5)
}

func (b *box) equalParts() {
	b.setHit(slices.Equal([]string{strings.TrimSpace(b.in)}, []string{"stop"}))
}

func (b *box) list() []int { return b.numbers }

func (b *box) copiedInto() {
	b.numbers = make([]int, 1)
	copy(b.list(), []int{number(b.in)})
	b.setHit(b.numbers[0] > 5)
}

func (b *box) interfaced() { b.setHit(any(strings.TrimSpace(b.in)) == "ready") }

func (b *box) target() *int { return &b.n }

func (b *box) decodedInto() {
	_ = json.Unmarshal([]byte(b.in), b.target())
	b.setHit(b.n > 5)
}

func (b *box) grouped() {
	var all map[string][]message
	_ = json.Unmarshal([]byte(b.in), &all)
	for _, group := range all {
		for _, m := range group {
			if m.Kind == "stop" {
				b.setHit(true)
			}
		}
	}
}

type event struct {
	Kind string `json:"event"`
	Size int
}

func (b *box) converted() {
	var m message
	if json.Unmarshal([]byte(b.in), &m) == nil {
		e := event(m)
		b.setHit(e.Size == 429)
	}
}

// convertedField reads a field of what the conversion gives.
func (b *box) convertedField() {
	var m message
	if json.Unmarshal([]byte(b.in), &m) == nil {
		b.setHit(event(m).Size == 429)
	}
}

type sent struct{ Meta struct{ Code int } }

type received struct{ Meta struct{ Code int } }

// nested converts structs whose field has a type with no name.
func (b *box) nested() {
	var s sent
	s.Meta.Code = number(b.in)
	r := received(s)
	b.setHit(r.Meta.Code == 429)
}

// switched compares the number in the case of a type switch.
func (b *box) switched() {
	var x any = number(b.in)
	switch v := x.(type) {
	case string:
		b.setHit(v == "")
	case int:
		b.setHit(v == 404)
	}
}

// switchedSlice writes through the variable of a case into the slice itself.
func (b *box) switchedSlice() {
	s := []int{0}
	switch v := any(s).(type) {
	case []int:
		v[0] = number(b.in)
	}
	b.setHit(s[0] == 404)
}

// rangedMap and rangedChan write through the variable of a loop into the slice itself.
func (b *box) rangedMap() {
	s := []int{0}
	for _, v := range map[string][]int{"a": s} {
		v[0] = number(b.in)
	}
	b.setHit(s[0] == 404)
}

func (b *box) rangedChan() {
	s := []int{0}
	c := make(chan []int, 1)
	c <- s
	close(c)
	for v := range c {
		v[0] = number(b.in)
	}
	b.setHit(s[0] == 404)
}

func (b *box) allocated() {
	p := new(number(b.in))
	b.setHit(*p > 5)
}

// byType and byStoredType call a method through its type.
func (b *box) byType() { b.setHit(limit.above(limit(100), number(b.in))) }

func (b *box) byStoredType() {
	over := limit.above
	b.setHit(over(limit(100), number(b.in)))
}

// replaced lets a library of the module replace a struct in another.
func (b *box) replaced() {
	var o fill.Order
	fill.Reset(&o, b.in)
	b.setHit(o.Part.Code == 429)
}

// steady asks twice about a duration beside a number the code compares.
func (b *box) steady() {
	m, err := fill.Load(b.in)
	if err != nil || m.Size == 7 {
		return
	}
	long := m.Wait > time.Minute
	b.setHit(long != (m.Wait > time.Minute))
}

func (b *box) raisedBy() {
	n := number(b.in)
	n += 3
	b.setHit(n == 9)
}

func (b *box) addedTo() {
	b.last.Store(int64(number(b.in)))
	b.setHit(b.last.Add(1) == 6)
}

func (b *box) errno() {
	_, err := os.Stat(b.in)
	var errno syscall.Errno
	b.setHit(errors.As(err, &errno) && errno == syscall.ENOENT)
}

// tree is a type that leads back to itself.
type tree []tree

func (b *box) recursive() {
	var all tree
	_ = json.Unmarshal([]byte(b.in), &all)
	b.setHit(number(b.in) > 5)
}

// digest compares an element of an array the call gives.
func (b *box) digest() {
	sum := sha256.Sum256([]byte(b.in))
	b.setHit(sum[1] == 0x01)
}

func (b *box) parts() {
	_, after, _ := strings.Cut(b.in, "=")
	b.setHit(after == "on")
}

// crowded compares five numbers with five constants each before it takes the
// lock, which is more ways through one step than the check follows.
func (b *box) crowded() {
	hits := 0
	for _, n := range []int{number(b.in), number(b.in), number(b.in), number(b.in), number(b.in)} {
		switch n {
		case 10, 20, 30, 40, 50:
			hits++
		}
	}
	b.setHit(hits > 4)
}

// never has a condition no number meets.
func (b *box) never() { n := number(b.in); b.setHit(n > 5 && n < 3) }

// kept holds a rule for every number, so no value the check tries may break it.
func (b *box) kept() {
	n := number(b.in)
	if n < 10 {
		n = 10
	}
	b.setHit(n < 10)
}
