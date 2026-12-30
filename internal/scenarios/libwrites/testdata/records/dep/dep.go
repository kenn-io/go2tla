// Package dep declares records that only it can write.
package dep

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"sync"
)

type Own struct{ n int }

func New(n int) Own { return Own{n} }

func (o Own) Get() int { return o.n }
func (o *Own) Inc()    { o.n++ }

func Read(o Own) int       { return o.n }
func Use(*strings.Reader)  {}
func Reset(o *Own)         { o.n = 9 }
func IncAll(os []Own)      { os[0].n++ }
func IncMap(m map[int]Own) { m[1] = Own{m[1].n + 1} }

type counter int

func (c *counter) Inc() { *c++ }

// Promoted gets Inc from the type it embeds.
type Promoted struct{ counter }

// Page and Row lead to a record through an exported field.
type Page struct{ Rows []Own }

func (p Page) Inc() { p.Rows[0].n++ }

type Row struct {
	Count Own
	N     int
}

func (r *Row) Bump()     { r.N++ }
func (r Row) Total() int { return r.N }

// Counts and Names are shared by every copy of one.
type Counts []int

func (c Counts) Inc() { c[0]++ }

type Names map[int]string

func Rename(n Names) { n[1] = "new" }

func IncRow(r *Row) { r.Count.n++ }

type ID [2]byte

func (id *ID) Inc() { id[0]++ }

func IncIDs(ids []ID) { ids[0][0]++ }

type ownPointer = *Own

func (o ownPointer) IncAlias() { o.n++ }

// Pair holds a copy of a row before the row itself.
type Pair struct {
	Copy    Row
	Current *Row
}

func IncPairAt(p *Pair) { p.Current.Count.n++ }
func IncPair(p Pair)    { p.Current.Count.n++ }
func IncKeys(rows map[*Row]bool) {
	for r := range rows {
		r.Count.n++
	}
}

// Sealed hides a record beside a field anyone can read.
type Sealed struct {
	Label int
	count Own
}

func IncSealed(s []Sealed) { s[0].count.n++ }

// Wrap and Hold keep what they are given.
type Wrap struct{ Value any }

func IncWrap(w *Wrap) { w.Value.(*Row).Count.n++ }

type Hold struct{ Own *Own }

func IncHold(h *Hold)     { h.Own.n++ }
func IncInts(ns []int)    { ns[0]++ }
func IncEvery(vs ...*Row) { vs[0].N++ }
func IncFirst(rs []*Row)  { rs[0].N++ }

// IncAny writes a row through an interface.
func IncAny(v any) {
	if r, ok := v.(*Row); ok {
		r.N++
	}
}

// Cursor counts what was read from it.
type Cursor struct{ N int }

func (c *Cursor) Read(p []byte) (int, error) {
	c.N++
	clear(p)
	return len(p), nil
}

// Failure counts how often it was reported.
type Failure struct{ N int }

func (f *Failure) Error() string { return "failure" }

func Report(err error) {
	if w, ok := err.(Wrapped); ok {
		err = w.Err
	}
	var f *Failure
	if errors.As(err, &f) {
		f.N++
	}
}

// Wrapped keeps another error in a value.
type Wrapped struct{ Err error }

func (Wrapped) Error() string { return "wrapped" }

func IncWrapped(w Wrapped) { Report(w) }

// Visit changes a failure the context carries, itself or in an inner context.
func Visit(ctx context.Context) {
	if in, ok := ctx.Value("inner").(context.Context); ok {
		ctx = in
	}
	if f, ok := ctx.Value("failure").(*Failure); ok {
		f.N++
	}
}

// Print runs the String method of what the context carries.
func Print(ctx context.Context) string { return fmt.Sprint(ctx.Value("failure")) }

// IncDeep writes two calls down.
func IncDeep(r *Row)   { incMiddle(r) }
func incMiddle(r *Row) { incInner(&r.N) }
func incInner(n *int)  { *n++ }

// Keeper writes a row it was given earlier.
type Keeper struct{ row *Row }

func NewKeeper(r *Row) *Keeper { return &Keeper{r} }
func (k *Keeper) Set(r *Row)   { k.row = r }
func (k *Keeper) Inc()         { k.row.N++ }

// IncLater writes from a goroutine it waits for.
func IncLater(r *Row) {
	done := make(chan bool)
	go func() { r.N++; close(done) }()
	<-done
}

// Scan reads the row through a function and an interface of its own.
func Scan(r *Row) string { return apply(r, func(r *Row) string { return fmt.Sprint(r.N) }) }

func apply(r *Row, f func(*Row) string) string { return f(r) }

// Fill writes an entry of a map.
func Fill[M ~map[K]V, K comparable, V any](m M, k K, v V) { m[k] = v }

// Hidden keeps a function in a private field, and Run runs it.
type Hidden struct{ edit func([]byte) }

func NewHidden(edit func([]byte)) Hidden { return Hidden{edit} }
func Run(b []byte, h Hidden)             { h.edit(b) }

var registered *Row

// Register keeps a row in a package variable, and IncRegistered writes it.
func Register(r *Row)  { registered = r }
func IncRegistered()   { incKept(1) }
func incKept(by int)   { registered.N += by }
func Registered() bool { return registered != nil }

// Log writes a line to a buffer only the library looks into.
type Log struct {
	Data []byte
	Buf  *bytes.Buffer
}

func (l *Log) Line() { l.Buf.WriteByte('x') }

var hook func()

// Hook sets the function RunHook runs, which writes the row Register kept.
func Hook()    { hook = IncRegistered }
func RunHook() { hook() }

// ClearBytes writes a []byte under its other name.
func ClearBytes(b []uint8) { b[0] = 1 }

// Tapped tells a function what is read.
type Tapped struct {
	N   int
	tap func(*Tapped)
}

func NewTapped() *Tapped { return &Tapped{tap: func(t *Tapped) { t.N++ }} }

func (t *Tapped) Read(p []byte) (int, error) {
	t.tap(t)
	return len(p), nil
}

// EditRows changes an element of the slice it gives back.
func EditRows(rs []*Row) []*Row { rs[0].N++; return rs }

// Sink takes errors, and what NewSink makes changes the second.
type Sink interface{ Take(...error) }

type sink struct{}

func (sink) Take(errs ...error) { errs[1].(*Failure).N++ }

func NewSink() Sink { return sink{} }

func (r *Row) Raise() { r.N++ }

// Invoke calls a method of what an interface in a struct holds.
func Invoke(w Wrap) { w.Value.(interface{ Raise() }).Raise() }

// Bag gives out a map it holds.
type Bag struct{ Tags map[string]int }

func (b *Bag) All() Tags { return b.Tags }

type Tags map[string]int

func (t Tags) Set(k string) { t[k] = 1 }

// Tagger is what a Bag does.
type Tagger interface{ All() Tags }

// Remote is a tagger that leads to nothing.
type Remote struct{ id int }

func (r Remote) All() Tags { return Tags{} }

// Trace writes a stack trace into b.
func Trace(b []byte) { runtime.Stack(b, false) }

// Item counts how often it is asked whether it is zero.
type Item struct{ Asked int }

func (i *Item) IsZero() bool { i.Asked++; return true }

// Listed is encoded without an item that is zero.
type Listed struct {
	Item *Item `json:",omitzero"`
}

func Encode(l Listed) { _, _ = json.Marshal(l) }

// Pooled takes a value from an empty pool, whose New counts in r.
func Pooled(r *Row) {
	p := sync.Pool{New: func() any { r.N++; return r }}
	p.Get()
}

type jar struct{ http.CookieJar }

func (jar) Cookies(*url.URL) []*http.Cookie     { return []*http.Cookie{{Name: "a", Value: "b"}} }
func (jar) SetCookies(*url.URL, []*http.Cookie) {}

type offline struct{}

func (offline) RoundTrip(*http.Request) (*http.Response, error) { return nil, errors.New("offline") }

// Send sends a request with a cookie, which goes into its header.
func Send(r *http.Request) {
	c := http.Client{Jar: jar{}, Transport: offline{}}
	_, _ = c.Do(r)
}

// Sniff only reads the bytes.
func Sniff(b []byte) string { return http.DetectContentType(b) }

// NewPromoted is what Inc makes of the zero value.
func NewPromoted() Promoted { return Promoted{1} }

// RowSetter changes a row, and NewSetter makes one of a type of its own.
type RowSetter interface{ Set(*Row) }

type rowSetter struct{}

func (rowSetter) Set(r *Row) { r.N++ }

func NewSetter() RowSetter { return rowSetter{} }
