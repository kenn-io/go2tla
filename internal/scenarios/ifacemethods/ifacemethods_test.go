package ifacemethods

import (
	"io"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

// A value of the module whose methods the interface names only read, in
// the package or in another package of the module, reads as any value
// given to a call outside the package. So does one a library keeps to
// call later, as slog.New keeps a handler, which the policy judges as it
// does any value it keeps. So does an interface that holds such a value
// where the call runs, read from a field or given by a call, and a slice
// spread into the call each of whose elements holds one or a value with no
// methods.
func TestAValueWhoseMethodsReadReads(t *testing.T) {
	for _, run := range []func(*box){(*box).sortFixed, (*box).sortLibFixed, (*box).writeDiscard, (*box).logTee, (*box).sortRebinding, (*box).writeHeld, (*box).writePicked, (*box).writeCollecting, (*box).printNamed, (*box).readLimited, (*box).printPointerNoisy, (*box).writeWaiting, (*box).serveForwarding, (*box).serveEmbedding, (*box).serveLogging, (*box).writeSlicing, (*box).writeFormatting, (*box).writeEncoding, (*box).printBasic, (*box).printBasicAliased} {
		b := fresh()
		run(b)
		if !b.done {
			t.Fatal("Go does not sort")
		}
		scenariotest.Verify(t, fresh, run, "Done", func(b *box) bool { return !modelcheck.Done("a") || b.done })
		scenariotest.Breaks(t, fresh, run, "NotDone", func(b *box) bool { return !modelcheck.Done("a") || !b.done })
	}
}

// A value whose method stores into a variable of a package, directly, in
// another package of the module, through a helper or as a range sets it,
// even where a name of its own is spelled the same; stores through a
// pointer it holds or embeds, picked on a branch or not; appends to an
// array it may share, through a local name or not; receives from a
// channel it holds, through a local name or not; calls a method of an
// interface it holds, or gives one to a library, through a local name or
// not; gives a library a value of the package whose method writes; or
// calls through a pointer, gives a library a slice it holds to fill, or
// gives one a function or a method value, is refused. So is a value
// whose WriteString, String or MarshalJSON writes, which a library calls
// where the value has one, whatever its parameter's type. So is a struct of
// no name that gets such a method.
func TestAValueWhoseMethodsWriteIsRefused(t *testing.T) {
	scenariotest.Refusals(t, fresh, "Any", func(*box) bool { return true }, []scenariotest.Refusal[*box]{
		{(*box).sortOrder, "a order, whose Swap sort.Sort may call as sort.Interface, and order.Swap stores into swaps at ifacemethods.go:64, which the check does not follow"},
		{(*box).sortLibCounted, "lib.Counted.Swap stores into swaps at lib.go:"},
		{(*box).sortNoting, "noting.Swap calls note at ifacemethods.go:"},
		{(*box).writeWrapped, "wrapped.Write calls Write on an interface, which may hold anything"},
		{(*box).writeMarking, "marking.Write stores into *m.at at ifacemethods.go:"},
		{(*box).sortAnonymous, "and order.Swap stores into swaps at ifacemethods.go:"},
		{(*box).sortShadowing, "shadowing.Swap stores into swaps at ifacemethods.go:"},
		{(*box).sortStarred, "starred.Swap calls *f, a function value at ifacemethods.go:"},
		{(*box).writeAppending, "appending.Write appends to a.buf[:0], whose array may be shared"},
		{(*box).writePromoting, "promoting.Write stores into p.n at ifacemethods.go:"},
		{(*box).writeForwarding, "forwarding.Write gives f.inner, an interface that may hold anything, to io.WriteString"},
		{(*box).writeRanging, "ranging.Write stores into written at ifacemethods.go:"},
		{(*box).writeFailing, "failing.Write calls Error on an interface, which may hold anything"},
		{(*box).writeEmbedding, "whose Write it gets from an interface it holds, which may hold anything"},
		{(*box).writeAliasing, "aliasing.Write appends to buf, whose array may be shared at ifacemethods.go:"},
		{(*box).writeCopying, "copying.Write gives inner, an interface that may hold anything, to io.WriteString at ifacemethods.go:"},
		{(*box).writeRelaying, "relaying.Write gives r.out to io.WriteString at ifacemethods.go:"},
		{(*box).writeDraining, "draining.Write receives from a channel at ifacemethods.go:"},
		{(*box).writeBranching, "branching.Write stores into q.n at ifacemethods.go:"},
		{(*box).writeFilling, "filling.Write gives f.buf to strings.Reader.Read, which fills it at ifacemethods.go:"},
		{(*box).writeMapping, "mapping.Write gives shift, a func, to strings.Map at ifacemethods.go:"},
		{(*box).writeMethodMapping, "methodMapping.Write gives m.s.shift, a func, to strings.Map at ifacemethods.go:"},
		{(*box).writeBoth, "a both, whose WriteString io.WriteString may call, as a library calls WriteString on a value that has it, and both.WriteString stores into written"},
		{(*box).printNoisy, "a noisy, whose String fmt.Sprint may call, as a library calls String on a value that has it, and noisy.String stores into written"},
		{(*box).marshalCounted, "a marshaled, whose MarshalJSON json.Marshal may call, as a library calls MarshalJSON on a value that has it, and marshaled.MarshalJSON stores into written"},
		{(*box).writeSwapping, "swapping.Write appends to a, whose array may be shared"},
		{(*box).writePairing, "pairing.Write appends to buf, whose array may be shared"},
		{(*box).writeSwitching, "switching.Write appends to buf, whose array may be shared"},
		{(*box).writeReusing, "reusing.Write appends to buf, whose array may be shared"},
		{(*box).writeSplitting, "splitting.Write gives what s.split(p) holds, an interface that may hold anything, to io.WriteString"},
		{(*box).writeSpreading, "spreading.Write gives what s.items holds, an interface that may hold anything, to fmt.Sprint"},
		{(*box).writePairWriting, "pairWriting.Write gives w.pair(p) to io.WriteString at ifacemethods.go:"},
		{(*box).writeArgReading, "argReading.Write gives what a.args() holds to strings.Reader.ReadAt, which fills it"},
		{(*box).writeChecking, "checking.Write gives matching{} to errors.Is at ifacemethods.go:"},
		{(*box).writeSlicingHeld, "slicingHeld.Write stores into s.a[:][0] at ifacemethods.go:"},
		{(*box).copySending, "a sending, whose WriteTo io.Copy may call, as a library calls WriteTo on a value that has it, and sending.WriteTo stores into written"},
		{(*box).writeDescribing, "describing.Write gives d.item, an interface that may hold anything, to fmt.Sprint"},
		{(*box).marshalWrapped, "whose MarshalJSON json.Marshal may call, as a library calls MarshalJSON on a value that has it, and marshaled.MarshalJSON stores into written"},
		{(*box).writeGrowing, "growing.Write gives g.buf[:0] to strconv.AppendInt, which may write into it"},
		{(*box).writeHeading, "heading.Write calls http.Header.Set on w.h, which it may write"},
		{(*box).writeHeadingLocal, "headingLocal.Write calls http.Header.Set on h, which it may write"},
		{(*box).writeBuffering, "buffering.Write calls bytes.Buffer.WriteByte on bytes.NewBuffer(f.buf[:0]), which it may write"},
		{(*box).writeRequesting, "requesting.Write calls http.Request.SetBasicAuth on req, which it may write"},
		{(*box).writeRetaining, "retaining.Write calls big.Int.SetBits on z, which it may write"},
		{(*box).writeFieldStoring, "fieldStoring.Write calls http.Request.SetBasicAuth on req, which it may write"},
		{(*box).writeFlagging, "flagging.Write calls flag.FlagSet.IntVar on flag.CommandLine, which it may write"},
		{(*box).writeEncodingInto, "encodingInto.Write gives e.buf[:0] to base64.Encoding.AppendEncode, which may write into it"},
		{(*box).readEmbedded, "a struct{tallying}, whose Read io.LimitReader may call as io.Reader, and tallying.Read stores into written at ifacemethods.go:"},
	})
}

// An interface given to a library ends the check where it holds a type of
// the package whose methods the library may call do not only read: one
// read from a field, one a call gives, also a stub that stands in for a
// library's wrapper, and each element of a slice spread into the call,
// whatever put it there: a literal, a store after it, a function of the
// package given the slice, an append that shares its array, a type switch,
// or a type of the package behind a library's interface.
func TestAnInterfaceThatMayHoldAWritingTypeStops(t *testing.T) {
	const noisy = " holds a value of type noisy. fmt.Sprint may run noisy.String, which stores into written at ifacemethods.go:"
	for _, test := range []struct {
		run  func(*box)
		want string
	}{
		{(*box).writeHeldCounting, "b.w holds a value of type counting. io.WriteString may run counting.Write, which stores into written at ifacemethods.go:"},
		{(*box).writeHeldBoth, "b.w holds a value of type both. io.WriteString may run both.WriteString, which stores into written at ifacemethods.go:"},
		{(*box).printHeld, "b.v" + noisy},
		{(*box).readPicked, "pickReader() holds a value of type tallying. io.ReadAll may run tallying.Read, which stores into written at ifacemethods.go:"},
		{(*box).printSpread, "b.items[0]" + noisy},
		{(*box).printBasicNoisy, "args[1]" + noisy},
		{(*box).printBasicStored, "args[0]" + noisy},
		{(*box).printBasicFilled, "args[0]" + noisy},
		{(*box).printBasicLabel, "args[0] holds a value of type tag. fmt.Sprint may run tag.String, which stores into written at ifacemethods.go:"},
		{(*box).printBasicShared, "args[0]" + noisy},
		{(*box).printBasicSwitched, "args[0]" + noisy},
		{(*box).printBasicLogged, "args[0]" + noisy},
	} {
		scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, test.run, "Any", always), "", test.want)
	}
	limited := scenariotest.One(fresh, (*box).readLimited, "Any", always)
	limited.Stubs = map[string]any{"io.LimitReader": func(io.Reader, int64) io.Reader { return tallying{} }}
	scenariotest.UnfinishedBecause(t, limited, "",
		`io.LimitReader(strings.NewReader("x"), 1) holds a value of type tallying. io.ReadAll may run tallying.Read, which stores into written at ifacemethods.go:`)
}

func always(b *box) bool { return !modelcheck.Done("a") || b.done }
