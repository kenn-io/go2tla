package libreads

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func counted(s *signer) bool {
	return !modelcheck.Done("a") || !modelcheck.Done("b") || s.n == 2
}

func always(*signer) bool { return true }

// A library outside the module is taken to read what a pointer it is
// given points to: &x of its own type, &T{...}, a method with a pointer
// receiver on a value the scenario holds, and a value of the package a
// logger keeps. So the code around the calls is read, and a lock that is
// let go between a read and a write loses an update.
func TestALibraryReadsWhatAPointerPointsTo(t *testing.T) {
	scenariotest.Pair(fresh, (*signer).stamp, "Counted", counted).Verify(t, "")
	scenariotest.Pair(fresh, (*signer).stampRelocked, "Counted", counted).ExpectViolation(t, "", "Counted")
	// keys.Valid reads the key, and gives either answer.
	same := func(s *signer) bool { return !modelcheck.Done("a") || s.same }
	scenariotest.Pair(fresh, (*signer).stamp, "Same", same).ExpectViolation(t, "", "Same")
	// keys.Clean changes only its own copy of the stamp, and returns it.
	cleaned := func(s *signer) bool { return !modelcheck.Done("a") || s.tag.N == 1 }
	scenariotest.Pair(fresh, (*signer).stamp, "Cleaned", cleaned).ExpectViolation(t, "", "Cleaned")
}

// A function of the module that passes what it is given on to functions
// and methods of the module that only read it reads it: Valid, which calls
// a method of crypto/ecdsa, a range over numbers, a part of a slice, a
// method with a pointer receiver, one the package keeps to itself called
// on a variable of a range, a method of math/big given the bytes, and one
// of a variable of encoding/base64 given them. A call outside the package
// gives any value, so the code around it is read, and a lock let go
// between a read and a write loses an update.
func TestAFunctionOfTheModuleThatOnlyReads(t *testing.T) {
	scenariotest.Pair(fresh, (*signer).followed, "Counted", counted).Verify(t, "")
	scenariotest.Pair(fresh, (*signer).followedRelocked, "Counted", counted).ExpectViolation(t, "", "Counted")
	// LoadPair is read: the policy gives either answer.
	scenariotest.Pair(fresh, (*signer).paired, "Counted", counted).Verify(t, "")
	pairedTrue := func(s *signer) bool { return !modelcheck.Done("a") || s.same }
	scenariotest.Pair(fresh, (*signer).paired, "PairedTrue", pairedTrue).ExpectViolation(t, "", "PairedTrue")
	pairedFalse := func(s *signer) bool { return !modelcheck.Done("a") || !s.same }
	scenariotest.Pair(fresh, (*signer).paired, "PairedFalse", pairedFalse).ExpectViolation(t, "", "PairedFalse")
	scenariotest.Pair(fresh, (*signer).checked, "Counted", counted).Verify(t, "")
	scenariotest.Pair(fresh, (*signer).quiet, "Counted", counted).Verify(t, "")
	scenariotest.Pair(fresh, (*signer).returned, "Counted", counted).Verify(t, "")
	scenariotest.Pair(fresh, (*signer).valued, "Counted", counted).Verify(t, "")
	scenariotest.Pair(fresh, (*signer).valuedRelocked, "Counted", counted).ExpectViolation(t, "", "Counted")

	// Only one caller needs the library results. The other just has
	// to increment n while the first has let go of the lock.
	control := scenariotest.Pair(fresh, (*signer).returnedRelocked, "Counted", counted)
	control.Actors["b"] = func(s *signer) {
		s.mu.Lock()
		s.n++
		s.mu.Unlock()
	}
	control.ExpectViolation(t, "", "Counted")
}

// A function of the module that stores only to value fields of what a
// pointer it is given points to fills those fields, as a library writer
// fills what it is given: the outcome keeps its value, or takes its zero
// value or a made-up one, and the items stay as they were.
func TestAFunctionThatStoresFieldsFillsThem(t *testing.T) {
	scenariotest.Pair(fresh, (*signer).settled, "Counted", counted).Verify(t, "")
	// Each stored field keeps its value, takes its zero value, or takes
	// the policy's other value; the items stay as they were.
	sample := func(s *signer) bool {
		return (s.result.Outcome == "start" || s.result.Outcome == "" || s.result.Outcome == "{text}") &&
			(s.result.Count == 5 || s.result.Count == 0 || s.result.Count == -1)
	}
	scenariotest.Pair(fresh, (*signer).settled, "Sample", sample).Verify(t, "")
	kept := func(s *signer) bool { return !modelcheck.Done("a") || s.result.Count == 5 }
	scenariotest.Pair(fresh, (*signer).settled, "Kept", kept).ExpectViolation(t, "", "Kept")
	outcomeKept := func(s *signer) bool { return !modelcheck.Done("a") || s.result.Outcome == "start" }
	scenariotest.Pair(fresh, (*signer).settled, "OutcomeKept", outcomeKept).ExpectViolation(t, "", "OutcomeKept")
	zeroed := func(s *signer) bool { return !modelcheck.Done("a") || s.result.Count != 0 }
	scenariotest.Pair(fresh, (*signer).settled, "Zeroed", zeroed).ExpectViolation(t, "", "Zeroed")
	items := func(s *signer) bool { return !modelcheck.Done("a") || s.sum == 1 }
	scenariotest.Pair(fresh, (*signer).settled, "Items", items).Verify(t, "")
	// A field a struct brings along from one it embeds by value is filled
	// where it lives.
	tallied := func(s *signer) bool { return !modelcheck.Done("a") || s.tallied.Count == 0 }
	scenariotest.Pair(fresh, (*signer).settled, "Tallied", tallied).ExpectViolation(t, "", "Tallied")
	// A nil pointer ends the check, where Go may stop.
	scenariotest.UnfinishedBecause(t, scenariotest.Pair(fresh, (*signer).settleNil, "Any", func(s *signer) bool { return s.n >= 0 }), "",
		"is given a nil *keys.Result")
}

// What is still refused: a function of the module that passes the value
// on to one that writes it, keeps it or gives it back, or to one the check
// does not follow, as itself or one past six calls deep, one that writes through a pointer a struct it
// is given by value holds, a decoder of a library given &x of a value of
// the package, and a value of the package given to a call that may call
// its methods at once.
func TestWhatALibraryMayWriteIsRefused(t *testing.T) {
	for _, test := range []scenariotest.Refusal[*signer]{
		{(*signer).reset, "which keys.Reset writes into through its parameter c at keys.go:30, where it passes it to zero, which uses it at keys.go:32 other than to read it"},
		{(*signer).zeroSame, "which keys.ZeroSame writes into through its parameter c at keys.go:"},
		{(*signer).markEach, "where it passes it to markAll, which uses it at keys.go:"},
		{(*signer).walked, "where it passes it to Walk, which the check does not follow"},
		{(*signer).deep, "where it passes it to deep1, which the check does not follow"},
		{(*signer).scanInto, "which keys.ScanInto writes into through its parameter c at encode.go:"},
		{(*signer).setEach, "where it passes it to setEach, which uses it at tight.go:"},
		{(*signer).copyOut, "where it passes it to copyOut, which uses it at tight.go:"},
		{(*signer).second, "where it passes it to zeroAll, which"},
		{(*signer).swap, "where it passes it to swapFirst, which uses it at tight.go:"},
		{(*signer).measure, "where it passes it to write, which uses it at tight.go:"},
		{(*signer).fprint, "where it passes it to printTo, which uses it at tight.go:"},
		{(*signer).raise, "where it passes it to raise, which uses it at tight.go:"},
		{(*signer).shown, "where it passes it to show, which uses it at tight.go:"},
		{(*signer).find, "where it passes it to find, which uses it at tight2.go:"},
		{(*signer).push, "where it passes it to push, which uses it at tight2.go:"},
		{(*signer).wrap, "which keys.Wrap writes into through its parameter b at tight2.go:"},
		{(*signer).embedded, "where it passes it to printWrapped, which uses it at tight2.go:"},
		{(*signer).rerun, "which keys.Rerun writes into through its parameter b at tight3.go:"},
		{(*signer).decode, "where it passes it to decodeState, which uses it at tight3.go:"},
		{(*signer).serve, "which keys.Serve writes into through its parameter c at tight3.go:"},
		{(*signer).boxed, "where it passes it to printBoxed, which uses it at tight3.go:"},
		{(*signer).plain, "where it passes it to decodePlain, which uses it at tight3.go:"},
		{(*signer).stamped, "which keys.Stamped writes into through its parameter st at tight4.go:"},
		{(*signer).decodeN, "where it passes it to decodeInt, which uses it at tight4.go:"},
		{(*signer).touched, "where it passes it to touched, which uses it at tight4.go:"},
		{(*signer).unsafe, "where it passes it to unsafeWrite, which uses it at tight4.go:"},
		{(*signer).strip, "where it passes it to strip, which uses it at proof.go:"},
		{(*signer).forward, "where it passes it to Promote, which uses it at keys.go:"},
		{(*signer).clone, "where it passes it to cloneZero, which uses it at tight4.go:"},
		{(*signer).clobber, "where it passes it to clobber, which uses it at storage.go:"},
		{(*signer).leak, "which keys.Leak writes into through its parameter p at returns.go:"},
		{(*signer).cleared, "where it passes it to cleared, which uses it at returns.go:"},
		{(*signer).wiped, "where it passes it to wiped, which uses it at locals.go:"},
		{(*signer).rewind, "where it passes it to rewind, which"},
		{(*signer).handled, "where it passes it to handleAll, which uses it at locals.go:"},
		{(*signer).redefine, "which keys.Redefine writes into through its parameter reasons at define.go:"},
		{(*signer).entries, "where it passes it to handleEntries, which uses it at locals.go:"},
		{(*signer).guarded, "where it passes it to guarded, which uses it at locals.go:"},
		{(*signer).renamed, "which keys.RenameCands writes into through its parameter cs at match.go:"},
		{(*signer).grow, "which keys.Grow writes into through its parameter r at settle.go:"},
		{(*signer).passedOn, "which keys.Forwarded writes into through its parameter r at settle.go:"},
		{(*signer).later, "is given &s.result"},
		{(*signer).tail, "where it passes it to rest, which uses it at pem.go:"},
		{(*signer).clobbered, "which keys.Clobbered writes into through its parameter cs at values.go:"},
		{(*signer).rescan, "which keys.Rescan writes into through its parameter cs at values.go:"},
		{(*signer).shadowed, "which keys.Shadowed writes into through its parameter cs at values.go:"},
		{(*signer).interned, "where it passes it to interned, which uses it at interned.go:"},
		{(*signer).kept, "where it passes it to kept, which uses it at keys.go:"},
		{(*signer).mark, "which keys.Mark writes into through its parameter s at keys.go:"},
		{(*signer).touch, "which keys.Touch writes into through its parameter s at keys.go:"},
		{(*signer).promote, "which keys.Promote writes into through its parameter e at keys.go:"},
		{(*signer).shadow, "which keys.Shadow writes into through its parameter s at keys.go:"},
		{(*signer).shadowForward, "which keys.ShadowForward writes into through its parameter s at keys.go:"},
		{(*signer).dispatched, "which keys.Both writes into through its parameter h at keys.go:"},
		{(*signer).printed, "fmt.Fprint is outside the package the check reads, and is given &recorder{…}, a *recorder, which reaches values the scenario shares"},
		{(*signer).rangeBumped, "which keys.RangeBump writes into through its parameter b at keys.go:"},
		{(*signer).varBumped, "which keys.VarBump writes into through its parameter b at keys.go:"},
		{(*signer).delegated, "which keys.Delegate writes into through its parameter b at keys.go:155, where it passes it to z.Apply, which the check does not follow"},
		{(*signer).worked, "which keys.Work writes into through its parameter c at keys.go:"},
		{(*signer).generic, "which keys.Generic writes into through its parameter c at keys.go:"},
		{(*signer).buffered, "bufio.NewWriter is outside the package the check reads, and is given &recorder{…}, a *recorder, which reaches values the scenario shares"},
		{(*signer).decodes, "asn1.Unmarshal is outside the package the check reads, and is given &c, a *config, which reaches values the scenario shares"},
		{(*signer).logsTo, "slog.NewLogLogger is outside the package the check reads, and is given s.handler, a *handler, which reaches values the scenario shares"},
	} {
		scenariotest.Refused(t, scenariotest.Pair(fresh, test.Run, "Any", always), test.Want)
	}
}

// A copy of a struct that holds a slice shares the slice's array, so a
// method called on the copy, or a function given it, writes what the
// caller holds, as Go does: such a call is refused. A method that only
// reads the copy, and one on a struct of values, are read.
func TestACopyThatSharesASliceIsWritten(t *testing.T) {
	for _, test := range []scenariotest.Refusal[*signer]{
		{(*signer).markBatch, "which keys.MarkBatch writes into through its parameter b at batch.go:"},
		{(*signer).markFirst, "which keys.MarkFirst writes into through its parameter bs at batch.go:"},
		{(*signer).handleBatch, "which keys.HandleBatch writes into through its parameter b at batch.go:"},
		{(*signer).markStored, "which keys.MarkStored writes into through its parameter b at batch.go:"},
		{(*signer).clearStored, "which keys.ClearStored writes into through its parameter c at batch.go:"},
		{(*signer).sumStored, "which keys.SumStored writes into through its parameter b at batch.go:"},
		{(*signer).copyStored, "which keys.CopyStored writes into through its parameter c at batch.go:"},
		{(*signer).clearNamed, "which keys.ClearNamed writes into through its parameter c at batch.go:"},
		{(*signer).markLocal, "which keys.MarkLocal writes into through its parameter xs at batch.go:"},
		{(*signer).markBuilt, "which keys.MarkBuilt writes into through its parameter xs at batch.go:"},
		{(*signer).markAssigned, "which keys.MarkAssigned writes into through its parameter xs at batch.go:"},
		{(*signer).markRange, "which keys.MarkRange writes into through its parameter c at batch.go:"},
		{(*signer).bumpConverted, "which keys.BumpConverted writes into through its parameter xs at batch.go:"},
		{(*signer).markKey, "which keys.MarkKey writes into through its parameter c at batch.go:"},
		{(*signer).markProjected, "which keys.MarkProjected writes into through its parameter xs at batch.go:"},
		{(*signer).sortedFirst, "which keys.SortedFirst writes into through its parameter xs at batch.go:"},
		{(*signer).bumpGeneric, "which keys.BumpGeneric writes into through its parameter xs at batch.go:"},
		{(*signer).bumpDirect, "which keys.BumpDirect writes into through its parameter xs at batch.go:"},
		{(*signer).markDirect, "which keys.MarkDirect writes into through its parameter xs at batch.go:"},
	} {
		scenariotest.Refused(t, scenariotest.Pair(fresh, test.Run, "Any", always), test.Want)
	}
	// A field or a member spelled as the parameter is no use of it.
	if _, err := scenariotest.Pair(fresh, (*signer).scratched, "Any", always).Generate("X"); err != nil {
		t.Errorf("scratched: %v", err)
	}
	scenariotest.Pair(fresh, (*signer).copies, "Counted", counted).Verify(t, "")
	scenariotest.Pair(fresh, (*signer).copiesRelocked, "Counted", counted).ExpectViolation(t, "", "Counted")
}

// The scenario calls each of these helpers itself, so the name scan reads
// them first. Each writes what it is given in a way names miss, and the
// write test refuses it; ScanAction, ScanHeader, ScanGrow and ScanEach the
// scan refuses already. ScanKeyed writes only a slice of its own, and
// ScanKept keeps the counter in a registry, which is no write through it;
// ScanCloneCount and ScanCloneDrop change only a clone's own array, and
// ScanContainsRead only reads each cloned counter.
func TestTheScanRowsAreReadByObject(t *testing.T) {
	for _, c := range []struct {
		run  func(*signer)
		name string
	}{
		{(*signer).scanDispatch, "ScanDispatch"},
		{(*signer).scanAppended, "ScanAppended"},
		{(*signer).scanNested, "ScanNested"},
		{(*signer).scanSet, "ScanSet"},
		{(*signer).scanCloned, "ScanCloned"},
		{(*signer).scanTail, "ScanTail"},
		{(*signer).scanGot, "ScanGot"},
		{(*signer).scanUnnamed, "ScanUnnamed"},
		{(*signer).scanAction, "ScanAction"},
		{(*signer).scanNew, "ScanNew"},
		{(*signer).scanTodo, "ScanTodo"},
		{(*signer).scanCopied, "ScanCopied"},
		{(*signer).scanHeader, "ScanHeader"},
		{(*signer).scanPrint, "ScanPrint"},
		{(*signer).scanTrimmed, "ScanTrimmed"},
		{(*signer).scanGrow, "ScanGrow"},
		{(*signer).scanEach, "ScanEach"},
		{(*signer).scanKeptBump, "ScanKeptBump"},
		{(*signer).scanAliasBump, "ScanAliasBump"},
		{(*signer).scanAliasCopyBump, "ScanAliasCopyBump"},
		{(*signer).scanCopyPublish, "ScanCopyPublish"},
		{(*signer).scanSendPublish, "ScanSendPublish"},
		{(*signer).scanAppendPublish, "ScanAppendPublish"},
		{(*signer).scanArrayClone, "ScanArrayClone"},
		{(*signer).scanArrayNested, "ScanArrayNested"},
		{(*signer).scanMarkThrough, "ScanMarkThrough"},
		{(*signer).scanMarkClone, "ScanMarkClone"},
		{(*signer).scanSetThrough, "ScanSetThrough"},
		{(*signer).scanClearNested, "ScanClearNested"},
		{(*signer).scanRawSet, "ScanRawSet"},
		{(*signer).scanCopyAliasPublish, "ScanCopyAliasPublish"},
		{(*signer).scanCopyPointers, "ScanCopyPointers"},
		{(*signer).scanAppendLoaded, "ScanAppendLoaded"},
		{(*signer).scanAliasChainBump, "ScanAliasChainBump"},
		{(*signer).scanAliasArrayBump, "ScanAliasArrayBump"},
		{(*signer).scanPromoted, "ScanPromoted"},
		{(*signer).scanPromotedRange, "ScanPromotedRange"},
		{(*signer).scanPromotedAppend, "ScanPromotedAppend"},
		{(*signer).scanPromotedMap, "ScanPromotedMap"},
		{(*signer).scanPromotedVar, "ScanPromotedVar"},
		{(*signer).scanContainsFunc, "ScanContainsFunc"},
		{(*signer).scanDeleteValue, "ScanDeleteValue"},
		{(*signer).scanDeleteKey, "ScanDeleteKey"},
		{(*signer).scanContainsClear, "ScanContainsClear"},
		{(*signer).scanContainsAppended, "ScanContainsAppended"},
		{(*signer).scanContainsHelper, "ScanContainsHelper"},
		{(*signer).scanContainsAssign, "ScanContainsAssign"},
		{(*signer).scanCallbackResult, "ScanCallbackResult"},
	} {
		scenariotest.Refused(t, scenariotest.Pair(fresh, c.run, "Any", always),
			"keys."+c.name+" writes into")
	}
	for _, run := range []func(*signer){
		(*signer).scanKeyed, (*signer).scanKept, (*signer).scanCloneCount, (*signer).scanCloneDrop,
		(*signer).scanAliasKeep, (*signer).scanAliasArrayKeep, (*signer).scanAliasSibling,
		(*signer).scanCopyLocal, (*signer).scanSendLocal, (*signer).scanCopyScalars, (*signer).scanAppendFull,
		(*signer).scanArrayDrop,
		(*signer).scanTotalThrough, (*signer).scanGetThrough, (*signer).scanResetThrough,
		(*signer).scanContainsRead, (*signer).scanTrim, (*signer).scanHas,
		(*signer).scanCallbackCount,
	} {
		if _, err := scenariotest.Pair(fresh, run, "Any", always).Generate("X"); err != nil {
			t.Error(err)
		}
	}
}
