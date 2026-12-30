package libappends

import (
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func two(b *box) bool         { return !b.done || b.n == 2 }
func three(b *box) bool       { return !b.done || b.n == 3 }
func thirtyTwo(b *box) bool   { return !b.done || b.n == 32 }
func thirtyThree(b *box) bool { return !b.done || b.n == 33 }
func thirtyFour(b *box) bool  { return !b.done || b.n == 34 }

// A library function that gives back the slice it is given grown may
// write into the slice's room, where another name, or the slice itself
// resliced, can read it. Such a call is refused, naming the function, for
// a slice the function did not make, or one it made but resliced, kept in
// another name or grew without keeping what the call gave back. Go reads
// what the call wrote, which the check would not.
func TestALibraryAppendIntoASharedSliceIsRefused(t *testing.T) {
	for _, test := range []struct {
		run  func(*box)
		want string
	}{
		{(*box).hexInto, "which hex.AppendEncode may write into"},
		{(*box).base64Into, "which base64.Encoding.AppendEncode may write into"},
		{(*box).varintInto, "which protowire.AppendVarint may write into"},
		{(*box).uint32Into, "which binary.littleEndian.AppendUint32 may write into"},
		{(*box).trimmedInto, "which hex.AppendEncode may write into"},
		{(*box).dropped, "which strconv.AppendInt may write into"},
		{(*box).leaked, "which strconv.AppendInt may write into"},
		{(*box).kept, "which strconv.AppendInt may write into"},
		{(*box).reassigned, "which strconv.AppendInt may write into"},
		{(*box).offList, "which utf16.AppendRune may write into"},
		{(*box).methodExpr, "which base64.Encoding.AppendEncode may write into"},
	} {
		b := fresh()
		test.run(b)
		if b.n == 0 || b.n == 2 {
			t.Fatalf("Go gives %d, which the call did not write", b.n)
		}
		scenariotest.Refused(t, scenariotest.One(fresh, test.run, "Rule", two), test.want)
	}
}

// One that grows a slice the function made and only reads after, that
// reads the slice it is given as its source, or that only reads it, is
// read: what the model gives is what Go gives.
func TestALibraryAppendIntoItsOwnSliceIsRead(t *testing.T) {
	for _, test := range []struct {
		run       func(*box)
		want      int
		rule, off func(*box) bool
	}{
		{(*box).material, 33, thirtyThree, thirtyFour},
		{(*box).encodedFrom, 2, two, three},
		{(*box).trimmed, 2, two, three},
		{(*box).nilChecked, 32, thirtyTwo, thirtyThree},
		{(*box).encodedAfter, 32, thirtyTwo, thirtyThree},
		{(*box).base64Owned, 32, thirtyTwo, thirtyThree},
		{(*box).varintOwned, 32, thirtyTwo, thirtyThree},
		{(*box).replaced, 2, two, three},
		{(*box).decoded, 2, two, three},
	} {
		b := fresh()
		test.run(b)
		if b.n != test.want {
			t.Fatalf("Go gives %d, not %d", b.n, test.want)
		}
		scenariotest.Verify(t, fresh, test.run, "Rule", test.rule)
		scenariotest.Breaks(t, fresh, test.run, "Rule", test.off)
	}
}
