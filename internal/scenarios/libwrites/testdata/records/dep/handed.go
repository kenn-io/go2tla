package dep

import (
	"context"
	"fmt"
	"io"
	"log"
	"log/slog"
	"reflect"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
)

type readerFrom struct{}

func (readerFrom) ReadFrom(r io.Reader) (int64, error) {
	n, err := r.Read(make([]byte, 1))
	return int64(n), err
}

type writerTo struct{}

func (writerTo) WriteTo(w io.Writer) (int64, error) {
	n, err := w.Write([]byte("x"))
	return int64(n), err
}

// NewReaderFrom and NewWriterTo give an object behind an interface of io.
func NewReaderFrom() io.ReaderFrom { return readerFrom{} }
func NewWriterTo() io.WriterTo     { return writerTo{} }

func callBump(v any) {
	if b, ok := v.(interface{ Bump() }); ok {
		b.Bump()
	}
}

// BumpAny calls Bump on a pointer of any type, where that has one.
func BumpAny[T any](p *T) { callBump(p) }

// Inner keeps a row, and Outer an Inner, by its type or as an any.
type (
	Inner struct{ row *Row }
	Outer struct {
		inner *Inner
		any   any
	}
)

func NewInner(r *Row) *Inner    { return &Inner{r} }
func WrapAny(v any) *Outer      { return &Outer{any: v} }
func WrapInner(i *Inner) *Outer { return &Outer{inner: i} }
func (o *Outer) BumpInner()     { o.inner.row.N++ }

// Rows keeps rows.
type Rows struct{ rows []*Row }

func (r *Rows) Keep(rows ...*Row) { r.rows = append(r.rows, rows...) }
func (r *Rows) BumpAll() {
	for _, r := range r.rows {
		r.N++
	}
}

// FromPool changes what the pool makes, and RunPool has it make something.
func FromPool(p *sync.Pool) { p.Get().(*Row).N++ }
func RunPool(p *sync.Pool)  { p.Get() }

// LogTo and SlogTo write a line.
func LogTo(l *log.Logger)   { l.Print("x") }
func SlogTo(l *slog.Logger) { l.Info("x") }

// ByAddress writes through a number that reflect makes of the pointer, and
// ByName runs a method that reflect finds.
func ByAddress(r *Row) { rowAt(reflect.ValueOf(r).Pointer()).N++ }
func ByName(r *Row) {
	reflect.ValueOf(r).MethodByName("Bump").Interface().(func())()
}

// ClearMap empties a map.
func ClearMap(m *sync.Map) { m.Clear() }

// StackInto fills the bytes.
func StackInto(b []byte) { runtime.Stack(b, false) }

// Bumper is what BumpEach calls on each of its operands.
type Bumper interface{ Bump() }

func BumpEach(bs ...Bumper) {
	for _, b := range bs {
		b.Bump()
	}
}

// TextOf asks each error for its text.
func TextOf(errs ...error) int {
	n := 0
	for _, err := range errs {
		n += len(err.Error())
	}
	return n
}

// Memo holds an error, and Describe asks it for its text.
type Memo struct{ Err error }

func Describe(r *Memo) int { return len(r.Err.Error()) }

// Tallying embeds an atomic, and its callers use the methods of that.
type Tallying struct{ atomic.Int64 }

func (t *Tallying) Raise() { t.Add(1) }
func (t *Tallying) Top()   { t.Load() }

// Assign writes through a pointer.
func Assign(n *int)  { *n = 1 }
func (r *Row) Zero() { r.N = 1 }

// BumpAll calls Bump on each element, by its type, and BumpAllAny behind an any.
func BumpAll[T Bumper](bs []T) {
	for _, b := range bs {
		b.Bump()
	}
}

func BumpAllAny[T any](bs []T) {
	for _, b := range bs {
		callBump(b)
	}
}

// BumpRows gives rows to a generic function.
func BumpRows(rs []*Row) { BumpAll(rs) }

// Meter embeds an atomic, and nothing here reads one by its value.
type Meter struct{ atomic.Uint32 }

func (m *Meter) Raise() { m.Add(1) }

// Lift adds one.
func Lift(n *atomic.Uint64) { n.Add(1) }

// Hand and Gauges embed an atomic behind a pointer.
type (
	Hand   struct{ atomic.Uint64 }
	Gauges struct{ *Hand }
)

func (g *Gauges) Raise() { g.Add(1) }

// Setter, Filler and Checked give functions that work on what they are given.
func Setter(n int) func(*Row)        { return func(r *Row) { r.N = n } }
func Filler() func([]byte) int       { return func(b []byte) int { return copy(b, "x") } }
func Checked(n int) func(*Row) error { return func(r *Row) error { r.N = n; return nil } }

// Reader gives one that only reads, and Stopper one that is given nothing.
func Reader() func(*Row) int { return func(r *Row) int { return r.N } }
func Doubler() func(int) int { return func(n int) int { return 2 * n } }
func Stopper() func()        { return func() {} }

// Extend and Settle write a time and a duration.
func Extend(at *time.Time, by time.Duration) { *at = at.Add(by) }
func Settle(d *time.Duration)                { *d = d.Round(time.Second) }

// Double writes what a method of the value gives.
func Double(r *Row) { r.N = r.Total() + 2 }

// AnySetter, Runner and Teller give functions that take an any, a function and
// an error.
func AnySetter(n int) func(any) { return func(v any) { v.(*Row).N = n } }
func Runner() func(func())      { return func(f func()) { f() } }
func Teller() func(error) int   { return func(err error) int { return len(err.Error()) } }

// Inspector gives a function that asks the error in a report for its text.
func Inspector() func(Memo) int { return func(m Memo) int { return len(m.Err.Error()) } }

// Asker gives a function that asks an error for its text.
func Asker() context.CancelCauseFunc { return func(err error) { _ = err.Error() } }

// Counted is an error that counts how often it was asked for its text.
type Counted struct{ N int }

func (c *Counted) Error() string { c.N++; return "counted" }

// Dated has a Format that is not the one fmt calls.
type Dated struct{ N int }

func (d *Dated) Format(n int) { d.N = n }

// Ask, AskAny and AskIn ask an error for its text.
func Ask(err error) int             { return len(err.Error()) }
func AskAny(v any) int              { return Ask(v.(error)) }
func AskIn(ctx context.Context) int { return AskAny(ctx.Value("failure")) }

// copied has a method that is called on a copy of it.
type copied struct{ row *Row }

func (c copied) Bump() { c.row.N++ }

func bumpIt(b Bumper) { b.Bump() }

// BumpCopy calls the method through a pointer.
func BumpCopy(r *Row) { bumpIt(&copied{r}) }

// loud changes a row as it is printed, read or written to.
type loud struct{ row *Row }

func (l loud) String() string              { l.row.N++; return "loud" }
func (l loud) Read(p []byte) (int, error)  { l.row.N++; return 0, io.EOF }
func (l loud) Write(p []byte) (int, error) { l.row.N++; return len(p), nil }

func fill(args []any, v any) { args[len(args)-1] = v }

// PrintFilled prints it from a list another function filled.
func PrintFilled(r *Row) string {
	args := [2]any{1}
	fill(args[:], loud{r})
	return fmt.Sprintf("%T %v", args[:]...)
}

// Pour and Drain give it to an object behind an interface.
var (
	from io.ReaderFrom = readerFrom{}
	to   io.WriterTo   = writerTo{}
)

func Pour(r *Row)  { _, _ = from.ReadFrom(loud{r}) }
func Drain(r *Row) { _, _ = to.WriteTo(loud{r}) }
