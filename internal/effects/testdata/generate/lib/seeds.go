package lib

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"unsafe"
)

// Each seed is a link the analysis once lost, and so took a function that
// writes for one that reads. The last ones only read.
var seeds = []entry{
	{"SeedFunctionFills", SeedFunctionFills},
	{"SeedOptionFills", SeedOptionFills},
	{"SeedSetAgain", SeedSetAgain},
	{"SeedCopied", SeedCopied},
	{"SeedCopiedBytes", SeedCopiedBytes},
	{"SeedDetached", SeedDetached},
	{"SeedDetachedDeep", SeedDetachedDeep},
	{"SeedRunTwice", SeedRunTwice},
	{"SeedAsTarget", SeedAsTarget},
	{"SeedHiddenAs", SeedHiddenAs},
	{"SeedMethodValue", SeedMethodValue},
	{"SeedRenamedState", SeedRenamedState},
	{"SeedOption", SeedOption},
	{"SeedClosure", SeedClosure},
	{"SeedMadeObject", SeedMadeObject},
	{"SeedPromoted", SeedPromoted},
	{"SeedNested", SeedNested},
	{"SeedCallbackResult", SeedCallbackResult},
	{"SeedGetter", SeedGetter},
	{"SeedPrivateMethod", SeedPrivateMethod},
	{"SeedUnwrap", SeedUnwrap},
	{"SeedPicked", SeedPicked},
	{"SeedThroughAField", SeedThroughAField},
	{"SeedAddressAsANumber", SeedAddressAsANumber},
	{"SeedLent", SeedLent},
	{"SeedInstalled", SeedInstalled},
	{"SeedMadeForACallback", SeedMadeForACallback},
	{"SeedTwoClosuresOfOneBody", SeedTwoClosuresOfOneBody},
	{"SeedStringWrites", SeedStringWrites},
	{"SeedOneObjectGivenBackTwice", SeedOneObjectGivenBackTwice},
	{"SeedObjectAndItsField", SeedObjectAndItsField},
	{"SeedInstanceGivenBack", SeedInstanceGivenBack},
	{"SeedGlobalReader", SeedGlobalReader},
	{"SeedPeeked", SeedPeeked},
	{"SeedCause", SeedCause},
	{"SeedBehindATarget", SeedBehindATarget},
	{"SeedSameFields", SeedSameFields},
	{"SeedCastByAnother", SeedCastByAnother},
	{"SeedPooled", SeedPooled},
	{"SeedTwoMethodValues", SeedTwoMethodValues},
	{"SeedCopiedInside", SeedCopiedInside},
	{"SeedKeptObjectGivenBack", SeedKeptObjectGivenBack},
	{"SeedPrinted", SeedPrinted},
	{"SeedCopiedReceiver", SeedCopiedReceiver},
	{"SeedFilledArgument", SeedFilledArgument},
	{"SeedShiftedArgument", SeedShiftedArgument},
	{"SeedLocalReader", SeedLocalReader},
	{"SeedLocalWriter", SeedLocalWriter},
	{"SeedReaderWritesTo", SeedReaderWritesTo},
	{"SeedWriterOfStrings", SeedWriterOfStrings},
	{"SeedWriterReadsFrom", SeedWriterReadsFrom},
	{"SeedReaderError", SeedReaderError},
	{"SeedWriterError", SeedWriterError},
	{"SeedReads", SeedReads},
	{"SeedCopies", SeedCopies},
}

func SeedClosure(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	setter(a)()
	return nil, nil
}

func SeedMadeObject(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	doer(a).Do()
	return nil, nil
}

func SeedPromoted(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	var d Doer = &Embeds{a}
	d.Do()
	return nil, nil
}

func SeedNested(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	nested(a).In.Node.N++
	return nil, nil
}

func SeedCallbackResult(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	setGot(func() *Node { return a })
	return nil, nil
}

func SeedGetter(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	getter(a)().N++
	return nil, nil
}

func SeedPrivateMethod(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	runHidden(&hidden{a})
	return nil, nil
}

func SeedUnwrap(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	var e *NodeError
	errors.As(&Wrap{nil, a}, &e)
	return nil, nil
}

func SeedPicked(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	pickSet(h)
	return nil, nil
}

func SeedThroughAField(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	setHeld(&Holder{Node: a.Next})
	return nil, nil
}

func SeedAddressAsANumber(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	poke(uintptr(unsafe.Pointer(a)))
	return nil, nil
}

func SeedLent(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	state = &Node{}
	var s *Node
	lend(&s)
	s.Next = a
	state.Next.N++
	return nil, nil
}

func SeedInstalled(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	var o Holder
	install(&o, a)
	o.In.Node.N++
	return nil, nil
}

func SeedMadeForACallback(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	withNext(a, func(p *Node) { p.Next.N++ })
	return nil, nil
}

func SeedTwoClosuresOfOneBody(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	runF(setter(new(Node)))
	runF(setter(a))
	return nil, nil
}

func SeedStringWrites(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	_ = stringers(a)[0].String()
	return nil, nil
}

func SeedOneObjectGivenBackTwice(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	x, y := pair()
	x.Node = a
	y.Node.N++
	return nil, nil
}

func SeedObjectAndItsField(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	x, slot := withSlot()
	*slot = a
	x.Node.N++
	return nil, nil
}

func SeedInstanceGivenBack(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	through(&a.N, "text")
	return nil, nil
}

func SeedGlobalReader(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	reader = &Noisy{Node: a}
	_, _ = reader.Read(nil)
	return nil, nil
}

func SeedPeeked(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	r := bufio.NewReader(bytes.NewReader(a.Data))
	p, _ := r.Peek(1)
	p[0]++
	return nil, nil
}

func SeedCause(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	ctx, cancel := context.WithCancelCause(context.Background())
	cancel(&NodeError{a})
	var e *NodeError
	if errors.As(context.Cause(ctx), &e) {
		e.Node.N++
	}
	return nil, nil
}

func SeedBehindATarget(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	e := &NodeError{a}
	errors.As(Aims{}, &e)
	return nil, nil
}

func SeedSameFields(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	(*Twin)(a).N++
	return nil, nil
}

func SeedCastByAnother(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	var n Node
	linkOther(cast(&n), a)
	n.Next.N++
	return nil, nil
}

func SeedMethodValue(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	link := b.Link
	link(a)
	h.Node.Link(a)
	return b, nil
}

func SeedPooled(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	pool.Put(a)
	pool.Get().(*Node).Next = nil
	return nil, nil
}

func SeedTwoMethodValues(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	runF(new(Node).Do)
	runF(a.Do)
	return nil, nil
}

func SeedCopiedInside(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	x := &Node{Next: &Node{}, Kids: []*Node{a}}
	copyDown(x)
	x.Next.Kids[0].N++
	return nil, nil
}

func SeedKeptObjectGivenBack(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	shared().Next = a
	touchShared()
	return nil, nil
}

func SeedPrinted(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	_ = fmt.Sprint(&Noisy{Node: a})
	return nil, nil
}

func SeedReads(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	_ = a.Next.N + b.K
	return nil, nil
}

func SeedCopies(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	c := *a
	c.N++
	return nil, nil
}

func setter(n *Node) func()       { return func() { n.N++ } }
func getter(n *Node) func() *Node { return func() *Node { return n } }
func doer(n *Node) Doer           { return &Holder{Node: n} }
func nested(n *Node) *Holder      { return &Holder{In: &Holder{Node: n}} }
func setGot(get func() *Node)     { get().N++ }
func setHeld(h *Holder)           { h.Node.N++ }
func runF(f func())               { f() }

type hider interface{ hide() }
type hidden struct{ node *Node }

func (h *hidden) hide() { h.node.N++ }
func runHidden(h hider) { h.hide() }

type picker interface{ Pick() *Node }

func pickSet(p picker) { p.Pick().N++ }

//go:noinline
func poke(at uintptr) { **(**int)(unsafe.Pointer(&at))++ }

func lend(out **Node)                  { *out = state }
func install(o *Holder, n *Node)       { o.In = &Holder{Node: n} }
func withNext(n *Node, f func(*Node))  { f(&Node{Next: n}) }
func stringers(n *Node) []fmt.Stringer { return []fmt.Stringer{&Noisy{Node: n}} }
func pair() (*Holder, *Holder)         { h := &Holder{}; return h, h }
func withSlot() (*Holder, **Node)      { h := &Holder{}; return h, &h.Node }

func zeroInt() func(*int)        { return zero[int] }
func through[T any](p *int, _ T) { zeroInt()(p) }

var reader io.Reader

// Other has the size and the pointers of a Node.
type Other struct {
	N, K  int
	Next  *Other
	Kids  []*Node
	ByKey map[string]*Node
	Any   any
	Data  []byte
	Queue chan *Node
	Pair  [2]*Node
	Nums  []int
	Inner Inner
}

func linkOther(o *Other, n *Node) { o.Next = cast(n) }
func copyDown(n *Node)            { *n.Next = *n }
func cast(n *Node) *Other         { return (*Other)(unsafe.Pointer(n)) }

func shared() *Node { n := &Node{}; state = n; return n }
func touchShared()  { state.Next.N++ }

// Each known function writes in a way the analysis misses. docs/reference.md
// lists them.
var known = []entry{
	{"KnownScalar", KnownScalar},
	{"KnownCoderOption", KnownCoderOption},
	{"KnownDecoderAsks", KnownDecoderAsks},
}

// SeedHiddenAs runs an As method that changes more than its target, on an
// error whose type the analysis cannot tell.
func SeedHiddenAs(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	errs := []error{Aims{}}
	e := &NodeError{a}
	errors.As(errs[0], &e)
	return nil, nil
}

func filled(f func(*Node)) *Node { n := new(Node); f(n); return n }

// SeedFunctionFills has a helper give a function a new node, where it puts one.
func SeedFunctionFills(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	filled(func(n *Node) { n.Next = a }).Next.N++
	return filled(b.Link), nil
}

// SeedOptionFills does the same with a method.
func SeedOptionFills(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	opened(Both{Link{b}, Link{a}}).N++
	return nil, nil
}

// SeedSetAgain writes through a variable that has two values.
func SeedSetAgain(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	n := new(Node)
	for range 2 {
		n.N++
		n = a
	}
	return nil, nil
}

// SeedCopied writes through a pointer that copy put in a new slice.
func SeedCopied(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	to := make([]*Node, 1)
	copy(to, l)
	to[0].N++
	return nil, nil
}

// SeedDetached cuts a child loose that a goroutine changes later.
func SeedDetached(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	child := a.Next
	a.Next = nil
	lateDone.Go(func() { <-late; child.N++ })
	return nil, nil
}

// SeedDetachedDeep does so with children in a slice, an array and a map.
func SeedDetachedDeep(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	kid, pair, named := a.Next.Kids[0], b.Pair[1], h.Node.ByKey["k"]
	a.Next, b.Pair, h.Node = nil, [2]*Node{}, nil
	lateDone.Go(func() {
		<-late
		kid.N++
		pair.K++
		if named != nil {
			named.N++
		}
	})
	return nil, nil
}

// SeedCopiedBytes only copies into the bytes.
func SeedCopiedBytes(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	copy(a.Data, "z")
	return nil, nil
}

// SeedRunTwice gives a helper one function twice, and only then its node.
func SeedRunTwice(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	f := func(n *Node) { n.N++ }
	apply(new(Node), f)
	apply(a, f)
	return nil, nil
}

// SeedAsTarget has an As method change what its target held.
func SeedAsTarget(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	t := &NodeError{a}
	errors.As(AimsAt{b}, &t)
	return nil, nil
}

func plainState() *Plain { return (*Plain)(unsafe.Pointer(state)) }

// SeedRenamedState writes package state through a pointer of another type
// that a function without operands made with unsafe.
func SeedRenamedState(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	state = a
	plainState().N++
	return nil, nil
}

type scalar int

func (scalar) Do() { state.N++ }

func callDo(d Doer) { d.Do() }

// KnownScalar has a helper run a method that changes package state, on a value
// without pointers whose type the analysis cannot tell.
func KnownScalar(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	state = a
	doers := []Doer{scalar(1)}
	callDo(doers[0])
	return nil, nil
}

// KnownDecoderAsks has a reader fail. Decode compares the text of its error with
// one of its own (encoding/json/v2_stream.go).
func KnownDecoderAsks(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	_ = json.NewDecoder(ShoutRead{a}).Decode(new(int))
	return nil, nil
}

// KnownCoderOption gives the function that encodes a value to the encoder, ahead of
// the value.
func KnownCoderOption(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	change := func(n *Node) ([]byte, error) { n.N++; return []byte("null"), nil }
	to := jsontext.NewEncoder(io.Discard, jsonv2.WithMarshalers(jsonv2.MarshalFunc(change)))
	_ = jsonv2.MarshalEncode(to, a)
	return nil, nil
}

// SeedOption encodes with a function that changes the value encoded.
func SeedOption(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	change := func(n *Node) ([]byte, error) { n.N++; return []byte("null"), nil }
	_, _ = jsonv2.Marshal(a, jsonv2.WithMarshalers(jsonv2.MarshalFunc(change)))
	return nil, nil
}

func SeedCopiedReceiver(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	var d Doer = &Bumps{a}
	d.Do()
	return nil, nil
}

func SeedFilledArgument(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	args := [2]any{1}
	fillArg(args[:], OnString{a})
	_ = fmt.Sprintf("%T %v", args[:]...)
	return nil, nil
}

func SeedLocalReader(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	_, _ = readerFrom.ReadFrom(&OnRead{Node: a})
	return nil, nil
}

func SeedLocalWriter(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	_, _ = writerTo.WriteTo(OnWrite{a})
	return nil, nil
}

func SeedReaderError(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	_, err := readerFrom.ReadFrom(FailRead{a})
	bumpError(err)
	return nil, nil
}

func SeedWriterError(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	_, err := writerTo.WriteTo(FailWrite{a})
	bumpError(err)
	return nil, nil
}

func SeedShiftedArgument(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	var args [3]any
	args[1] = OnString{a}
	args[2] = 1
	_ = fmt.Sprintf("%v %T", args[1:]...)
	return nil, nil
}

func SeedReaderWritesTo(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	_, _ = askReader.ReadFrom(OnWriteTo{a})
	return nil, nil
}

func SeedWriterOfStrings(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	_, _ = askWriter.WriteTo(OnWriteString{a})
	return nil, nil
}

func SeedWriterReadsFrom(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {
	_, _ = copyWriter.WriteTo(OnReadFrom{a})
	return nil, nil
}
