package libwrites

import (
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

// A function of the module that calls a library method on what it is
// given, which may write the caller's memory, is refused: WriteByte on a
// buffer over the caller's bytes, SetBasicAuth on a request that shares
// the caller's Header, and UnmarshalText on a field of the caller's
// struct.
func TestALibraryMethodThatMayWriteIsRefused(t *testing.T) {
	scenariotest.Refusals(t, fresh, "Rule", two, []scenariotest.Refusal[*box]{
		{(*box).forward, "helper.Forward is outside the package the check reads, and is given b"},
		{(*box).local, "helper.Local is outside the package the check reads, and is given b"},
		{(*box).encoded, "helper.Encoded is outside the package the check reads, and is given b"},
		{(*box).copied, "helper.Copied is outside the package the check reads, and is given b"},
		{(*box).trimmed, "helper.Trimmed is outside the package the check reads, and is given b"},
		{(*box).trimmedSlice, "helper.TrimmedSlice is outside the package the check reads, and is given b"},
		{(*box).trimmedLocal, "helper.TrimmedLocal is outside the package the check reads, and is given b"},
		{(*box).split, "helper.Split is outside the package the check reads, and is given b"},
		{(*box).grown, "helper.Grown is outside the package the check reads, and is given b"},
		{(*box).clipped, "helper.Clipped is outside the package the check reads, and is given b"},
		{(*box).restamp, "helper.Restamp is outside the package the check reads, and is given helper.Stamp2{…}"},
		{(*box).grownExplicit, "helper.GrownExplicit is outside the package the check reads, and is given b"},
		{(*box).withoutData, "helper.WithoutData is outside the package the check reads, and is given b"},
		{(*box).authorize, "helper.Authorize is outside the package the check reads, and is given h"},
		{(*box).stamp, "helper.Stamp is outside the package the check reads, and is given s.s"},
		{(*box).stampDirect, "helper.StampDirect is outside the package the check reads, and is given s.s"},
		{(*box).bufferDecoded, "helper.BufferDecoded is outside the package the check reads, and is given b"},
		{(*box).filledFrom, "helper.FilledFrom is outside the package the check reads, and is given b"},
		{(*box).fallback, "helper.Fallback is outside the package the check reads, and is given s.cnt"},
	})
}

// One that only reads, as Len on such a buffer, or calls a method of a
// database handle or a logger whose state the model does not follow, or
// changes a digest or a clone of what it is given, which share nothing
// with it, is read as it was: what the scenario holds stays as it was.
func TestALibraryMethodThatOnlyReadsIsRead(t *testing.T) {
	for _, run := range []func(*box){(*box).reset, (*box).stats, (*box).normalize, (*box).encode, (*box).measure, (*box).measureTrimmed, (*box).open, (*box).digest, (*box).clone, (*box).ping, (*box).observe, (*box).decoded, (*box).decodedText, (*box).readOf, (*box).decodedLocal, (*box).readFullOf, (*box).csvOf, (*box).bufferedOf} {
		b := fresh()
		run(b)
		if b.n != 2 {
			t.Fatalf("Go gives %d", b.n)
		}
		scenariotest.Verify(t, fresh, run, "Rule", two)
		scenariotest.Breaks(t, fresh, run, "Rule", one)
	}
}
