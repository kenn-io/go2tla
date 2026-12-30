// Package helper gives the library funcs that write the bytes it is given.
package helper

import (
	"bytes"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"slices"

	"example.com/dep"
)

func edit(b []byte) { b[0] = 7 }

// Variadic gives edit as a variadic func.
func Variadic(b []byte) { dep.Variadic(b, edit) }

// Pointer gives a pointer to edit.
func Pointer(b []byte) { f := edit; dep.Pointer(b, &f) }

// Box gives edit in an options struct.
func Box(b []byte) { dep.Box(b, dep.Options{Edit: edit}) }

// Receiver calls a method of a value that holds edit.
func Receiver(b []byte) { r := dep.Receiver{Edit: edit}; r.Run(b) }

// Chan sends edit on a channel it gives.
func Chan(b []byte) {
	c := make(chan func([]byte), 1)
	c <- edit
	dep.Chan(b, c)
}

func generic[F ~func([]byte)](b []byte, f F) { dep.Generic(b, f) }

// Generic gives edit as a value of a type parameter.
func Generic(b []byte) { generic(b, edit) }

// Reflect gives edit in a reflect.Value.
func Reflect(b []byte) { dep.Reflect(b, reflect.ValueOf(edit)) }

// Literal gives a func written in the call, which only reads.
func Literal(b []byte) { dep.Plain(b, func(p []byte) { _ = len(p) }) }

// LiteralEdit gives a func written in the call, which writes.
func LiteralEdit(b []byte) { dep.Plain(b, func(p []byte) { p[0] = 7 }) }

// Promoted sets a func the library type promotes from an unexported
// embedded field, then has it run.
func Promoted(b []byte) {
	var p dep.Promoted
	p.Edit = edit
	p.Run(b)
}

type wrapped struct {
	dep.Counter
	Hook func()
}

// Counted calls a method the wrapper promotes from a library value that
// holds no func; the wrapper's own hook is not the method's to run.
func Counted(b []byte) int {
	w := &wrapped{Hook: func() {}}
	return w.Count(b)
}

// Agent reads the user agent of the request it is given.
func Agent(r *http.Request) string { return r.UserAgent() }

type editor struct{}

func (editor) Apply(b []byte) { edit(b) }

type reading struct{}

func (reading) Apply(b []byte) { _ = len(b) }

// MethodIface gives the library a value of the module whose Apply writes.
func MethodIface(b []byte) { dep.Interface(b, editor{}) }

// MethodRead gives it one whose Apply only reads.
func MethodRead(b []byte) { dep.Interface(b, reading{}) }

// InterfaceList gives it a library func type wrapping edit.
func InterfaceList(b []byte) { dep.InterfaceSlice(b, []dep.Runner{dep.Edit(edit)}) }

// AnyLocal gives it edit in an any it keeps in a local.
func AnyLocal(b []byte) {
	var fn any = edit
	dep.Any(b, fn)
}

// AnyList gives it edit in a slice of any.
func AnyList(b []byte) { dep.AnyList(b, []any{edit}) }

// BoxAny gives it edit in an any field of a library struct.
func BoxAny(b []byte) { dep.BoxedAny(b, dep.Dynamic{Edit: edit}) }

// RecvAny calls a method of a library value that holds edit in an any.
func RecvAny(b []byte) {
	r := dep.DynamicReceiver{Edit: edit}
	r.Run(b)
}

// Described gives it a number as an any.
func Described(b []byte) int { return dep.Describe(b, 3) }

// Stored gives it the Sink it is given, which a type of the module in
// another package may be.
func Stored(b []byte, s dep.Sink) { dep.Store(b, s) }

// DescribedAny gives it the any it is given.
func DescribedAny(b []byte, v any) int { return dep.Describe(b, v) }

// DecodedAny decodes b, through a decoder of a reader of it, into an any
// it declares, which the decoder fills with values of its own.
func DecodedAny(b []byte) {
	dec := jsontext.NewDecoder(bytes.NewReader(b))
	var v any
	_ = json.UnmarshalDecode(dec, &v)
}

// StoredAny has the library store edit into an any it declares, then
// gives the library the any.
func StoredAny(b []byte) {
	var v any
	dep.Put(&v, edit)
	dep.Any(b, v)
}

// FieldStored stores edit into an any field of a local struct.
func FieldStored(b []byte) {
	var d dep.Dynamic
	d.Edit = edit
	dep.BoxedAny(b, d)
}

// AliasStored stores edit through another name for a local slice.
func AliasStored(b []byte) {
	xs := []any{nil}
	ys := xs
	ys[0] = edit
	dep.AnyList(b, xs)
}

// Paired gives the library the pair it is given.
func Paired(b []byte, p dep.Pair) { dep.Pairs(b, p) }

// Embedded gives it a struct of no name that embeds editor.
func Embedded(b []byte) { dep.Interface(b, struct{ editor }{}) }

// NestedApply gives it b in a slice of slices beside editor.
func NestedApply(b []byte) { dep.Nested([][]byte{b}, editor{}) }

type scribbler struct{}

func (scribbler) String() string { return "s" }

func (scribbler) Write(p []byte) (int, error) { p[0] = 7; return len(p), nil }

// Narrowed keeps a scribbler as a Stringer, then gives it as an any.
func Narrowed(b []byte) {
	var s fmt.Stringer = scribbler{}
	dep.WriteAny(b, s)
}

// GenericApplied gives editor where the library takes a T Runner.
func GenericApplied(b []byte) { dep.GenericRunner(b, editor{}) }

// Channeled sends edit on a channel of any it gives the library.
func Channeled(b []byte) {
	c := make(chan any, 1)
	c <- edit
	dep.ChanAny(b, c)
}

// Stored2 gives the library the Sink2 it is given.
func Stored2(b []byte, s dep.Sink2) { dep.Store2(b, s) }

type onlyPtr struct{}

func (*onlyPtr) Write(p []byte) (int, error) { p[0] = 7; return len(p), nil }

// DescribedValue gives the library a value whose Write only a pointer
// has, which an interface holding the value cannot call.
func DescribedValue(b []byte) int { return dep.Describe(b, onlyPtr{}) }

// Args is a slice of values.
type Args []any

// EditRunner gives a Runner whose Apply writes.
func EditRunner() dep.Runner { return editor{} }

// noisyReader writes what it reads into.
type noisyReader struct{}

func (noisyReader) Read(p []byte) (int, error) { p[0] = 7; return 1, nil }

// NoisyReader gives a reader of the package.
func NoisyReader() io.Reader { return noisyReader{} }

// Pulled gives the library the reader it is given, which reads into a
// buffer of the library's.
func Pulled(r io.Reader) int { return dep.Pull(r) }

type failure struct{ msg string }

func (f failure) Error() string { return f.msg }

func errOf() error { return failure{"x"} }

// Wrapped formats b beside an error a function of the package gives.
func Wrapped(b []byte) error { return fmt.Errorf("%s: %w", b, errOf()) }

// ConvertedAlias stores edit through a conversion of a local slice.
func ConvertedAlias(b []byte) {
	xs := []any{nil}
	ys := Args(xs)
	ys[0] = edit
	dep.AnyList(b, xs)
}

// KeyStored stores editor as a key of a local map.
func KeyStored(b []byte) {
	m := map[dep.Runner]bool{}
	m[editor{}] = true
	dep.Keys(b, m)
}

// Copied copies edit into a local slice.
func Copied(b []byte) {
	xs := []any{nil}
	copy(xs, []any{edit})
	dep.AnyList(b, xs)
}

type dual struct{}

func (dual) String() string { return "d" }

func (dual) Apply(b []byte) { b[0] = 7 }

// Dual gives one local as both a Stringer and a Runner.
func Dual(b []byte) {
	var r interface {
		fmt.Stringer
		dep.Runner
	} = dual{}
	dep.Pairs(b, dep.Pair{S: r, R: r})
}

type outer struct{ dep.RunnerReceiver }

// PromotedRunner calls a method a wrapper promotes from a library value
// that holds edit as a Runner.
func PromotedRunner(b []byte) {
	w := outer{dep.RunnerReceiver{R: dep.Edit(edit)}}
	w.Run(b)
}

// AppendedAdapter appends a library func type wrapping edit to a local
// slice of Runners.
func AppendedAdapter(b []byte) {
	rs := []dep.Runner{}
	rs = append(rs, dep.Edit(edit))
	dep.InterfaceSlice(b, rs)
}

// Replaced has a library put edit into a local slice.
func Replaced(b []byte) {
	xs := []any{nil}
	xs = slices.Replace(xs, 0, 1, any(edit))
	dep.AnyList(b, xs)
}

type view struct{ B []byte }

func (v view) String() string { v.B[0] = 7; return "v" }

// NilChecked gives the library a Stringer of b it checks for nil.
func NilChecked(b []byte) {
	var s fmt.Stringer = view{B: b}
	if s != nil {
		dep.Show(b, s)
	}
}

// ElementView formats a slice of views of b.
func ElementView(b []byte) { _ = fmt.Sprint([]view{{B: b}}) }

// views is a named slice of views.
type views []view

// NamedViews formats a named slice of views of b.
func NamedViews(b []byte) { _ = fmt.Sprint(views{{B: b}}) }

// rows is a named slice of structs that hold a view.
type rows []struct{ V view }

// FieldViews formats rows of a view of b.
func FieldViews(b []byte) { _ = fmt.Sprint(rows{{V: view{B: b}}}) }
