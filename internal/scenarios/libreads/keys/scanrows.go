package keys

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"sync/atomic"
	"unsafe"
)

// The helpers below are called by the scenario itself, where the name
// scan reads them first. Each writes what it is given in a way the scan's
// names miss, or writes nothing though the scan's names suggest it.

// ScanDispatch calls Clear on what it is given through an interface of the
// module.
func ScanDispatch(c clearer) { c.Clear() }

// ScanAppended bumps the counter through an element append adds.
func ScanAppended(c *Counter) { append([]*Counter{}, c)[0].N++ }

// ScanNested bumps the counts through an element of a slice of slices.
func ScanNested(xs []int) {
	ys := append([][]int{}, xs)
	ys[0][0]++
}

// ScanSet bumps the counter through a key of a generic set.
func ScanSet(c *Counter) {
	m := Set[*Counter]{c: true}
	for p := range m {
		p.N++
	}
}

// Set is a set of its keys.
type Set[T comparable] map[T]bool

// ScanCloned bumps a counter through a shallow clone of the slice.
func ScanCloned(cs []*Counter) { slices.Clone(cs)[0].N++ }

// ScanTail bumps a byte through the tail bytes.Cut gives back.
func ScanTail(xs []byte) {
	_, tail, _ := bytes.Cut(xs, []byte{','})
	tail[0]++
}

// ScanGot bumps the counter through a closure that gives it back.
func ScanGot(c *Counter) {
	get := func() *Counter { return c }
	get().N++
}

// ScanUnnamed bumps the counts through a conversion to a struct of no
// name.
func ScanUnnamed(b Batch) {
	v := struct{ Counts []int }(b)
	v.Counts[0]++
}

// Action is a func of no arguments.
type Action func()

// ScanAction clears the counter through a method value converted to a
// named func type.
func ScanAction(cs []*Counter) {
	run := Action(cs[0].Clear)
	run()
}

// ScanNew bumps the counts through a pointer to a copy of the slice.
func ScanNew(xs []int) { (*new(xs))[0]++ }

// ScanTodo bumps the counter through a slice it appended it to.
func ScanTodo(c *Counter) {
	var todo []*Counter
	todo = append(todo, c)
	todo[0].N++
}

// ScanCopied bumps a counter through a slice it copied the pointers into.
func ScanCopied(src []*Counter) {
	dst := make([]*Counter, len(src))
	copy(dst, src)
	dst[0].N++
}

// ScanHeader sets a header in the map it is given, through a local.
func ScanHeader(hdr http.Header) {
	h := hdr
	h.Set("k", "v")
}

// ScanPrint prints into a buffer over the bytes it is given.
func ScanPrint(b []byte) {
	w := bytes.NewBuffer(b[:0])
	_, _ = fmt.Fprint(w, "x")
}

// ScanTrimmed hex-encodes into the room of the bytes, past a trim.
func ScanTrimmed(b []byte) {
	dst := bytes.TrimSpace(b)
	_ = hex.AppendEncode(dst[:0], []byte{0xab})
}

// ScanGrow writes the bytes through a closure it binds to a local.
func ScanGrow(b []byte) {
	grow := func(dst []byte) { binary.BigEndian.PutUint16(dst, 7) }
	grow(b[:2])
}

// ScanEach bumps each counter through a closure it binds to a local and
// passes on.
func ScanEach(cs []*Counter) {
	f := func(c *Counter) { c.N++ }
	each(cs, f)
}

// ScanKeyed keeps a slice of its own under a key read from the counter.
func ScanKeyed(c *Counter) int {
	tmp := map[int][]int{c.N: {0}}
	own := tmp[c.N]
	own[0]++
	return own[0]
}

// each runs f on each counter.
func each(xs []*Counter, f func(*Counter)) {
	for _, c := range xs {
		f(c)
	}
}

// Registry keeps counters.
type Registry struct{ items []*Counter }

// ScanKept keeps the counter in the registry: a store into the registry's
// slice, which is no write through the counter.
func ScanKept(c *Counter, r *Registry) { r.items = append(r.items, c) }

// ScanKeptBump keeps the counter in the registry, then bumps it through
// the registry.
func ScanKeptBump(c *Counter, r *Registry) {
	r.items = append(r.items, c)
	r.items[len(r.items)-1].N++
}

// ScanCloneCount counts a clone of the counters.
func ScanCloneCount(cs []*Counter) int { return len(slices.Clone(cs)) }

// ScanCloneDrop drops the first of a clone of the counters, which changes
// only the clone's own array.
func ScanCloneDrop(cs []*Counter) int {
	c := slices.Clone(cs)
	c[0] = nil
	return len(c)
}

func bumpCounter(p *Counter) { p.N++ }

// The promoted rows call Clear, a method of the embedded *Counter, on a
// clone of structs that embed the caller's counter.

func ScanPromoted(cs []*Counter) { slices.Clone([]Embedded{{cs[0]}})[0].Clear() }

func ScanPromotedRange(cs []*Counter) {
	for _, v := range slices.Clone([]Embedded{{cs[0]}}) {
		v.Clear()
	}
}

func ScanPromotedAppend(cs []*Counter) {
	x := slices.Clone([]Embedded{{cs[0]}})
	x = append(x, Embedded{})
	x[0].Clear()
}

func ScanPromotedMap(cs []*Counter) {
	x := maps.Clone(map[int]Embedded{0: {cs[0]}})
	x[0].Clear()
}

func ScanPromotedVar(cs []*Counter) {
	x := slices.Clone([]Embedded{{cs[0]}})
	p := x[0]
	p.Clear()
}

// The callback rows give a clone of the caller's counters to a library
// that runs a closure on each element.

func ScanContainsFunc(cs []*Counter) bool {
	return slices.ContainsFunc(slices.Clone(cs), func(p *Counter) bool { p.N++; return false })
}

func ScanDeleteValue(cs []*Counter) {
	x := maps.Clone(map[int]*Counter{0: cs[0]})
	maps.DeleteFunc(x, func(_ int, p *Counter) bool { p.N++; return true })
}

func ScanDeleteKey(cs []*Counter) {
	x := maps.Clone(map[*Counter]bool{cs[0]: true})
	maps.DeleteFunc(x, func(p *Counter, _ bool) bool { p.N++; return true })
}

func ScanContainsClear(cs []*Counter) bool {
	return slices.ContainsFunc(slices.Clone(cs), func(p *Counter) bool { p.Clear(); return true })
}

func ScanContainsAppended(cs []*Counter) bool {
	x := append(slices.Clone(cs), nil)
	return slices.ContainsFunc(x, func(p *Counter) bool { p.N++; return true })
}

func ScanContainsHelper(cs []*Counter) bool {
	return slices.ContainsFunc(slices.Clone(cs), func(p *Counter) bool { bumpCounter(p); return true })
}

func ScanContainsAssign(cs []*Counter) bool {
	return slices.ContainsFunc(slices.Clone(cs), func(p *Counter) bool { p.N = 4; return true })
}

// ScanContainsRead only reads each cloned counter.
func ScanContainsRead(cs []*Counter) bool {
	return slices.ContainsFunc(slices.Clone(cs), func(p *Counter) bool { return p.N > 0 })
}

func ScanTrim(b []byte) int     { return len(bytes.Trim(b, " ")) }
func ScanHas(v url.Values) bool { return v.Has("q") }

// The receiver rows call a method whose receiver Go reaches through an
// implicit dereference or more than one embedded pointer.

// ScanMarkThrough calls Mark, a value method that bumps the counts, on a
// pointer to a copy of the batch, whose counts are the caller's.
func ScanMarkThrough(b Batch) {
	p := new(b)
	p.Mark()
}

// ScanMarkClone calls Mark through a pointer into a clone of the batches.
func ScanMarkClone(bs []Batch) {
	c := slices.Clone(bs)
	p := &c[0]
	p.Mark()
}

// ScanSetThrough sets a header through a pointer to the caller's header.
func ScanSetThrough(h http.Header) {
	p := new(h)
	p.Set("K", "v")
}

// Outer embeds a pointer to an Embedded, which embeds a *Counter.
type Outer struct{ *Embedded }

// ScanClearNested clears the counter through two embedded pointers.
func ScanClearNested(cs []*Counter) {
	x := slices.Clone([]Outer{{&Embedded{cs[0]}}})
	x[0].Clear()
}

// ScanTotalThrough calls Total, a value method that only reads, on a
// pointer to a copy of the batch.
func ScanTotalThrough(b Batch) int {
	p := new(b)
	return p.Total()
}

// ScanGetThrough reads a header through a pointer to the caller's header.
func ScanGetThrough(h http.Header) string {
	p := new(h)
	return p.Get("K")
}

// ScanRawSet sets the raw message through its pointer method, which
// appends into the caller's array.
func ScanRawSet(m json.RawMessage) { _ = m.UnmarshalJSON([]byte("1")) }

// BatchPtr names a pointer to a batch.
type BatchPtr = *Batch

// Reset drops the batch's counts, replacing its slice: a store into the
// batch, not into the counts.
func (p BatchPtr) Reset() { p.Counts = nil }

// ScanResetThrough resets a copy of the batch through a pointer to it.
func ScanResetThrough(b Batch) {
	p := new(b)
	p.Reset()
}

// The conversion rows convert a slice to an array value, which holds the
// slice's elements.

// ScanArrayClone bumps a counter through an array converted from a clone.
func ScanArrayClone(cs []*Counter) {
	a := [1]*Counter(slices.Clone(cs))
	a[0].N++
}

// ScanArrayNested bumps the counts through an array converted from a
// slice of slices.
func ScanArrayNested(xs []int) {
	ys := append([][]int{}, xs)
	a := [1][]int(ys)
	a[0][0]++
}

// ScanArrayDrop clears a slot of an array converted from a clone, which
// changes only the array.
func ScanArrayDrop(cs []*Counter) int {
	a := [1]*Counter(slices.Clone(cs))
	a[0] = nil
	return len(a)
}

// The publication rows put the counter into a package's storage, where
// code the check does not read may write it.

var (
	pending = make([]*Counter, 1)
	queue   = make(chan *Counter, 1)
)

// ScanCopyPublish copies the counter into the package's pending slice.
func ScanCopyPublish(c *Counter) { copy(pending, []*Counter{c}) }

// ScanSendPublish sends the counter on the package's queue.
func ScanSendPublish(c *Counter) { queue <- c }

// ScanAppendPublish appends the counter into the room of the package's
// pending slice.
func ScanAppendPublish(c *Counter) { _ = append(pending[:0], c) }

// ScanCopyLocal copies the counter into a slice of its own.
func ScanCopyLocal(c *Counter) int {
	dst := make([]*Counter, 1)
	copy(dst, []*Counter{c})
	return len(dst)
}

// ScanSendLocal sends the counter on a channel of its own.
func ScanSendLocal(c *Counter) int {
	ch := make(chan *Counter, 1)
	ch <- c
	return len(ch)
}

var saved = make([]int, 1)

// ScanCopyAliasPublish copies the counter into the package's pending
// slice through a local that names it.
func ScanCopyAliasPublish(c *Counter) {
	dst := pending
	copy(dst, []*Counter{c})
}

// ScanCopyScalars copies counts into a package buffer, which keeps none
// of the caller's array.
func ScanCopyScalars(xs []int) { copy(saved, xs) }

// ScanAppendFull appends the counter onto a full slice of the package's
// pending storage, which must allocate.
func ScanAppendFull(c *Counter) int {
	dst := append(pending[:0:0], c)
	return len(dst)
}

var (
	raw   = make([]unsafe.Pointer, 1)
	limit atomic.Int64
)

// ScanCopyPointers copies the counter as an unsafe.Pointer into the
// package's raw slice.
func ScanCopyPointers(c *Counter) {
	copy(raw, []unsafe.Pointer{unsafe.Pointer(c)})
}

// ScanAppendLoaded appends the counter onto pending sliced by a bound it
// loads twice, which may differ, leaving room in the package's array.
func ScanAppendLoaded(c *Counter) int {
	dst := append(pending[:limit.Load():limit.Load()], c)
	return len(dst)
}

// The alias rows keep the counter in a local through a pointer to it,
// then reach it through the local.

// ScanAliasBump keeps the counter in r through p, then bumps it through r.
func ScanAliasBump(c *Counter) {
	var r struct{ items []*Counter }
	p := &r
	p.items = append(p.items, c)
	r.items[0].N++
}

// ScanAliasCopyBump does the same through a copy of the pointer.
func ScanAliasCopyBump(c *Counter) {
	var r struct{ items []*Counter }
	p := &r
	q := p
	q.items = append(q.items, c)
	r.items[0].N++
}

// ScanAliasKeep keeps the counter in r through p and reads how many r holds.
func ScanAliasKeep(c *Counter) int {
	var r struct{ items []*Counter }
	p := &r
	p.items = append(p.items, c)
	return len(r.items)
}

// ScanAliasChainBump keeps the counter in r through a pointer to a
// pointer to r, then bumps it through r.
func ScanAliasChainBump(c *Counter) {
	var r struct{ items []*Counter }
	p := &r
	q := &p
	(*q).items = append((*q).items, c)
	r.items[0].N++
}

// ScanAliasArrayBump copies the counter into an array through a pointer
// to it, then bumps it through the array.
func ScanAliasArrayBump(c *Counter) {
	var r [1]*Counter
	p := &r
	copy((*p)[:], []*Counter{c})
	r[0].N++
}

// ScanAliasArrayKeep copies the counter into an array through a pointer
// to it, then clears the array's slot.
func ScanAliasArrayKeep(c *Counter) int {
	var r [1]*Counter
	p := &r
	copy((*p)[:], []*Counter{c})
	r[0] = nil
	return len(r)
}

// ScanAliasSibling keeps the counter in one field of a struct whose other
// field points to a slice of its own, then clears that slice.
func ScanAliasSibling(c *Counter) int {
	tmp := make([]*Counter, 1)
	var h struct {
		items   []*Counter
		scratch *[]*Counter
	}
	h.scratch = &tmp
	h.items = append(h.items, c)
	tmp[0] = nil
	return len(h.items)
}

// The callback rows give a function of the package a closure that gives
// back the counter, or a number read from it.

func clearReturned(get func() *Counter) { get().Clear() }

// ScanCallbackResult gives a closure that returns the counter, whose
// result the callee clears.
func ScanCallbackResult(c *Counter) { clearReturned(func() *Counter { return c }) }

func readCount(get func() int) int { return get() }

// ScanCallbackCount gives a closure that returns the count, a number.
func ScanCallbackCount(c *Counter) int { return readCount(func() int { return c.N }) }
