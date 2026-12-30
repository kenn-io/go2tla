package funcfields

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenarios/funcfields/stores"
	"go.kenn.io/go2tla/internal/scenarios/funcfields/stores/arguments/other"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func counted(b *box) bool {
	return !modelcheck.Done("a") || !modelcheck.Done("b") || b.n == 2
}

// A function of the module given a value whose method calls a function
// held in a field reads the value, where its package stores into the
// field only functions of a library, and functions of the package and
// closures that reach nothing outside themselves and read what they are
// given, as one that compares an error with io.EOF: in a literal with keys
// or without, or by an assignment. So the code around the call is read,
// and a lock let go between a read and a write loses an update.
func TestAFunctionHeldInAFieldThatOnlyReads(t *testing.T) {
	for _, test := range []struct {
		run, relocked func(*box)
	}{
		{(*box).saveFiles, (*box).saveFilesRelocked},
		{(*box).savePkgreadCounted, (*box).savePkgreadRelocked},
		{(*box).saveOrdered, (*box).saveOrderedRelocked},
	} {
		b := fresh()
		test.run(b)
		if b.n != 1 {
			t.Fatalf("Go gives n %d", b.n)
		}
		scenariotest.Pair(fresh, test.run, "Counted", counted).Verify(t, "")
		scenariotest.Pair(fresh, test.relocked, "Counted", counted).ExpectViolation(t, "", "Counted")
	}
}

// Check actual writes separately from extraction. Some callbacks are unsafe
// to execute (they can panic or exit), but the model must reject them too.
func TestAFunctionHeldInAFieldThatMayWriteIsRefused(t *testing.T) {
	// The fixtures count in variables of their packages: start each run
	// from zero, so the test repeats.
	stores.Saves, stores.Current.N, stores.Seen = 0, 0, map[string]bool{}
	stores.CurrentCounter().N, stores.Runes, stores.LiteralSinkWrites = 0, 0, 0
	stores.ZeroSinkWrites, other.Written, other.Rendered, stores.PointerSinkWrites, stores.Shown = 0, 0, 0, 0, 0
	b := fresh()
	b.saveTally()
	if n := stores.TallyCount(b.tally); n != 1 {
		t.Fatalf("Go counts %d saves", n)
	}
	b.saveWiped()
	if first := stores.WipedFirst(b.wiped); first != 0 {
		t.Fatalf("Go leaves the first byte %d", first)
	}
	b.saveCaptured()
	b.saveCapturedValue()
	b.saveVariadic()
	b.saveAtomics()
	b.saveReflected()
	if stores.CapturedCount(b.captured) != 1 ||
		stores.CapturedValueCount(b.capturedValue) != 1 ||
		stores.VariadicFirst(b.variadic) != 0 ||
		stores.AtomicsCount(b.atomics) != 1 ||
		stores.ReflectedCount(b.reflected) != 1 {
		t.Fatal("Go does not write what the closures capture or are given")
	}
	b.saveGlobal()
	b.savePointer()
	b.saveHelper()
	b.saveBufferWrite()
	if stores.Saves != 1 ||
		stores.Current.N != 1 ||
		!stores.Seen["1"] ||
		stores.BufferWriteFirst(b.bufferWrite) != 0 {
		t.Fatal("Go does not write the package's state or the store's bytes")
	}
	b.saveGetter()
	b.saveMapRunes()
	b.saveLiteralSink()
	b.saveFilled()
	if stores.CurrentCounter().N != 1 ||
		stores.Runes != 1 ||
		stores.LiteralSinkWrites != 1 ||
		stores.FilledFirst(b.filled) != 'x' {
		t.Fatal("Go does not write the package's state or the store's bytes")
	}
	b.saveBufferWrap()
	b.saveZeroSink()
	b.saveWriter()
	b.saveGeneric()
	if stores.Shown != 1 {
		t.Fatal("Go does not run the type argument's String")
	}
	b.saveTuple()
	b.savePointerSink()
	b.saveError()
	b.saveLibrary()
	if stores.BufferWrapFirst(b.bufferWrap) != 'x' ||
		stores.ZeroSinkWrites != 2 ||
		other.Written != 3 ||
		stores.PointerSinkWrites != 1 ||
		other.Rendered != 1 {
		t.Fatal("Go does not write the store's bytes or the package's state")
	}
	made := stores.Made()
	_ = stores.SaveElided(made)
	if stores.ElidedFirst(made) != 0 {
		t.Fatal("Go does not write the bytes of the store the package made")
	}
	for _, test := range []struct {
		run  func(*box)
		site string
	}{
		{(*box).saveTally, "captures.go:28"},
		{(*box).saveHook, "unknown.go:18"},
		{(*box).saveAddress, "unknown.go:30"},
		{(*box).saveWiped, "bytes.go:23"},
		{(*box).saveCaptured, "captures.go:46"},
		{(*box).saveCapturedValue, "captures.go:64"},
		{(*box).saveVariadic, "bytes.go:40"},
		{(*box).saveElided, "bytes.go:118"},
		{(*box).saveAtomics, "captures.go:84"},
		{(*box).saveReflected, "captures.go:103"},
		{(*box).saveGlobal, "globals.go:18"},
		{(*box).savePointer, "globals.go:30"},
		{(*box).saveHelper, "globals.go:60"},
		{(*box).saveBufferWrite, "bytes.go:74"},
		{(*box).saveGetter, "globals.go:44"},
		{(*box).saveMapRunes, "globals.go:79"},
		{(*box).saveLiteralSink, "writers.go:24"},
		{(*box).saveFilled, "bytes.go:55"},
		{(*box).saveBufferWrap, "bytes.go:95"},
		{(*box).saveZeroSink, "writers.go:49"},
		{(*box).saveWriter, "arguments.go:21"},
		{(*box).saveExit, "stops.go:34"},
		{(*box).saveTuple, "arguments.go:35"},
		{(*box).savePointerSink, "writers.go:70"},
		{(*box).saveError, "arguments.go:47"},
		{(*box).saveLibrary, "arguments.go:60"},
		{(*box).saveArray, "stops.go:22"},
		{(*box).saveUnset, "unknown.go:84"},
		{(*box).saveGeneric, "globals.go:105"},
		{(*box).saveGuarded, "unknown.go:103"},
		{(*box).saveByValue, "unknown.go:68"},
		{(*box).saveExported, "unknown.go:53"},
		{(*box).saveNilWriter, "stops.go:55"},
		{(*box).saveCopied, "unknown.go:42"},
	} {
		scenariotest.Refused(t, scenariotest.Pair(fresh, test.run, "Any", func(*box) bool { return true }),
			"which uses it at "+test.site+" other than to read it, so")
	}
}

// A function of the module given a counter that adds to an atomic field
// of it writes it, as sync/atomic's methods change what they are called
// on. One that asks a method of its package whose name reads as a
// decoder's is read for what that method does, and only reads.
func TestALibraryMethodThePolicyDoesNotReadWrites(t *testing.T) {
	b := fresh()
	b.bump()
	b.readReady()
	if b.ctr.N.Load() != 1 || !b.ready {
		t.Fatal("Go does not add to the counter, or finds it closed")
	}
	want := "atomicbump.Bump is outside the package the check reads"
	scenariotest.Refused(t, scenariotest.Pair(fresh, (*box).bump, "Any", func(*box) bool { return true }), want)
	scenariotest.Pair(fresh, (*box).readReady, "Counted", counted).Verify(t, "")
}
