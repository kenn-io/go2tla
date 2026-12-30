package fills

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func zeroPort(s *store) bool   { return !s.done || s.conf.Port == 0 }
func samplePort(s *store) bool { return !s.done || s.conf.Port == 0 || s.conf.Port == -1 }
func zeroN(s *store) bool      { return !s.done || s.n == 0 }
func sampleN(s *store) bool    { return !s.done || s.n == 0 || s.n == 1 || s.n == -1 }
func isOK(s *store) bool       { return !s.done || s.ok }
func always(s *store) bool     { return true }

// json.Unmarshal fills the value its pointer points to with a made-up
// value: the zero value, or one whose every field takes the sample's
// other value.
func TestADecoderWritesAMadeUpValue(t *testing.T) {
	scenariotest.Verify(t, fresh, (*store).decode, "Sample", samplePort)
	scenariotest.Breaks(t, fresh, (*store).decode, "Zero", zeroPort)
	scenariotest.Verify(t, fresh, (*store).decodeLocal, "Sample", sampleN)
	scenariotest.Breaks(t, fresh, (*store).decodeLocal, "Zero", zeroN)
	targetZero := func(s *store) bool { return !s.done || s.target.Port == 0 }
	targetSample := func(s *store) bool { return !s.done || s.target.Port == 0 || s.target.Port == -1 }
	scenariotest.Verify(t, fresh, (*store).decodeThrough, "Sample", targetSample)
	scenariotest.Breaks(t, fresh, (*store).decodeThrough, "Zero", targetZero)
	// What the decoder does not set keeps its value.
	kept := modelcheck.Scenario[*store]{Setup: configured, Actors: map[string]func(*store){"a": (*store).decode}}
	kept.Rules = map[string]func(*store) bool{"Sample": func(s *store) bool { return s.conf.Port == 5 || s.conf.Port == 0 || s.conf.Port == -1 }}
	kept.Verify(t, "")
	kept.Rules = map[string]func(*store) bool{"Changed": func(s *store) bool { return !s.done || s.conf.Port != 5 }}
	kept.ExpectViolation(t, "", "Changed")
	// A nil pointer is reported as an error, and nothing is written.
	scenariotest.Verify(t, fresh, (*store).decodeNil, "Zero", zeroPort)
}

// io.ReadFull fills every element of the buffer with one made-up value.
func TestAReaderFillsTheBuffer(t *testing.T) {
	scenariotest.Verify(t, fresh, (*store).readAll, "Same", isOK)
	scenariotest.Breaks(t, fresh, (*store).readAll, "Zero", zeroN)
	scenariotest.Verify(t, fresh, (*store).readOnce, "Same", isOK)
	scenariotest.Breaks(t, fresh, (*store).readOnce, "Zero", zeroN)
	// A buffer that append gives may be an array the store holds.
	scenariotest.Breaks(t, fresh, (*store).readAppended, "Zero", zeroN)
	scenariotest.Verify(t, fresh, (*store).readAppended, "Sample", sampleN)
	// A reader fills only the slice it is given, not the array before it.
	scenariotest.Verify(t, fresh, (*store).readTail, "Kept", isOK)
	scenariotest.Breaks(t, fresh, (*store).readWhole, "Kept", isOK)
	// A buffer made for the call is made once.
	finished := func(s *store) bool { return s.done || !modelcheck.Done("a") }
	scenariotest.Verify(t, fresh, (*store).readFresh, "Finished", finished)
	scenariotest.Verify(t, fresh, (*store).scan, "Sample", sampleN)
	scenariotest.Breaks(t, fresh, (*store).scan, "Zero", zeroN)
	scenariotest.Verify(t, fresh, (*store).query, "Sample", sampleN)
	scenariotest.Breaks(t, fresh, (*store).query, "Zero", zeroN)
}

// A slice or an any declared nil just before the call holds nothing the
// decoder could write into, so it takes a made-up value: a slice is nil or
// holds one element, and an any is nil or holds a value of another
// package.
func TestADecoderFillsANilLocal(t *testing.T) {
	nilOrOne := func(s *store) bool { return !s.done || s.n == 0 || s.n == 1 }
	scenariotest.Verify(t, fresh, (*store).decodeList, "NilOrOne", nilOrOne)
	scenariotest.Breaks(t, fresh, (*store).decodeList, "Zero", zeroN)
	scenariotest.Verify(t, fresh, (*store).decodeCase, "NilOrOne", nilOrOne)
	scenariotest.Breaks(t, fresh, (*store).decodeCase, "Zero", zeroN)
	scenariotest.Breaks(t, fresh, (*store).decodeTrailing, "OK", isOK)
	notOK := func(s *store) bool { return !s.done || !s.ok }
	scenariotest.Breaks(t, fresh, (*store).decodeTrailing, "NotOK", notOK)
}

// A writer that writes what the check cannot make up is refused, and a
// reader of the package ends the check.
func TestAWriterTheCheckCannotFill(t *testing.T) {
	scenariotest.Refusals(t, fresh, "Any", always, []scenariotest.Refusal[*store]{
		{(*store).decodeHeader, "is given &names, a *[]string, which json.Unmarshal writes into, and the check cannot follow"},
		{(*store).decodeLabeled, "is given &names, a *[]string, which json.Unmarshal writes into, and the check cannot follow"},
		{(*store).decodeDeferred, "is given &names, a *[]string, which json.Unmarshal writes into, and the check cannot follow"},
		{(*store).decodeGrouped, "is given &names, a *[]string, which json.Unmarshal writes into, and the check cannot follow"},
		{(*store).decodeLoop, "is given &names, a *[]string, which json.Unmarshal writes into, and the check cannot follow what it writes into a []string"},
		{(*store).decodeShared, "json.Unmarshal is outside the package the check reads, and is given &names, a *[]string, which json.Unmarshal writes into, and the check cannot follow what it writes into a []string, which may share what the scenario holds: declare it with var just before the call"},
		{(*store).decodeMap, "json.Unmarshal is outside the package the check reads, and is given &m, a *map[string]*config, which json.Unmarshal writes into, and the check cannot make up a map[string]*config to write"},
		{(*store).reverse, "slices.Reverse is outside the package the check reads, and is given s.data, a []byte, which slices.Reverse writes into, so the check cannot follow what it holds after"},
		{(*store).scanAll, "is given args, a []any, which fmt.Sscan writes into, and the check fills only a slice of integers, and this is a []any: give the call a stub"},
		{(*store).readWrapped, "io.ReadFull is given wrapped{…}, a reader of the package, whose Read the check does not run here"},
		{(*store).readAnonymous, "io.ReadFull is given struct{*counter}{…}, a reader of the package, whose Read the check does not run here"},
		{(*store).readValue, "io.ReadFull is given byValue{…}, a reader of the package, whose Read the check does not run here"},
		{(*store).drain, "which lib.ReadOne writes into through its parameter r at lib.go:"},
		{(*store).decodeAny, "is given v, a any, which json.Unmarshal writes into, and the check cannot tell what the any holds: pass a pointer of its own type"},
		{(*store).decodeAliased, "is given &p, a **int, which json.Unmarshal writes into, and the check cannot follow what it writes into a *int"},
	})
	for _, test := range []struct {
		run  func(*store)
		want string
	}{
		{(*store).readOwn, "the reader s.reader holds a type of the package, whose Read the check does not run here"},
		{(*store).readLimited, "the reader s.reader holds a value of another package that reaches values the scenario shares"},
	} {
		scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, test.run, "Any", always), "", test.want)
	}

}
