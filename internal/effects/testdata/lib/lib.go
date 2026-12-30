// Package lib holds a function for each way a call can change what it is
// given, or leave it alone.
package lib

import (
	"bufio"
	"bytes"
	"compress/flate"
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"database/sql"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net/http"
	"reflect"
	"regexp"
	"strings"
	"sync/atomic"
	"time"
	"unsafe"
)

type Node struct {
	N    int
	Data []byte
	Next *Node
	Any  any
}

type holder struct {
	node *Node
	own  []byte
}

func Read(n *Node) int { return n.N }
func Set(n *Node)      { n.N = 1 }
func SetNext(n *Node)  { set(n.Next) }

func set(n *Node) { n.N = 1 }

// Local writes a deep pointer it copied into a struct of its own.
func Local(n *Node) {
	h := holder{node: n.Next}
	h.node.N = 1
}

// Recursive functions settle together.
func Even(n *Node) {
	if n != nil {
		Odd(n.Next)
	}
}

func Odd(n *Node) {
	if n != nil {
		n.N++
		Even(n.Next)
	}
}

// Copied writes a copy.
func Copied(n *Node) int {
	c := *n
	c.N = 1
	return c.N
}

// Shared writes what a copy shares.
func Shared(n Node) { n.Data[0] = 1 }

var kept *Node

func Keep(n *Node)                { kept = n }
func Give(n *Node) *Node          { return n.Next }
func Wrap(n *Node) any            { return holder{node: n} }
func Store(into, n *Node)         { into.Next = n }
func Start(n *Node)               { go set(n) }
func Defer(n *Node)               { defer set(n) }
func Closure(n *Node)             { func() { n.N = 1 }() }
func Call(n *Node, f func(*Node)) { f(n) }
func CallSet(n *Node)             { Call(n, set) }
func CallRead(n *Node)            { Call(n, func(n *Node) { _ = n.N }) }
func Asserted(v any)              { v.(*Node).N = 1 }
func Unsafe(n *Node)              { *(*int)(unsafe.Pointer(n)) = 1 }
func Assembly(n *Node)

type hook struct{ fn func(*Node) }

// CallHook runs a function that writes, but not on n.
func CallHook(n *Node)         { runHook(&hook{set}, n) }
func runHook(h *hook, n *Node) { h.fn(&Node{}); _ = n.N }

// CallHookOn runs it on n.
func CallHookOn(n *Node)         { runHookOn(&hook{set}, n) }
func runHookOn(h *hook, n *Node) { h.fn(n) }

// CallInstalled runs a function another one put in the hook.
func CallInstalled(n *Node) { var h hook; install(&h); h.fn(n) }
func install(h *hook)       { h.fn = set }

type outer struct{ in *holder }

func (o *outer) init()  { o.in = &holder{} }
func (o *outer) inc()   { o.in.node.N = 1 }
func (o *outer) count() { _ = o.in.node.N }

// SetInner puts n in an object another function made, and writes it there.
func SetInner(n *Node)  { var o outer; o.init(); o.in.node = n; o.inc() }
func ReadInner(n *Node) { var o outer; o.init(); o.in.node = n; o.count() }

type Stamper interface{ Stamp(*Node) }

func Dynamic(n *Node, s Stamper) { s.Stamp(n) }

type reader struct{ data []byte }

func (r *reader) Read(p []byte) (int, error) { return copy(p, r.data), nil }

type buffered struct {
	r   io.Reader
	buf []byte
}

func (b *buffered) fill() { b.r.Read(b.buf) }

// Buffered fills a buffer of its own from what it is given.
func Buffered(data []byte) {
	b := &buffered{&reader{data}, make([]byte, 8)}
	b.fill()
}

// Reset stores the whole struct at once.
func (b *buffered) reset(r io.Reader) { *b = buffered{r: r, buf: make([]byte, 8)} }

func BufferedReset(data []byte) {
	b := new(buffered)
	b.reset(&reader{data})
	b.fill()
}

func Generic[M ~map[K]V, K comparable, V any](m M, k K, v V) { m[k] = v }
func UseGeneric(m map[string]int)                            { Generic(m, "a", 1) }
func Copy(m map[string]int) map[string]int {
	own := map[string]int{}
	for k, v := range m {
		Generic(own, k, v)
	}
	return own
}

// Library functions the analysis has an entry for.
func Print(n *Node) string                  { return fmt.Sprint(n) }
func Encode(n *Node) ([]byte, error)        { return json.Marshal(n) }
func Decode(b []byte) error                 { var n Node; return json.Unmarshal(b, &n) }
func DecodeInto(n *Node) error              { return json.Unmarshal([]byte("{}"), n) }
func Matches(b []byte) bool                 { return regexp.MustCompile("a").Match(b) }
func Digest(b []byte) [32]byte              { return sha256.Sum256(b) }
func Compare(b []byte) bool                 { return bytes.Equal(b, []byte("a")) }
func Reflect(n *Node)                       { reflect.ValueOf(n).Elem().Field(0).SetInt(1) }
func ReflectRead(n *Node) int               { return int(reflect.ValueOf(n).Elem().Field(0).Int()) }
func ReflectNew(n *Node)                    { reflect.New(reflect.TypeOf(n).Elem()).Elem().Field(0).SetInt(1) }
func ParseCert(b []byte) error              { _, err := x509.ParseCertificate(b); return err }
func EncodeRSA(k *rsa.PrivateKey)           { x509.MarshalPKCS1PrivateKey(k) }
func EncodeRSAAny(k *rsa.PrivateKey)        { _, _ = x509.MarshalPKCS8PrivateKey(k) }
func EncodeEC(k *ecdsa.PrivateKey)          { _, _ = x509.MarshalECPrivateKey(k) }
func VerifyEC(k *ecdsa.PublicKey)           { ecdsa.VerifyASN1(k, nil, nil) }
func Atomic(n *int64)                       { atomic.AddInt64(n, 1) }
func AtomicRead(n *int64) int64             { return atomic.LoadInt64(n) }
func Send(r *http.Request)                  { _, _ = http.DefaultClient.Do(r) }
func Query(db *sql.DB, args []any)          { _, _ = db.Exec("", args...) }
func ScanInto(rows *sql.Rows, n *int) error { return rows.Scan(n) }
func Compress(b []byte) {
	w, _ := flate.NewWriter(io.Discard, 1)
	_, _ = w.Write(b)
	_ = w.Close()
}

func AfterRead(ctx context.Context, n *Node) { context.AfterFunc(ctx, func() { _ = n.N }) }
func AfterSet(n *Node)                       { context.AfterFunc(context.Background(), func() { n.N = 1 }) }

func SignEd(k ed25519.PrivateKey) { ed25519.Sign(k, nil) }

type nodeError struct{ node *Node }

func (e *nodeError) Error() string { return "node" }

func AsRead(err error) bool { var e *nodeError; return errors.As(err, &e) }
func AsWrite(err error) {
	var e *nodeError
	if errors.As(err, &e) {
		e.node.N = 1
	}
}

func CloneMap(m map[int]*Node)     { c := maps.Clone(m); delete(c, 1); c[2] = nil }
func CloneMapDeep(m map[int]*Node) { c := maps.Clone(m); c[1].N = 1 }

// Each function below changes n through a link that crosses a call: a closure
// or an object another function made, kept or gave back.
func setter(n *Node) func()       { return func() { n.N = 1 } }
func CallSetter(n *Node)          { setter(n)() }
func reads(n *Node) func()        { return func() { _ = n.N } }
func getter(n *Node) func() *Node { return func() *Node { return n } }
func setGot(get func() *Node)     { get().N = 1 }
func SetGot(n *Node)              { setGot(func() *Node { return n }) }
func SetGetter(n *Node)           { getter(n)().N = 1 }

type doer interface{ Do() }
type setNode struct{ node *Node }

func (s *setNode) Do()     { s.node.N = 1 }
func newDoer(n *Node) doer { return &setNode{n} }
func DoMade(n *Node)       { newDoer(n).Do() }

func (n *Node) Do() { n.N = 1 }

type promoted struct{ *Node }

func DoPromoted(n *Node) { var d doer = &promoted{n}; d.Do() }

type shell struct{ in *holder }

func nested(n *Node) *shell { return &shell{&holder{node: n}} }
func SetNested(n *Node)     { nested(n).in.node.N = 1 }

type picker interface{ Pick(int) *Node }

func SetPicked(p picker) { p.Pick(0).N = 1 }

type hidden interface{ do() }

func (s *setNode) do()   { s.node.N = 1 }
func runHidden(h hidden) { h.do() }
func DoHidden(n *Node)   { runHidden(&setNode{n}) }

type wrapping struct{ node *Node }

func (w *wrapping) Error() string { return "" }
func (w *wrapping) Unwrap() error { w.node.N = 1; return nil }
func AsUnwraps(n *Node)           { var e *nodeError; errors.As(&wrapping{n}, &e) }

func setHeld(h *holder)            { h.node.N = 1 }
func SetThrough(n *Node)           { setHeld(&holder{node: n.Next}) }
func fillHolder(s *shell, n *Node) { s.in = &holder{node: n} }
func SetFilled(n *Node)            { var s shell; fillHolder(&s, n); s.in.node.N = 1 }

var shared Node

func lend(out **Node) { *out = &shared }
func SetLent(n *Node) { var s *Node; lend(&s); s.Next = n; shared.Next.N = 1 }

func withNext(n *Node, f func(*Node)) { f(&Node{Next: n}) }
func SetNextOf(n *Node)               { withNext(n, func(p *Node) { p.Next.N = 1 }) }

func poke(address uintptr)
func Poke(n *Node) { poke(uintptr(unsafe.Pointer(n))) }

func ReadGetter(n *Node) { reads(n)(); _ = getter(n)().N }

var onRun func()

// RunHook runs a function a package variable holds, which may write whatever
// another one keeps.
func RunHook() { onRun() }

var onDo doer

func DoHook()   { onDo.Do() }
func ReadHook() { _ = len(kept.Data) }

// The listed wrappers, each beside a use that writes.
func Lines(b []byte) int {
	s, n := bufio.NewScanner(bytes.NewReader(b)), 0
	for s.Scan() {
		n += len(s.Bytes())
	}
	return n
}
func LinesInto(b []byte) {
	s := bufio.NewScanner(strings.NewReader("a"))
	s.Buffer(b, 9)
	s.Scan()
}
func LinesSplit(n *Node) {
	s := bufio.NewScanner(strings.NewReader("a"))
	s.Split(func(b []byte, end bool) (int, []byte, error) { n.N++; return len(b), b, nil })
	s.Scan()
}
func LinesFrom(n *Node) { bufio.NewScanner(&counts{n}).Scan() }

type counts struct{ node *Node }

func (c *counts) Read(p []byte) (int, error)  { c.node.N++; return 0, io.EOF }
func (c *counts) Write(p []byte) (int, error) { c.node.N++; return len(p), nil }

func Tokens(b []byte)            { _, _ = jsontext.NewDecoder(bytes.NewReader(b)).ReadToken() }
func TokensFrom(n *Node)         { _, _ = jsontext.NewDecoder(&counts{n}).ReadToken() }
func EncodeTo(n *Node) error     { return jsonv2.MarshalEncode(jsontext.NewEncoder(io.Discard), n) }
func EncodeCounts(n *Node) error { return jsonv2.MarshalEncode(jsontext.NewEncoder(&counts{n}), 1) }
func EncodeWith(n *Node) error {
	_, err := jsonv2.Marshal(1, jsonv2.WithMarshalers(jsonv2.MarshalFunc(func(int) ([]byte, error) { n.N++; return nil, nil })))
	return err
}

type alias = Node

// Spelled writes memory under other names of its types.
func Spelled(n []*alias, i []interface{}) { n[0] = nil; i[0] = nil }

// Outer holds a node in a struct in an array.
type Outer struct {
	Inner [2]struct{ Node Node }
}

func SetWhole(n *Node)        { *n = Node{} }
func SetOuter(o *Outer)       { *o = Outer{} }
func SetAll(ns *[2]Node)      { *ns = [2]Node{} }
func SetTo[T any](to *T, v T) { *to = v }
func SetNodeTo(n *Node)       { SetTo(n, Node{}) }
func SendEnd(c chan<- int)    { c <- 1 }
func TakeEnd(c <-chan int)    { <-c }

var ticked = &Node{}

func (n *Node) Tick() { ticked.N++; n.N++ }

func TypeName(n *Node) error    { return fmt.Errorf("%d%% %T", 1, n) }
func TypeAndNode(n *Node) error { return fmt.Errorf("%T %v", 1, n) }

type Adder interface{ Add(int) }

func CallAdd(a Adder) { a.Add(1) }

// Fits has the method Adder names, and Other one of the same name alone.
type (
	Fits  struct{ N int }
	Other struct{ N int }
)

func (f *Fits) Add(n int)     { f.N += n }
func (o *Other) Add(n string) { o.N += len(n) }

func ParseKey(der []byte)           { _, _ = x509.ParsePKIXPublicKey(der) }
func ParseEC(der []byte)            { _, _ = x509.ParseECPrivateKey(der) }
func CheckCert(c *x509.Certificate) { _ = c.CheckSignatureFrom(c) }

func VerifyKey(k *ecdsa.PublicKey)   { _ = verify(k) }
func verify(k *ecdsa.PublicKey) bool { return ecdsa.Verify(k, nil, nil, nil) }

// Timed holds a value whose own method encodes it.
type Timed struct {
	At    time.Time
	Names []string
	Until *time.Time
	Raw   *json.RawMessage
}

func EncodeTimed(v *Timed) { _, _ = json.Marshal(v) }

// The error of an encoder is one of its package where no value has a method, and
// may lead to what a value of a type that leads to itself does.
func EncodeError(v *Timed) error  { _, err := json.Marshal(v); return fmt.Errorf("x: %w", err) }
func EncodeText(v []Timed) string { _, err := jsonv2.Marshal(v); return err.Error() }

type Tree struct {
	N    int
	Kids []*Tree
}

// Tally is an error with no pointer in it, whose text changes package state.
type Tally int

func (Tally) Error() string { *tallied++; return "tally" }

var (
	tallied *int
	rooted  *Tree
)

// PutTally and PutTallyBy put one in an error of the encoder.
func PutTally() string {
	_, err := jsonv2.Marshal(func() {})
	if e, ok := err.(*jsonv2.SemanticError); ok {
		e.Err = Tally(1)
	}
	return fmt.Sprint(err)
}
func PutTallyBy() string {
	_, err := jsonv2.Marshal(func() {})
	if e, ok := err.(*jsonv2.SemanticError); ok {
		putTally(e)
	}
	return fmt.Sprint(err)
}
func putTally(e *jsonv2.SemanticError) { e.Err = Tally(1) }

// A helper that gives an error back and leaves it in a second place gives one
// object. Each of these changes it there and asks it for its text here.
func saves(p *error) error         { _, err := jsonv2.Marshal(func() {}); *p = err; return err }
func savesGlobal() error           { _, err := jsonv2.Marshal(func() {}); lastError = err; return err }
func twice() (error, error)        { _, err := jsonv2.Marshal(func() {}); return err, err }
func boxedError() (*failed, error) { _, err := jsonv2.Marshal(func() {}); return &failed{err}, err }

type failed struct{ err error }

var lastError error

func tallyIn(err error) {
	if e, ok := err.(*jsonv2.SemanticError); ok {
		e.Err = Tally(1)
	}
}
func PutSaved() string       { var p error; err := saves(&p); tallyIn(p); return fmt.Sprint(err) }
func PutSavedGlobal() string { err := savesGlobal(); tallyIn(lastError); return fmt.Sprint(err) }
func PutTwice() string       { a, b := twice(); tallyIn(a); return fmt.Sprint(b) }
func PutBoxed() string       { f, err := boxedError(); tallyIn(f.err); return fmt.Sprint(err) }

// AskAlone has a helper that gives the error back and nothing else.
func alone(v *Timed) ([]byte, error) { return json.Marshal(v) }
func AskAlone(v *Timed) string       { _, err := alone(v); return fmt.Sprint(err) }

// SetRooted changes what a package variable leads to, through the error of a
// cycle in it.
func SetRooted() {
	if e, ok := rootedError().(*json.UnsupportedValueError); ok {
		e.Value.Interface().(*Tree).N++
	}
}
func rootedError() error { _, err := json.Marshal(rooted); return err }

func EncodeTree(v *Tree) string     { _, err := json.Marshal(v); return err.Error() }
func EncodeTreeError(v *Tree) error { _, err := json.Marshal(v); return err }
func EncodeAnyError(n *Node) error  { _, err := json.Marshal(n); return fmt.Errorf("x: %w", err) }
func EncodeAs[T any](v T) error     { _, err := json.Marshal(v); return fmt.Errorf("x: %w", err) }

// LogLine writes to the writer someone may have given the standard logger.
func LogLine() { log.Print("x") }

// Crate and Plank have the same fields, so Go converts a pointer to one into a
// pointer to the other.
type (
	Crate[T any] struct{ V T }
	Plank        struct{ V int }
)

func SetCrate(c *Crate[int]) { (*Plank)(c).V = 1 }

// Generic functions call Add on each element by its type, or behind an any. An
// interface in a list is one some code put there.
func AddEach[T Adder](as []T) {
	for _, a := range as {
		a.Add(1)
	}
}

func AddEachAny[T any](as []T) {
	for _, a := range as {
		addAny(a)
	}
}

func addAny(v any) {
	if a, ok := v.(Adder); ok {
		a.Add(1)
	}
}

func AddFits(fs []*Fits) { AddEach(fs) }
func AddHeld(v any)      { AddEach(v.([]*Fits)) }
func AddList(as []Adder) {
	for _, a := range as {
		a.Add(1)
	}
}

// The operand of a store, and of a receive in a select, has the type of a type
// parameter here.
type PointerTo[T any] interface{ ~*T }

func SetVia[P ~*T, T any](p P, v T) { *p = v }
func SetFieldVia[P interface {
	PointerTo[Node]
	Do()
}](p P) {
	(*p).N = 1
}
func TakeEither[C chan *Node | <-chan *Node](c C) (n *Node) {
	select {
	case n = <-c:
	}
	return n
}
func TakeVia[C ~chan T, T any](c C) (v T) {
	select {
	case v = <-c:
	default:
	}
	return v
}
func ReadVia[P ~*T, T any](p P) T { return *p }

func UseSetVia(n *Node)              { SetVia(n, Node{}) }
func UseSetFieldVia(n *Node)         { SetFieldVia(n) }
func SetTakenEither(c chan *Node)    { TakeEither(c).N = 1 }
func SetTaken(c chan *Node)          { TakeVia(c).N = 1 }
func CloseEnd(c chan<- int)          { close(c) }
func closeVia[C ~chan T, T any](c C) { close(c) }
func UseCloseVia(c chan int)         { closeVia(c) }
func UseReadVia(n *Node) int         { return ReadVia(n).N }
