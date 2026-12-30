// Package ifacemethods holds the fixtures for values of the module given
// to a library where it takes an interface, whose methods it may call.
package ifacemethods

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.kenn.io/go2tla/internal/scenarios/ifacemethods/lib"
)

type box struct {
	n     int
	w     io.Writer
	v     any
	items []any
	done  bool
}

func fresh() *box { return &box{} }

// fixed is an order whose methods only read: Swap notes the last swap in
// its own copy, and Less asks a function of the package.
type fixed struct{ last int }

func (fixed) Len() int           { return 2 }
func (fixed) Less(i, j int) bool { return before(i, j) }
func (f fixed) Swap(i, j int)    { f.last = i }
func before(i, j int) bool       { return i < j }

// sortFixed gives sort.Sort an order of the package that only reads.
func (b *box) sortFixed() {
	sort.Sort(fixed{})
	b.done = true
}

// sortLibFixed gives it one of another package of the module.
func (b *box) sortLibFixed() {
	sort.Sort(lib.Fixed{N: 2})
	b.done = true
}

// order counts its swaps in a variable of the package.
type order struct{}

var swaps int

func (order) Len() int           { return 2 }
func (order) Less(i, j int) bool { return i > j }
func (order) Swap(i, j int)      { swaps++ }

func (b *box) sortOrder() { sort.Sort(order{}) }

// sortLibCounted gives sort.Sort an order of another package of the
// module that counts.
func (b *box) sortLibCounted() { sort.Sort(lib.Counted{}) }

// noting counts its swaps through a function of the package.
type noting struct{}

func (noting) Len() int           { return 2 }
func (noting) Less(i, j int) bool { return i > j }
func (noting) Swap(i, j int)      { note() }

func note() { swaps++ }

func (b *box) sortNoting() { sort.Sort(noting{}) }

// discard is a writer that keeps nothing.
type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }

// writeDiscard gives io.WriteString a writer of the package that only
// reads.
func (b *box) writeDiscard() {
	_, _ = io.WriteString(discard{}, "x")
	b.done = true
}

// wrapped writes to the writer it holds, which may be anything.
type wrapped struct{ inner io.Writer }

func (w wrapped) Write(p []byte) (int, error) { return w.inner.Write(p) }

func (b *box) writeWrapped() { _, _ = io.WriteString(wrapped{inner: discard{}}, "x") }

// marking records each write through a pointer it holds.
type marking struct{ at *int }

func (m marking) Write(p []byte) (int, error) {
	*m.at = len(p)
	return len(p), nil
}

func (b *box) writeMarking() { _, _ = io.WriteString(marking{}, "x") }

// tee is a handler that passes each record on to the handler it holds.
type tee struct{ inner slog.Handler }

func (t *tee) Enabled(ctx context.Context, level slog.Level) bool {
	return t.inner.Enabled(ctx, level)
}

func (t *tee) Handle(ctx context.Context, r slog.Record) error { return t.inner.Handle(ctx, r) }

func (t *tee) WithAttrs(attrs []slog.Attr) slog.Handler { return &tee{inner: t.inner.WithAttrs(attrs)} }

func (t *tee) WithGroup(name string) slog.Handler { return &tee{inner: t.inner.WithGroup(name)} }

// logTee makes a logger around it, which slog.New keeps to call later.
func (b *box) logTee() {
	_ = slog.New(&tee{inner: slog.Default().Handler()})
	b.done = true
}

// rebinding counts in its own copies of its parameters.
type rebinding struct{}

func (rebinding) Len() int { return 2 }
func (rebinding) Less(i, j int) bool {
	i++
	return i > j
}
func (rebinding) Swap(i, j int) {}

// sortRebinding gives sort.Sort an order that only sets its parameters
// again.
func (b *box) sortRebinding() {
	sort.Sort(rebinding{})
	b.done = true
}

// sortAnonymous gives sort.Sort a struct of no name that gets the Swap of
// order, which counts.
func (b *box) sortAnonymous() { sort.Sort(struct{ order }{}) }

// shadowing declares a name of its own spelled as the package's count in
// one block, and counts in the package's in another.
type shadowing struct{}

func (shadowing) Len() int           { return 2 }
func (shadowing) Less(i, j int) bool { return i > j }
func (shadowing) Swap(i, j int) {
	if i > j {
		swaps := 0
		_ = swaps
	}
	swaps++
}

func (b *box) sortShadowing() { sort.Sort(shadowing{}) }

// hook is a function of the package held in a variable.
var hook = note

// starred calls what a pointer to the hook holds.
type starred struct{}

func (starred) Len() int           { return 2 }
func (starred) Less(i, j int) bool { return i > j }
func (starred) Swap(i, j int) {
	f := &hook
	(*f)()
}

func (b *box) sortStarred() { sort.Sort(starred{}) }

// appending writes each write into the array of the buffer it holds.
type appending struct{ buf []byte }

func (a appending) Write(p []byte) (int, error) {
	a.buf = append(a.buf[:0], p...)
	return len(p), nil
}

func (b *box) writeAppending() { _, _ = io.WriteString(appending{}, "x") }

// tally is a count a writer gets through an embedded pointer.
type tally struct{ n int }

// promoting counts its writes in the tally it embeds by pointer.
type promoting struct{ *tally }

func (p promoting) Write(q []byte) (int, error) {
	p.n++
	return len(q), nil
}

func (b *box) writePromoting() { _, _ = io.WriteString(promoting{}, "x") }

// forwarding passes each write on to the writer it holds through a
// library.
type forwarding struct{ inner io.Writer }

func (f forwarding) Write(p []byte) (int, error) { return io.WriteString(f.inner, string(p)) }

func (b *box) writeForwarding() { _, _ = io.WriteString(forwarding{inner: discard{}}, "x") }

// ranging counts its writes in the package's count as a range sets it.
type ranging struct{}

var written int

func (ranging) Write(p []byte) (int, error) {
	for written = range p {
	}
	return len(p), nil
}

func (b *box) writeRanging() { _, _ = io.WriteString(ranging{}, "x") }

// failing says the error it holds when it fails.
type failing struct{ err error }

func (f failing) Write(p []byte) (int, error) { return 0, errors.New(f.err.Error()) }

func (b *box) writeFailing() { _, _ = io.WriteString(failing{err: io.EOF}, "x") }

// embedding gets its Write from the writer it embeds, which may be
// anything.
type embedding struct{ io.Writer }

func (b *box) writeEmbedding() { _, _ = io.WriteString(embedding{discard{}}, "x") }

// aliasing appends to a local name for the array of the buffer it holds.
type aliasing struct{ buf []byte }

func (a aliasing) Write(p []byte) (int, error) {
	buf := a.buf[:0]
	buf = append(buf, p...)
	return len(buf), nil
}

func (b *box) writeAliasing() { _, _ = io.WriteString(aliasing{}, "x") }

// copying passes each write on through a local copy of the writer it
// holds.
type copying struct{ inner io.Writer }

func (c copying) Write(p []byte) (int, error) {
	inner := c.inner
	return io.WriteString(inner, string(p))
}

func (b *box) writeCopying() { _, _ = io.WriteString(copying{inner: discard{}}, "x") }

// relaying passes each write on to a writer of the package it holds as
// its own type, whose Write records through a pointer.
type relaying struct{ out marking }

func (r relaying) Write(p []byte) (int, error) { return io.WriteString(r.out, string(p)) }

func (b *box) writeRelaying() { _, _ = io.WriteString(relaying{}, "x") }

// draining reads what a channel it holds has, through a local name.
type draining struct{ ch chan int }

func (d draining) Write(p []byte) (int, error) {
	ch := d.ch
	for range ch {
	}
	return len(p), nil
}

func (b *box) writeDraining() { _, _ = io.WriteString(draining{}, "x") }

// branching counts in one of two tallies it points at, picked on a
// branch.
type branching struct{ a, b *tally }

func (w branching) Write(p []byte) (int, error) {
	q := w.a
	if len(p) > 1 {
		q = w.b
	}
	q.n++
	return len(p), nil
}

func (b *box) writeBranching() { _, _ = io.WriteString(branching{}, "x") }

// counting is a writer that counts its writes in a variable of the
// package.
type counting struct{}

func (counting) Write(p []byte) (int, error) {
	written++
	return len(p), nil
}

// writeHeld writes through an interface that holds a writer that only
// reads.
func (b *box) writeHeld() {
	b.w = discard{}
	_, _ = io.WriteString(b.w, "x")
	b.done = true
}

// writeHeldCounting writes through an interface that holds the counting
// writer.
func (b *box) writeHeldCounting() {
	b.w = counting{}
	_, _ = io.WriteString(b.w, "x")
	b.done = true
}

// pick gives the box's writer.
func pick(b *box) io.Writer { return b.w }

// writePicked writes through an interface a call gives, which holds a
// writer that only reads.
func (b *box) writePicked() {
	b.w = discard{}
	_, _ = io.WriteString(pick(b), "x")
	b.done = true
}

// collecting gathers each write into a buffer it makes itself.
type collecting struct{}

func (collecting) Write(p []byte) (int, error) {
	out := make([]byte, 0, len(p))
	out = append(out, p...)
	return len(out), nil
}

// writeCollecting gives io.WriteString a writer that appends only to a
// slice it makes.
func (b *box) writeCollecting() {
	_, _ = io.WriteString(collecting{}, "x")
	b.done = true
}

// filling reads into the buffer it holds from a reader of a library.
type filling struct {
	buf []byte
	r   *strings.Reader
}

func (f filling) Write(p []byte) (int, error) {
	_, _ = f.r.Read(f.buf)
	return len(p), nil
}

func (b *box) writeFilling() { _, _ = io.WriteString(filling{}, "x") }

// shift maps a rune and counts in a variable of the package.
func shift(r rune) rune {
	written++
	return r
}

// mapping gives strings.Map a function of the package that counts.
type mapping struct{}

func (mapping) Write(p []byte) (int, error) { return len(strings.Map(shift, string(p))), nil }

func (b *box) writeMapping() { _, _ = io.WriteString(mapping{}, "x") }

// shifter counts the runes it maps through a pointer it holds.
type shifter struct{ t *tally }

func (s shifter) shift(r rune) rune {
	s.t.n++
	return r
}

// methodMapping gives strings.Map a method value of the package.
type methodMapping struct{ s shifter }

func (m methodMapping) Write(p []byte) (int, error) {
	return len(strings.Map(m.s.shift, string(p))), nil
}

func (b *box) writeMethodMapping() { _, _ = io.WriteString(methodMapping{}, "x") }

// both writes harmlessly but counts each string it is given, which
// io.WriteString writes through WriteString where a writer has it.
type both struct{}

func (both) Write(p []byte) (int, error) { return len(p), nil }

func (both) WriteString(s string) (int, error) {
	written++
	return len(s), nil
}

func (b *box) writeBoth() { _, _ = io.WriteString(both{}, "x") }

// named says its name, which fmt prints through String.
type named struct{ name string }

func (n named) String() string { return "named " + n.name }

// printNamed prints a value whose String only reads.
func (b *box) printNamed() {
	_ = fmt.Sprint(named{name: "a"})
	b.done = true
}

// noisy counts each time it is printed.
type noisy struct{}

func (noisy) String() string {
	written++
	return "noisy"
}

func (b *box) printNoisy() { _ = fmt.Sprint(noisy{}) }

// marshaled counts each time encoding/json marshals it.
type marshaled struct{}

func (marshaled) MarshalJSON() ([]byte, error) {
	written++
	return []byte("1"), nil
}

func (b *box) marshalCounted() { _, _ = json.Marshal(marshaled{}) }

// tallying is a reader that counts its reads in a variable of the
// package.
type tallying struct{}

func (tallying) Read(p []byte) (int, error) {
	written++
	return 0, io.EOF
}

// readLimited reads all of a reader a library makes from one of its own,
// which can hold no reader of the package.
func (b *box) readLimited() {
	_, _ = io.ReadAll(io.LimitReader(strings.NewReader("x"), 1))
	b.done = true
}

// pickReader gives a reader of the package as an io.Reader.
func pickReader() io.Reader { return tallying{} }

// readPicked reads all of a reader a call of the package gives.
func (b *box) readPicked() { _, _ = io.ReadAll(pickReader()) }

// swapping swaps two buffers it made, then appends to one.
type swapping struct{}

func (swapping) Write(p []byte) (int, error) {
	a, c := make([]byte, 0, 1), make([]byte, 0, 1)
	a, c = c, a
	a = append(a, p...)
	return len(a) + len(c), nil
}

func (b *box) writeSwapping() { _, _ = io.WriteString(swapping{}, "x") }

// pair gives back the slice it is given as its second result.
func pair(s []byte) (int, []byte) { return len(s), s }

// pairing appends to the second result of pair, which is its buffer.
type pairing struct{ buf []byte }

func (w pairing) Write(p []byte) (int, error) {
	var _, buf = pair(w.buf[:0])
	buf = append(buf, p...)
	return len(buf), nil
}

func (b *box) writePairing() { _, _ = io.WriteString(pairing{}, "x") }

// switching appends to the buffer it holds, named by a type switch.
type switching struct{ buf []byte }

func (w switching) Write(p []byte) (int, error) {
	switch buf := any(w.buf[:0]).(type) {
	case []byte:
		buf = append(buf, p...)
		return len(buf), nil
	}
	return len(p), nil
}

func (b *box) writeSwitching() { _, _ = io.WriteString(switching{}, "x") }

// describing prints an any it holds, which may hold anything.
type describing struct{ item any }

func (d describing) Write(p []byte) (int, error) { return len(fmt.Sprint(d.item)), nil }

func (b *box) writeDescribing() { _, _ = io.WriteString(describing{item: noisy{}}, "x") }

// wrapped holds a value encoding/json marshals through MarshalJSON.
type wrappedJSON struct{ M marshaled }

func (b *box) marshalWrapped() { _, _ = json.Marshal(wrappedJSON{}) }

// pointerNoisy counts each time it is printed through a pointer only.
type pointerNoisy struct{}

func (*pointerNoisy) String() string {
	written++
	return "pointer"
}

// printPointerNoisy prints it as a value, which has no String.
func (b *box) printPointerNoisy() {
	_ = fmt.Sprint(pointerNoisy{})
	b.done = true
}

// readEmbedded reads all of a limited reader around a struct of no name
// that embeds the counting reader.
func (b *box) readEmbedded() { _, _ = io.ReadAll(io.LimitReader(struct{ tallying }{}, 1)) }

// writeHeldBoth writes through an interface that holds both, whose
// WriteString counts.
func (b *box) writeHeldBoth() {
	b.w = both{}
	_, _ = io.WriteString(b.w, "x")
	b.done = true
}

// printHeld prints an any the box holds, set to noisy.
func (b *box) printHeld() {
	b.v = noisy{}
	_ = fmt.Sprint(b.v)
	b.done = true
}

// reusing appends to the buffer it holds, named by a type switch and set
// again by a := that declares only another name.
type reusing struct{ buf []byte }

func (w reusing) Write(p []byte) (int, error) {
	switch buf := any(w.buf[:0]).(type) {
	case []byte:
		buf, n := append(buf, p...), len(p)
		return len(buf) + n, nil
	}
	return len(p), nil
}

func (b *box) writeReusing() { _, _ = io.WriteString(reusing{}, "x") }

// splitting passes each write on through a helper that returns the
// writer it holds with the text, given whole to io.WriteString.
type splitting struct{ inner io.Writer }

func (s splitting) split(p []byte) (io.Writer, string) { return s.inner, string(p) }

func (s splitting) Write(p []byte) (int, error) { return io.WriteString(s.split(p)) }

func (b *box) writeSplitting() { _, _ = io.WriteString(splitting{inner: discard{}}, "x") }

// spreading prints the values it holds, given as items....
type spreading struct{ items []any }

func (s spreading) Write(p []byte) (int, error) { return len(fmt.Sprint(s.items...)), nil }

func (b *box) writeSpreading() { _, _ = io.WriteString(spreading{items: []any{noisy{}}}, "x") }

// printSpread prints the values the box holds, given as items....
func (b *box) printSpread() {
	b.items = []any{noisy{}}
	_ = fmt.Sprint(b.items...)
}

// pairWriting passes each write on to a counting writer a helper returns
// with the text, given whole to io.WriteString.
type pairWriting struct{}

func (pairWriting) pair(p []byte) (counting, string) { return counting{}, string(p) }

func (w pairWriting) Write(p []byte) (int, error) { return io.WriteString(w.pair(p)) }

func (b *box) writePairWriting() { _, _ = io.WriteString(pairWriting{}, "x") }

// waiting asks the context it holds whether it is done before each
// write, and passes it on to a library.
type waiting struct{ ctx context.Context }

func (w waiting) Write(p []byte) (int, error) {
	if err := context.Cause(w.ctx); err != nil {
		return 0, err
	}
	if w.ctx.Err() != nil {
		return 0, w.ctx.Err()
	}
	return len(p), nil
}

// writeWaiting gives io.WriteString a writer that only reads its context.
func (b *box) writeWaiting() {
	_, _ = io.WriteString(waiting{ctx: context.Background()}, "x")
	b.done = true
}

// argReading reads at an offset into the buffer it holds, through a helper
// that returns both, given whole to ReadAt.
type argReading struct {
	buf []byte
	r   *strings.Reader
}

func (a argReading) args() ([]byte, int64) { return a.buf, 0 }

func (a argReading) Write(p []byte) (int, error) {
	_, _ = a.r.ReadAt(a.args())
	return len(p), nil
}

func (b *box) writeArgReading() { _, _ = io.WriteString(argReading{}, "x") }

// matching is an error that reads its message but counts each match
// errors.Is asks it for.
type matching struct{}

func (matching) Error() string { return "matching" }

func (matching) Is(target error) bool {
	written++
	return target == io.EOF
}

// checking asks errors.Is about a matching error on each write.
type checking struct{}

func (checking) Write(p []byte) (int, error) {
	if errors.Is(matching{}, io.EOF) {
		return 0, io.EOF
	}
	return len(p), nil
}

func (b *box) writeChecking() { _, _ = io.WriteString(checking{}, "x") }

// sending reads harmlessly but counts each copy io.Copy makes through
// WriteTo, which it calls where a reader has it.
type sending struct{}

func (sending) Read(p []byte) (int, error) { return 0, io.EOF }

func (sending) WriteTo(w io.Writer) (int64, error) {
	written++
	return 0, nil
}

func (b *box) copySending() { _, _ = io.Copy(io.Discard, sending{}) }

// forwardHTTP passes each request on to the handler it holds.
type forwardHTTP struct{ inner http.Handler }

func (f *forwardHTTP) ServeHTTP(rw http.ResponseWriter, r *http.Request) { f.inner.ServeHTTP(rw, r) }

// serveForwarding wraps it in a handler that times out, which keeps it to
// call for each request: it passes on what the library gives it, to a
// handler no type of the package that writes could be.
func (b *box) serveForwarding() {
	_ = http.TimeoutHandler(&forwardHTTP{inner: http.NotFoundHandler()}, time.Second, "")
	b.done = true
}

// forwardEmbedding gets its ServeHTTP from the handler it embeds.
type forwardEmbedding struct{ http.Handler }

// serveEmbedding wraps it in a handler that times out.
func (b *box) serveEmbedding() {
	_ = http.TimeoutHandler(forwardEmbedding{http.NotFoundHandler()}, time.Second, "")
	b.done = true
}

// tallyHandler is a slog handler that counts each record.
type tallyHandler struct{ n int }

func (*tallyHandler) Enabled(context.Context, slog.Level) bool { return true }

func (*tallyHandler) Handle(context.Context, slog.Record) error {
	written++
	return nil
}

func (t *tallyHandler) WithAttrs([]slog.Attr) slog.Handler { return t }

func (t *tallyHandler) WithGroup(string) slog.Handler { return t }

// loggingHTTP makes a logger around the counting slog handler for each
// request, which slog runs only from log calls.
type loggingHTTP struct{}

func (loggingHTTP) ServeHTTP(http.ResponseWriter, *http.Request) { _ = slog.New(&tallyHandler{}) }

func (b *box) serveLogging() {
	_ = http.TimeoutHandler(loggingHTTP{}, time.Second, "")
	b.done = true
}

// cacheOf is a generic type whose ServeHTTP takes a value of its type,
// which no instance can make an http.Handler.
type cacheOf[T any] struct{ v T }

func (*cacheOf[T]) ServeHTTP(T) {}

// slicing writes into an array it declares, through a slice of it.
type slicing struct{}

func (slicing) Write(p []byte) (int, error) {
	var a [1]int
	a[:][0] = len(p)
	return a[0], nil
}

func (b *box) writeSlicing() {
	_, _ = io.WriteString(slicing{}, "x")
	b.done = true
}

// slicingHeld writes into an array it points at, through a slice of it.
type slicingHeld struct{ a *[1]int }

func (s slicingHeld) Write(p []byte) (int, error) {
	s.a[:][0] = len(p)
	return len(p), nil
}

func (b *box) writeSlicingHeld() { _, _ = io.WriteString(slicingHeld{}, "x") }

// growing appends into the room of a slice it holds, which the caller's
// slice may share.
type growing struct{ buf []byte }

func (g growing) Write(p []byte) (int, error) {
	_ = strconv.AppendInt(g.buf[:0], 7, 10)
	return len(p), nil
}

func (b *box) writeGrowing() {
	buf := []byte{2, 3}
	_, _ = io.WriteString(growing{buf}, "x")
	b.n = int(buf[0])
	b.done = true
}

// heading sets an entry of a header it holds, a map the caller shares,
// directly or through a local name.
type heading struct{ h http.Header }

func (w heading) Write(p []byte) (int, error) {
	w.h.Set("k", "v")
	return len(p), nil
}

func (b *box) writeHeading() {
	h := http.Header{}
	_, _ = io.WriteString(heading{h}, "x")
	b.n = len(h)
	b.done = true
}

type headingLocal struct{ h http.Header }

func (w headingLocal) Write(p []byte) (int, error) {
	h := w.h
	h.Set("k", "v")
	return len(p), nil
}

func (b *box) writeHeadingLocal() {
	h := http.Header{}
	_, _ = io.WriteString(headingLocal{h}, "x")
	b.n = len(h)
	b.done = true
}

// formatting grows a slice it makes, reads a header it holds, and sets an
// entry of a header it makes: none of that writes what the caller holds.
type formatting struct{ h http.Header }

func (f formatting) Write(p []byte) (int, error) {
	buf := make([]byte, 0, 8)
	buf = strconv.AppendInt(buf, 7, 10)
	own := http.Header{}
	own.Set("k", f.h.Get("k"))
	return len(p) + len(buf) - len(buf), nil
}

func (b *box) writeFormatting() {
	_, _ = io.WriteString(formatting{http.Header{}}, "x")
	b.done = true
}

// buffering writes into a slice it holds through a buffer a library makes
// over it.
type buffering struct{ buf []byte }

func (f buffering) Write(p []byte) (int, error) {
	_ = bytes.NewBuffer(f.buf[:0]).WriteByte(7)
	return len(p), nil
}

func (b *box) writeBuffering() {
	_, _ = io.WriteString(buffering{[]byte{2}}, "x")
	b.done = true
}

// requesting sets basic auth on a request it builds around a header it
// holds: the request's Header is the caller's map.
type requesting struct{ h http.Header }

func (w requesting) Write(p []byte) (int, error) {
	req := http.Request{Header: w.h}
	req.SetBasicAuth("a", "b")
	return len(p), nil
}

func (b *box) writeRequesting() {
	h := http.Header{}
	_, _ = io.WriteString(requesting{h}, "x")
	b.n = len(h)
	b.done = true
}

// encoding grows slices it makes, from a string or with make, and calls
// methods of an encoding of a library that read it.
type encoding struct{}

func (encoding) Write(p []byte) (int, error) {
	prefix := []byte("prefix")
	prefix = strconv.AppendInt(prefix, 7, 10)
	text := base64.RawURLEncoding.EncodeToString(p)
	own := make([]byte, 0, 8)
	own = base64.StdEncoding.AppendEncode(own, p)
	return len(p) + len(text) - len(text) + len(prefix) - len(prefix) + len(own) - len(own), nil
}

func (b *box) writeEncoding() {
	_, _ = io.WriteString(encoding{}, "x")
	b.done = true
}

// retaining sets the words of an integer it made to a slice it holds,
// which SetBits keeps, then writes them through the integer.
type retaining struct{ words []big.Word }

func (w retaining) Write(p []byte) (int, error) {
	var z big.Int
	z.SetBits(w.words)
	z.SetInt64(7)
	return len(p), nil
}

func (b *box) writeRetaining() {
	_, _ = io.WriteString(retaining{[]big.Word{2}}, "x")
	b.done = true
}

// fieldStoring stores a header it holds into a request it made.
type fieldStoring struct{ h http.Header }

func (w fieldStoring) Write(p []byte) (int, error) {
	req := http.Request{}
	req.Header = w.h
	req.SetBasicAuth("a", "b")
	return len(p), nil
}

func (b *box) writeFieldStoring() {
	_, _ = io.WriteString(fieldStoring{http.Header{}}, "x")
	b.done = true
}

// flagging gives a pointer it holds to a flag set of a library.
type flagging struct{ n *int }

func (w flagging) Write(p []byte) (int, error) {
	flag.CommandLine.IntVar(w.n, "ifacemethods-count", 7, "")
	return len(p), nil
}

func (b *box) writeFlagging() {
	_, _ = io.WriteString(flagging{&b.n}, "x")
	b.done = true
}

// encodingInto appends an encoding into the room of a slice it holds.
type encodingInto struct{ buf []byte }

func (e encodingInto) Write(p []byte) (int, error) {
	_ = base64.StdEncoding.AppendEncode(e.buf[:0], p)
	return len(p), nil
}

func (b *box) writeEncodingInto() {
	_, _ = io.WriteString(encodingInto{[]byte{2, 3}}, "x")
	b.done = true
}

// printBasic prints a query's arguments, spread from a local slice that
// holds strings and integers: set from literals of them, set again on a
// branch, and appended to.
func (b *box) printBasic() {
	args := []any{"key", 1}
	if b.n == 0 {
		args = []any{"other", "key", 2}
	}
	args = append(args, 3)
	_ = fmt.Sprint(args...)
	b.done = true
}

// printBasicNoisy spreads a local slice one of whose elements is noisy.
func (b *box) printBasicNoisy() {
	args := []any{"key", noisy{}}
	_ = fmt.Sprint(args...)
}

// printBasicStored spreads a local slice an element of which is set
// after the literal.
func (b *box) printBasicStored() {
	args := []any{"key"}
	args[0] = noisy{}
	_ = fmt.Sprint(args...)
}

// fillArgs puts a noisy value in the slice it is given.
func fillArgs(args []any) { args[0] = noisy{} }

// printBasicFilled spreads a local slice a function of the package may
// have filled.
func (b *box) printBasicFilled() {
	args := []any{"key"}
	fillArgs(args)
	_ = fmt.Sprint(args...)
}

// tag is a string whose String counts each time it is printed.
type tag string

func (l tag) String() string {
	written++
	return string(l)
}

// printBasicLabel spreads a local slice of a string type whose String
// writes.
func (b *box) printBasicLabel() {
	args := []any{tag("key")}
	_ = fmt.Sprint(args...)
}

// printBasicAliased spreads a local slice after a noisy value is stored
// through another name, set to an append onto it. The literal has no room
// left, so the append moved to an array of its own, and the slice keeps
// its strings and integers.
func (b *box) printBasicAliased() {
	args := []any{"key", 1}
	other := append(args, 2)
	other[0] = noisy{}
	_ = fmt.Sprint(args...)
	b.done = true
}

// printBasicShared spreads a local slice after a noisy value is stored
// through another name, set to an append onto it that had room, and so
// shares its array.
func (b *box) printBasicShared() {
	args := make([]any, 1, 2)
	other := append(args, 2)
	other[0] = noisy{}
	_ = fmt.Sprint(args...)
}

// printBasicSwitched spreads a slice a type switch binds.
func (b *box) printBasicSwitched() {
	b.v = []any{noisy{}}
	switch args := b.v.(type) {
	case []any:
		_ = fmt.Sprint(args...)
	}
}

// logging replaces the first value it logs with a noisy one.
type logging struct{ testing.TB }

func (logging) Log(args ...any) { args[0] = noisy{} }

// printBasicLogged spreads a local slice into a method of an interface of
// another package, which a type of the package implements and changes an
// element through, then prints it.
func (b *box) printBasicLogged() {
	args := []any{"key"}
	var tb testing.TB = logging{}
	tb.Log(args...)
	_ = fmt.Sprint(args...)
}
