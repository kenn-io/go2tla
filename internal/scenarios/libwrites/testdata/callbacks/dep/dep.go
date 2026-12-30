// Package dep is a library that runs the funcs it is given on bytes.
package dep

import (
	"fmt"
	"io"
	"reflect"
)

// Options holds a func that edits bytes.
type Options struct{ Edit func([]byte) }

// Receiver holds a func that its Run runs.
type Receiver struct{ Edit func([]byte) }

// Run runs the receiver's func on b.
func (r Receiver) Run(b []byte) { r.Edit(b) }

// Variadic runs the last func it is given on b.
func Variadic(b []byte, f ...func([]byte)) { f[len(f)-1](b) }

// Pointer runs the func f points to on b.
func Pointer(b []byte, f *func([]byte)) { (*f)(b) }

// Box runs the options' func on b.
func Box(b []byte, opt Options) { opt.Edit(b) }

// Chan runs the func it receives on b.
func Chan(b []byte, f <-chan func([]byte)) { (<-f)(b) }

// Generic runs f, of a type whose core is a func, on b.
func Generic[F ~func([]byte)](b []byte, f F) { f(b) }

// Reflect calls f, a func held in a reflect.Value, on b.
func Reflect(b []byte, f reflect.Value) { f.Call([]reflect.Value{reflect.ValueOf(b)}) }

// Plain runs f on b.
func Plain(b []byte, f func([]byte)) { f(b) }

type hooks struct{ Edit func([]byte) }

// Promoted holds a func through an unexported embedded struct, whose
// field it promotes.
type Promoted struct{ hooks }

// Run runs the promoted func on b.
func (p Promoted) Run(b []byte) { p.Edit(b) }

// Counter counts bytes and runs nothing.
type Counter struct{ seen int }

// Count reads b.
func (c *Counter) Count(b []byte) int { c.seen += len(b); return len(b) }

// Runner applies itself to bytes.
type Runner interface{ Apply([]byte) }

// Interface applies r to b.
func Interface(b []byte, r Runner) { r.Apply(b) }

// InterfaceSlice applies the first runner to b.
func InterfaceSlice(b []byte, rs []Runner) { rs[0].Apply(b) }

// Edit is a func that runs as a Runner.
type Edit func([]byte)

// Apply runs the func on b.
func (f Edit) Apply(b []byte) { f(b) }

// Any runs f on b where it holds a func([]byte).
func Any(b []byte, f any) {
	if g, ok := f.(func([]byte)); ok {
		g(b)
	}
}

// AnyList runs the first of fs on b where it holds a func([]byte).
func AnyList(b []byte, fs []any) {
	if g, ok := fs[0].(func([]byte)); ok {
		g(b)
	}
}

// Dynamic holds anything.
type Dynamic struct{ Edit any }

// BoxedAny runs what d holds on b where it is a func([]byte).
func BoxedAny(b []byte, d Dynamic) {
	if g, ok := d.Edit.(func([]byte)); ok {
		g(b)
	}
}

// DynamicReceiver holds anything its Run runs.
type DynamicReceiver struct{ Edit any }

// Run runs what the receiver holds on b, a func([]byte).
func (r DynamicReceiver) Run(b []byte) { r.Edit.(func([]byte))(b) }

// Sink takes bytes.
type Sink interface{ Put([]byte) }

// Store puts b into s.
func Store(b []byte, s Sink) { s.Put(b) }

// Describe gives b's length; it calls nothing it is given.
func Describe(b []byte, v any) int { return len(b) }

// Put stores v into dst.
func Put(dst *any, v any) { *dst = v }

// Pair holds a Stringer and a Runner.
type Pair struct {
	S fmt.Stringer
	R Runner
}

// Pairs applies the pair's runner to b.
func Pairs(b []byte, p Pair) { p.R.Apply(b) }

// Nested applies r to the first of bs.
func Nested(bs [][]byte, r Runner) { r.Apply(bs[0]) }

// WriteAny writes b to v where it is an io.Writer.
func WriteAny(b []byte, v any) {
	if w, ok := v.(io.Writer); ok {
		_, _ = w.Write(b)
	}
}

// GenericRunner applies r, of a type the constraint makes a Runner, to b.
func GenericRunner[T Runner](b []byte, r T) { r.Apply(b) }

// ChanAny runs the func it receives on b.
func ChanAny(b []byte, c chan any) { (<-c).(func([]byte))(b) }

// Bytes is a library's own name for bytes.
type Bytes []byte

// Sink2 takes Bytes.
type Sink2 interface{ Put2(Bytes) }

// Store2 puts b into s.
func Store2(b Bytes, s Sink2) { s.Put2(b) }

// Pull reads a byte from r into a buffer of its own.
func Pull(r io.Reader) int {
	buf := make([]byte, 1)
	n, _ := r.Read(buf)
	return n
}

// Keys applies each runner the map holds as a key to b.
func Keys(b []byte, m map[Runner]bool) {
	for r := range m {
		r.Apply(b)
	}
}

// RunnerReceiver holds a Runner its Run applies.
type RunnerReceiver struct{ R Runner }

// Run applies the runner to b.
func (rr RunnerReceiver) Run(b []byte) { rr.R.Apply(b) }

// Show reads what s gives.
func Show(b []byte, s fmt.Stringer) int { return len(b) + len(s.String()) }
