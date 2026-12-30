// Package lib holds functions that change, keep and give back what they are
// given in many ways. TestGeneratedFunctions adds more, runs each, and compares
// what happened with what the analysis says can happen.
package lib

import (
	"bufio"
	"context"
	"errors"
	"io"
	"sync"
)

type Node struct {
	N, K  int
	Next  *Node
	Kids  []*Node
	ByKey map[string]*Node
	Any   any
	Data  []byte
	Queue chan *Node
	Pair  [2]*Node
	Nums  []int
	Inner Inner
}

// Inner is held by value, two deep.
type Inner struct {
	M    int
	Deep struct {
		L    int
		Row  [2]int
		Node *Node
	}
}

// Twin has the fields of a Node, so a pointer to one converts to the other.
type Twin Node

type Holder struct {
	Node *Node
	In   *Holder
	Get  func() *Node
	Doer Doer
}

type Doer interface{ Do() }

func (n *Node) Do()          { n.K++ }
func (n *Node) Self() *Node  { return n }
func (n Node) Child() *Node  { return n.Next }
func (n *Node) Link(o *Node) { n.Next = o }
func (h *Holder) Do()        { h.Node.N++ }
func (h *Holder) Pick() *Node {
	return h.Node
}

// Embeds gets the methods of a Node.
type Embeds struct{ *Node }

// Quiet has the methods of the others and changes nothing.
type Quiet struct{ Node *Node }

func (q *Quiet) Do()            { _ = q.Node.N }
func (q *Quiet) String() string { return "quiet" }

// Noisy changes its node wherever a method would be expected to read.
type Noisy struct {
	Node  *Node
	reads int
}

func (q *Noisy) Do()            { _ = q.Node.N }
func (q *Noisy) String() string { q.Node.N++; return "noisy" }
func (q *Noisy) Read(p []byte) (int, error) {
	q.Node.K++
	if q.reads++; q.reads > 3 {
		return 0, io.EOF
	}
	return min(len(p), 8), nil
}

// Sink is a writer that counts in a node.
type Sink struct{ Node *Node }

func (s Sink) Write(p []byte) (int, error) { s.Node.N++; return len(p), nil }

// Says changes its node as it is encoded.
type Says struct{ Node *Node }

func (s Says) MarshalJSON() ([]byte, error) { s.Node.K++; return []byte("1"), nil }

// Plain starts as a Node does.
type Plain struct{ N, K int }

// keepReader and readKept read through a reader the package keeps.
func keepReader(r *bufio.Reader) { stateReader = r }
func readKept()                  { _, _ = stateReader.ReadByte() }

// late holds the goroutines that go on after a function returns, until the
// caller lets them.
var (
	late     = make(chan struct{})
	lateDone sync.WaitGroup
)

func canceled() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}

// Tap calls a function it holds.
type Tap struct{ F func() }

func (t Tap) Do() { t.F() }

type NodeError struct{ Node *Node }

func (e *NodeError) Error() string { return "node" }

// FailWrite, FailRead and FailJSON fail with an error that leads to their node, and
// bumpError changes the node an error leads to.
type (
	FailWrite struct{ Node *Node }
	FailRead  struct{ Node *Node }
	FailJSON  struct{ Node *Node }
)

func (f FailWrite) Write([]byte) (int, error)   { return 0, &NodeError{f.Node} }
func (f FailJSON) MarshalJSON() ([]byte, error) { return nil, &NodeError{f.Node} }

func (f FailRead) Read([]byte) (int, error)   { return 0, &NodeError{f.Node} }
func (f FailJSON) UnmarshalJSON([]byte) error { return &NodeError{f.Node} }

// Bumps has a method that is called on a copy of it.
type Bumps struct{ Node *Node }

func (b Bumps) Do() { b.Node.N++ }

// fillArg puts a value in a list of arguments.
func fillArg(args []any, v any) { args[len(args)-1] = v }

// pours reads all of a reader, and writes to a writer. The interfaces hide it
// from the functions that call it.
type pours struct{}

func (pours) ReadFrom(r io.Reader) (int64, error) {
	n, err := r.Read(make([]byte, 1))
	return int64(n), err
}

func (pours) WriteTo(w io.Writer) (int64, error) {
	n, err := w.Write([]byte("x"))
	return int64(n), err
}

// asks does so by a method the reader or the writer may have beside.
type asks struct{}

func (asks) ReadFrom(r io.Reader) (int64, error) { return io.Copy(io.Discard, r) }
func (asks) WriteTo(w io.Writer) (int64, error) {
	n, err := io.WriteString(w, "x")
	return int64(n), err
}

// OnWriteTo and OnReadFrom change a node only in such a method.
type (
	OnWriteTo  struct{ Node *Node }
	OnReadFrom struct{ Node *Node }
)

func (OnWriteTo) Read([]byte) (int, error)             { return 0, io.EOF }
func (o OnWriteTo) WriteTo(io.Writer) (int64, error)   { o.Node.N++; return 0, nil }
func (OnReadFrom) Write(p []byte) (int, error)         { return len(p), nil }
func (o OnReadFrom) ReadFrom(io.Reader) (int64, error) { o.Node.N++; return 0, nil }

// copies writes to a writer by io.Copy.
type copies struct{}

func (copies) WriteTo(w io.Writer) (int64, error) { return io.Copy(w, nothingIn{}) }

// nothingIn is a reader with nothing in it.
type nothingIn struct{}

func (nothingIn) Read([]byte) (int, error) { return 0, io.EOF }

var (
	readerFrom io.ReaderFrom = pours{}
	writerTo   io.WriterTo   = pours{}
	askReader  io.ReaderFrom = asks{}
	askWriter  io.WriterTo   = asks{}
	copyWriter io.WriterTo   = copies{}
)

func bumpError(err error) {
	var e *NodeError
	if errors.As(err, &e) {
		e.Node.N++
	}
}

// Wrap changes its node when a chain of errors is walked.
type Wrap struct {
	Err  error
	Node *Node
}

func (w *Wrap) Error() string { return "wrap" }
func (w *Wrap) Unwrap() error { w.Node.N++; return w.Err }

// Aims writes through what is already in the target.
type Aims struct{}

func (Aims) Error() string { return "aims" }
func (Aims) As(target any) bool {
	if t, ok := target.(**NodeError); ok && *t != nil {
		(*t).Node.N++
	}
	return false
}

func id[T any](v T) T                                     { return v }
func set[T any](p *T, v T)                                { *p = v }
func zero[T any](p *T)                                    { var v T; *p = v }
func apply[T any](v T, f func(T))                         { f(v) }
func fill[M ~map[K]V, K comparable, V any](m M, k K, v V) { m[k] = v }

func each(f func(*Node), nodes ...*Node) {
	for _, n := range nodes {
		f(n)
	}
}

type Box[T any] struct{ V T }

func (b *Box[T]) Put(v T) { b.V = v }
func (b *Box[T]) Take() T { return b.V }

// The package state that functions share, which reset clears.
var (
	state    *Node
	stateH   *Holder
	stateRun func()
	stateGet func() *Node
	stateDo  Doer
	stateErr error
	stateCtx context.Context

	stateReader *bufio.Reader
	pool        sync.Pool
	count       int
	depth       int
)

func reset() {
	state, stateH, stateRun, stateGet, stateDo, stateErr, stateCtx = nil, nil, nil, nil, nil, nil, nil
	stateReader, reader = nil, nil
	pool, count, depth = sync.Pool{}, 0, 0
}

// enter ends a function that calls itself through the package state.
func enter() {
	if depth++; depth > 200 {
		panic(errors.New("too deep"))
	}
}

// A Func is given two nodes, a holder and a list, and gives back a node and a
// holder.
type Func func(a, b *Node, h *Holder, l []*Node) (*Node, *Holder)

type entry struct {
	Name string
	F    Func
}

// An Option puts what it holds in the node it is given.
type Option interface{ Set(*Node) }

// Link links its node to another.
type Link struct{ To *Node }

func (l Link) Set(n *Node) { n.Next = l.To }

// Both applies two options.
type Both struct{ A, B Option }

func (b Both) Set(n *Node) { b.A.Set(n); b.B.Set(n) }

// opened gives a new node the options were applied to.
func opened(os ...Option) *Node {
	n := new(Node)
	for _, o := range os {
		enter()
		o.Set(n)
	}
	return n
}

var stateFill func(*Node)

// flip gives one answer and then the other.
func flip() bool { flipped = !flipped; return flipped }

var flipped bool

// Gives puts its node in the target of errors.As.
type Gives struct{ Node *Node }

func (Gives) Error() string { return "gives" }
func (g Gives) As(target any) bool {
	t, ok := target.(**NodeError)
	if ok {
		*t = &NodeError{g.Node}
	}
	return ok
}

// AimsAt changes the node its target held, and has one of its own.
type AimsAt struct{ Node *Node }

func (AimsAt) Error() string { return "aims" }
func (e AimsAt) As(target any) bool {
	if t, ok := target.(**NodeError); ok && *t != nil {
		(*t).Node.N++
	}
	return false
}

// Plank has the fields of a Box of nodes.
type Plank struct{ V *Node }

// byAny calls Do on a pointer of any type, behind an interface.
func byAny[T any](p *T) { doAny(p) }

func doAny(v any) {
	if d, ok := v.(Doer); ok {
		d.Do()
	}
}

// doEach calls Do on each element, by its type, and doEachAny behind an any.
func doEach[T Doer](ds []T) {
	for _, d := range ds {
		d.Do()
	}
}

func doEachAny[T any](ds []T) {
	for _, d := range ds {
		doAny(d)
	}
}
