// Package compared holds code with a branch that only some results of a library
// call take. The tests run each function in Go with an input that takes the
// branch, and hold the check to finding it.
package compared

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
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
	other   string
	none    uint64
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

// scaled compares a product, which no value the check tries brings past 25.
func (b *box) scaled() { b.setHit(number(b.in)*10 > 25) }

// clamped multiplies what max chose, which is the 2 for each number the check tries.
func (b *box) clamped() { b.setHit(max(number(b.in), 2)*10 > 25) }

// capped has a value on each side of 50.
func (b *box) capped() { b.setHit(min(number(b.in), 100) > 50) }

// clampedLater has the bound in a variable.
func (b *box) clampedLater() {
	floor := 2
	b.setHit(max(number(b.in), floor)*10 > 25)
}

// clampedByLimit has it in a field, and clampedByLength where a call gives it.
func (b *box) clampedByLimit() {
	b.limit = 2
	b.setHit(max(number(b.in), b.limit)*10 > 25)
}

func (b *box) clampedByLength() {
	waiting := []int{1, 2}
	b.setHit(max(number(b.in), len(waiting))*10 > 25)
}

// clampedRest has a remainder of 1 for no number the check tries.
func (b *box) clampedRest() {
	floor := 2
	b.setHit(max(number(b.in), floor)%3 == 1)
}

// narrowed wraps a number past the bound below zero.
func (b *box) narrowed() { b.setHit(int8(max(number(b.in), 0)) < 0) }

// widest compares with the largest uint32, which only a large number reaches.
func (b *box) widest() {
	var c struct{ N int64 }
	_ = json.Unmarshal([]byte(b.in), &c)
	v := int64(uint32(max(c.N, one(1))))
	b.setHit(v == 4294967295)
}

func one(n int64) int64 { return n }

// widened wraps in the same way before it is an int again.
func (b *box) widened() { b.setHit(int(int8(max(number(b.in), 0))) < 0) }

// signed wraps a large unsigned number below zero, and signedBound one with a bound.
func (b *box) signed() {
	n, _ := strconv.ParseUint(b.in, 10, 64)
	b.setHit(int64(n) < 0)
}

func (b *box) signedBound() {
	n, _ := strconv.ParseUint(b.in, 10, 64)
	b.setHit(int64(max(n, 1)) < 0)
}

// narrowedLater wraps what is no constant's bound.
func (b *box) narrowedLater() {
	floor := 10
	b.setHit(int8(max(number(b.in), floor)) < 0)
}

// keptKey ranges over a map whose key no element changes.
func (b *box) keptKey() {
	k, s := "a", []int{0}
	for _, v := range map[string][]int{k: s} {
		v[0] = number(b.in)
	}
	b.setHit(k != "a")
}

// hidden keeps the bound for each number the check tries.
func (b *box) hidden() {
	floor := 20
	b.setHit(max(number(b.in)*10, floor) > 25)
}

// overBound compares the larger of two with one of them.
func (b *box) overBound() {
	floor := number(b.other) + 100
	b.setHit(max(number(b.in), floor) > floor)
}

// peaked keeps the largest of two, which has a value on each side of 5.
func (b *box) peaked() {
	peak := number(b.other)
	peak = max(peak, number(b.in))
	b.setHit(peak > 5)
}

// ranged can be neither below nor above its bounds.
func (b *box) ranged() {
	b.n = min(max(number(b.in), 0), 100)
	b.setHit(b.n < 0 || b.n > 100)
}

// sized is never below zero.
func (b *box) sized() {
	b.n = len(strings.TrimSpace(b.in))
	b.setHit(b.n < 0)
}

// named has a String of the package, which fmt calls.
type named struct{ name string }

func (n named) String() string { return n.name }

func (b *box) labelled() {
	n := named{strings.TrimSpace(b.in)}
	b.setHit(fmt.Sprintf("<%v>", n) == "<on>")
}

func (b *box) long() { b.setHit(len(strings.TrimSpace(b.in)) > 40) }

func (b *box) joined() { b.setHit("on-"+strings.TrimSpace(b.in) == "on-line") }

func (b *box) formatted() { b.setHit(fmt.Sprintf("%s!", strings.TrimSpace(b.in)) == "on!") }

// printed compares a text that holds what fmt prints for an array.
func (b *box) printed() {
	b.setHit(fmt.Sprintf("<%v>", [1]string{b.in}) == "<[on]>")
}

func (b *box) digits() { b.setHit(fmt.Sprintf("%d", number(b.in)) == "3") }

func (b *box) first() {
	s := strings.TrimSpace(b.in)
	b.setHit(len(s) > 0 && s[0] == 'X')
}

// lettered takes a text apart by its bytes, and measured writes its length.
func (b *box) lettered() {
	raw := []byte(strings.TrimSpace(b.in))
	b.setHit(len(raw) > 0 && string(raw[:1]) == "X")
}

func (b *box) measured() { b.setHit(strconv.Itoa(len(strings.TrimSpace(b.in))) == "3") }

// measuredLater keeps the length before it writes it.
func (b *box) measuredLater() {
	n := len(strings.TrimSpace(b.in))
	b.setHit(strconv.Itoa(n) == "3")
}

// weighed compares the product of two library results with a third.
func (b *box) weighed() { b.setHit(number(b.in)*number(b.other) > number(b.in)) }

// bytes takes the length of a text by its bytes.
func (b *box) bytes() { b.setHit(len([]byte(strings.TrimSpace(b.in))) > 40) }

func (b *box) searched() {
	for _, r := range strings.TrimSpace(b.in) {
		if r == 'X' {
			b.setHit(true)
		}
	}
}

// valued compares the values of a map a decoder fills, whose keys are texts.
func (b *box) valued() {
	var all map[string]int64
	_ = json.Unmarshal([]byte(b.in), &all)
	for k, n := range all {
		b.setHit(k != "" && n > 1<<40)
	}
}

// encoded takes the length of a text a library makes as bytes.
func (b *box) encoded() {
	raw, _ := json.Marshal(b.in)
	b.setHit(len(string(raw)) == 4)
}

// circled puts a byte a library gives in a map and takes it out again.
func (b *box) circled() {
	raw, _ := hex.DecodeString(b.in)
	held := map[string]int{}
	for range 2 {
		if len(raw) > 0 {
			held["a"] = int(raw[0])
		}
		raw = []byte{byte(held["a"])}
	}
	b.setHit(raw[0] == 7)
}

// weighty keeps the bytes before it takes their length.
func (b *box) weighty() {
	raw := []byte(strings.TrimSpace(b.in))
	b.setHit(len(raw) > 40)
}

// lengthy writes a number, and takes the length of its bytes.
func (b *box) lengthy() {
	raw := []byte(strconv.Itoa(number(b.in)))
	b.setHit(len(raw) > 3)
}

// spread puts a text into bytes with append.
func (b *box) spread() {
	raw := append([]byte(nil), strings.TrimSpace(b.in)...)
	b.setHit(len(raw) > 40)
}

// headed puts a text after bytes that are there.
func (b *box) headed() {
	raw := append([]byte("name: "), strings.TrimSpace(b.in)...)
	b.setHit(len(raw) > 40)
}

// complained reads a text back from an error that wraps it.
func (b *box) complained() {
	err := fmt.Errorf("%w", errors.New(strings.TrimSpace(b.in)+"!"))
	b.setHit(err.Error() == "no!")
}

// objected does so through an interface of its own.
func (b *box) objected() {
	var err interface{ Error() string } = fmt.Errorf("%w", errors.New(strings.TrimSpace(b.in)+"!"))
	b.setHit(err.Error() == "no!")
}

type textError string

func (e textError) Error() string { return string(e) }

// owned reads it from an error of the package, whose text the check follows.
func (b *box) owned() {
	var err error = textError(strings.TrimSpace(b.in))
	b.setHit(err.Error() == "ready")
}

// loaded takes the length of bytes a library gives, which is no text's.
func (b *box) loaded() {
	raw, _ := hex.DecodeString(b.in)
	b.setHit(len(raw) > 0)
}

// appended, overwritten and shared change the bytes of a text.
func (b *box) appended() {
	b.setHit(string(append([]byte(strings.TrimSpace(b.in)), 'x')) == "hellox")
}

func (b *box) overwritten() {
	raw := []byte(strings.TrimSpace(b.in))
	if len(raw) > 0 {
		raw[0]++
	}
	b.setHit(string(raw) == "xello")
}

func (b *box) shared() {
	raw := []byte(strings.TrimSpace(b.in))
	if len(raw) > 0 {
		first := raw[:1]
		first[0]++
	}
	b.setHit(string(raw) == "B")
}

func (b *box) prefixed() {
	b.setHit(fmt.Sprintf("a%s", strings.TrimSpace(b.in)) == fmt.Sprintf("ab%s", strings.TrimSpace(b.other)))
}

func (b *box) indexed() {
	for i := range strings.TrimSpace(b.in) {
		if i > 10 {
			b.setHit(true)
		}
	}
}

func (b *box) split() {
	for p := range strings.SplitSeq(strings.TrimSpace(b.in), "") {
		if p == "X" {
			b.setHit(true)
		}
	}
}

// untouched changes a copy of the bytes, which leaves the text as it was.
func (b *box) untouched() {
	s := strings.TrimSpace(b.in)
	raw := []byte(s)
	raw = append(raw, 'x')
	raw[0]++
	b.setHit(len(s) > 0)
}

// elements compares two of one made-up array.
func (b *box) elements() {
	sum := sha256.Sum256([]byte(b.in))
	b.setHit(sum[1] != sum[2])
}

func (b *box) multiplied() {
	n := number(b.in)
	n *= 10
	b.setHit(n == 30)
}

func (b *box) apart() { b.setHit(number(b.in)*10 > number(b.other)+25) }

func (b *box) shiftedLeft() { b.setHit(number(b.in)<<1 > 25) }

func (b *box) largest() {
	n, _ := strconv.ParseUint(b.in, 10, 64)
	b.setHit(n > math.MaxInt64)
}

func (b *box) wide() { n, _ := strconv.ParseInt(b.in, 10, 64); b.setHit(n > 1<<40) }

// counted compares with a number the code computes.
func (b *box) counted() {
	for range 3 {
		b.limit += 2
	}
	b.setHit(number(b.in) > b.limit)
}

// summed compares a sum of two numbers of which one is computed.
func (b *box) summed() {
	for range 3 {
		b.limit += 2
	}
	b.setHit(b.limit+number(b.in) > 20)
}

func (b *box) chosen() {
	switch number(b.in) * 100 {
	case 700:
		b.setHit(true)
	}
}

// even and blank compute with the value, and those the check tries settle the
// comparison all the same.
func (b *box) even() { b.setHit(number(b.in)%2 == 0) }

func (b *box) blank() { b.setHit(len(strings.TrimSpace(b.in)) == 0) }

// signless compares an unsigned number with one it is never below.
func (b *box) signless() {
	n, _ := strconv.ParseUint(b.in, 10, 64)
	b.setHit(n < b.none)
}

// paired compares two made-up values, which go every way.
func (b *box) paired() { b.setHit(number(b.in) > number(b.other)) }

// copied compares a number behind a pointer with a copy of it, or with another.
func (b *box) copied() {
	n := number(b.in)
	p, q := &n, number(b.other)
	before := *p
	b.setHit(*p == before && n == q)
}

// turned loops as often as the number says, which the check does once.
func (b *box) turned() {
	n := number(b.in)
	for i := 0; i < n; i++ {
		b.setHit(true)
	}
}

// unmade compares a field that a library result goes to in another object only.
func (b *box) unmade() {
	other := &box{n: number(b.in)}
	b.limit++
	b.setHit(other.n < 0 || b.n+100 > b.limit)
}
