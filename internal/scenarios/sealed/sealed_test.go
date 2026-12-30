package sealed

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func counted(b *box) bool {
	return !modelcheck.Done("a") || !modelcheck.Done("b") || b.n == 2
}

// An *os.File and a slog.Value are read as values of another package, and
// the code around them is read.
func TestASealedValueIsHeldWhole(t *testing.T) {
	scenariotest.Pair(fresh, (*box).write, "Counted", counted).Verify(t, "")
	scenariotest.Pair(fresh, (*box).writeRelocked, "Counted", counted).ExpectViolation(t, "", "Counted")
	// The file's WriteString follows the policy, so it may fail.
	isOK := func(b *box) bool { return !b.done || b.ok }
	scenariotest.Pair(fresh, (*box).write, "OK", isOK).ExpectViolation(t, "", "OK")
}

// The address of a value of another package that no other package can
// look into, as a bytes.Buffer, is a handle, which a function of the
// package is given and passes on to a writer. The write follows the policy,
// so it may fail, and the code around it is read.
func TestTheAddressOfASealedValueIsAHandle(t *testing.T) {
	scenariotest.Pair(fresh, (*box).encode, "Counted", counted).Verify(t, "")
	scenariotest.Pair(fresh, (*box).encodeRelocked, "Counted", counted).ExpectViolation(t, "", "Counted")
	isOK := func(b *box) bool { return !b.done || b.ok }
	scenariotest.Pair(fresh, (*box).encode, "OK", isOK).ExpectViolation(t, "", "OK")
	// Reaching the field of a nil pointer stops the program, as in Go.
	for _, run := range []func(*box){(*box).encodeNil, (*box).encodeNilKept} {
		scenariotest.Panic(t, scenariotest.Pair(fresh, run, "Any", always), "", "nil pointer dereference")
	}
}

// A decoder given the address of a value held whole that Go can compare,
// as a netip.Addr, writes a made-up value into it, as into any value given
// by address: it may keep the zero value or not.
func TestADecoderFillsAValueHeldWhole(t *testing.T) {
	zero := func(b *box) bool { return !b.done || b.ok }
	scenariotest.Pair(fresh, (*box).parse, "Zero", zero).ExpectViolation(t, "", "Zero")
	notZero := func(b *box) bool { return !b.done || !b.ok }
	scenariotest.Pair(fresh, (*box).parse, "NotZero", notZero).ExpectViolation(t, "", "NotZero")
}

// A value of another package that holds a lock is not held whole, and neither is one of the module Go cannot compare, which
// may keep a value of the scenario.
func TestWhatIsNotHeldWholeIsRefused(t *testing.T) {
	for _, test := range []scenariotest.Refusal[*box]{
		{(*box).count, "is called on stats, which the check cannot read (its field m is one the check does not hold"},
		{(*box).cleared, "sib.Clear is outside the package the check reads, and is given b.table, which the check cannot read"},
	} {
		scenariotest.Refused(t, scenariotest.Pair(fresh, test.Run, "Any", func(*box) bool { return true }), test.Want)
	}
}

func always(b *box) bool { return true }
