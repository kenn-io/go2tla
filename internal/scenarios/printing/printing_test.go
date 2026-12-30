package printing

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

// Each fixture prints in the model the text it prints in Go, and a rule
// that wants another text fails.
func TestTheTextIsGos(t *testing.T) {
	scenariotest.Results(t, fresh, func(b *box) string { return b.text }, "Text", "Other", []scenariotest.ResultCase[*box, string]{
		{"quoted", (*box).quoted, `name "a\"b\\c", tab "x\ty"`,
			func(b *box) bool { return !modelcheck.Done("a") || b.text == `name "a\"b\\c", tab "x\ty"` },
			func(b *box) bool { return !modelcheck.Done("a") || b.text == `name a"b\c, tab x	y` }},
		{"width", (*box).width, "chunk-000003.frag.zst|   -7|-00a|FFF|000",
			func(b *box) bool {
				return !modelcheck.Done("a") || b.text == "chunk-000003.frag.zst|   -7|-00a|FFF|000"
			},
			func(b *box) bool { return !modelcheck.Done("a") || b.text == "chunk-3.frag.zst|   -7|-00a|FFF|000" }},
		{"hex", (*box).hex, "ff-BEE-0--1a",
			func(b *box) bool { return !modelcheck.Done("a") || b.text == "ff-BEE-0--1a" },
			func(b *box) bool { return !modelcheck.Done("a") || b.text == "ff-bee-0--1a" }},
		{"char", (*box).char, "ok~",
			func(b *box) bool { return !modelcheck.Done("a") || b.text == "ok~" },
			func(b *box) bool { return !modelcheck.Done("a") || b.text == "ok" }},
		{"typeOf", (*box).typeOf, "int *printing.box <nil> printing.role",
			func(b *box) bool { return !modelcheck.Done("a") || b.text == "int *printing.box <nil> printing.role" },
			func(b *box) bool { return !modelcheck.Done("a") || b.text == "int box <nil> role" }},
		{"runtimeNames", (*box).runtimeNames, "uint8 string <nil> *errors.errorString printing.role",
			func(b *box) bool {
				return !modelcheck.Done("a") || b.text == "uint8 string <nil> *errors.errorString printing.role"
			},
			func(b *box) bool {
				return !modelcheck.Done("a") || b.text == "byte label <nil> error role"
			}},
		{"nilErrors", (*box).nilErrors, "%!s(<nil>)|%!q(<nil>)|<nil>",
			func(b *box) bool { return !modelcheck.Done("a") || b.text == "%!s(<nil>)|%!q(<nil>)|<nil>" },
			func(b *box) bool { return !modelcheck.Done("a") || b.text == "<nil>|\"<nil>\"|<nil>" }},
		{"errorfText", (*box).errorfText, "lookup: k not found",
			func(b *box) bool { return !modelcheck.Done("a") || b.text == "lookup: k not found" },
			func(b *box) bool { return !modelcheck.Done("a") || b.text == "lookup: never" }},
		{"roleText", (*box).roleText, `role owner, owner, "owner", 1, role(7)`,
			func(b *box) bool { return !modelcheck.Done("a") || b.text == `role owner, owner, "owner", 1, role(7)` },
			func(b *box) bool { return !modelcheck.Done("a") || b.text == `role 1, 1, "1", 1, 7` }},
		{"connText", (*box).connText, "conn x",
			func(b *box) bool { return !modelcheck.Done("a") || b.text == "conn x" },
			func(b *box) bool { return !modelcheck.Done("a") || b.text == "{x}" }},
		{"errorText", (*box).errorText, "k not found; taken; <nil>",
			func(b *box) bool { return !modelcheck.Done("a") || b.text == "k not found; taken; <nil>" },
			func(b *box) bool { return !modelcheck.Done("a") || b.text == "never; taken; <nil>" }},
	})
}

func picked(b *box) bool { return !modelcheck.Done("a") || b.n == 1 }

// A branch on the text a String method of the package gives takes the way
// Go takes: the check runs the method.
func TestABranchReadsTheStringMethod(t *testing.T) {
	for _, test := range []struct {
		run  func(*box)
		want int
	}{{(*box).pickOwner, 1}, {(*box).pickDaemon, 0}} {
		b := fresh()
		test.run(b)
		if b.n != test.want {
			t.Fatalf("Go gives n = %d, and the fixture is written for %d", b.n, test.want)
		}
	}
	scenariotest.Verify(t, fresh, (*box).pickOwner, "Picked", picked)
	scenariotest.Breaks(t, fresh, (*box).pickDaemon, "Picked", picked)
}

func isOK(b *box) bool { return !modelcheck.Done("a") || b.ok }

// The text of a value whose String is of another package, or of an array
// of bytes, is made up as the outside call policy makes up a string, so a
// branch on it goes either way. Go's own answer is one of them.
func TestAMadeUpTextGoesEitherWay(t *testing.T) {
	b := fresh()
	b.madeUp()
	if b.ok {
		t.Fatal("Go prints the UUID and the hash as one text")
	}
	notOK := func(b *box) bool { return !modelcheck.Done("a") || !b.ok }
	scenariotest.Breaks(t, fresh, (*box).madeUp, "OK", isOK)
	scenariotest.Breaks(t, fresh, (*box).madeUp, "NotOK", notOK)
	b = fresh()
	b.pointers()
	if !b.ok {
		t.Fatal("Go gives false, and the fixture is written for true")
	}
	// The type of an error Errorf made is made up too, and a made-up
	// text never equals a text the code writes: Go's answer here is lost.
	b = fresh()
	b.wrappedType()
	if !b.ok {
		t.Fatal("Go names the error's type otherwise")
	}
	scenariotest.Breaks(t, fresh, (*box).wrappedType, "OK", isOK)
	scenariotest.Verify(t, fresh, (*box).wrappedType, "NotOK", notOK)
	scenariotest.Verify(t, fresh, (*box).pointers, "OK", isOK)
	scenariotest.Breaks(t, fresh, (*box).pointers, "NotOK", notOK)
}

// What fmt does that the check does not follow is refused, or ends the
// check where it depends on a value.
func TestWhatPrintingRefuses(t *testing.T) {
	scenariotest.Refusals(t, fresh, "Any", func(b *box) bool { return true }, []scenariotest.Refusal[*box]{
		{(*box).formatted, "level(1) is a level, whose Format method fmt calls and the check does not run"},
		{(*box).structText, "%v on a value of type point is not read"},
		{(*box).hexText, "%x on a value of type string is not read"},
		{(*box).arrayType, "%T of a [2]int is not read"},
		{(*box).textWidth, "a width requires an integer"},
		{(*box).precision, "the format has a flag, a width or a precision"},
	})
	for _, test := range []struct {
		run  func(*box)
		want string
	}{
		{(*box).nilConn, "fmt calls String on a nil *conn, which the check does not follow"},
		{(*box).wideChar, "fmt prints a character with %c that is not printable ASCII"},
	} {
		scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, test.run, "Any", func(b *box) bool { return true }), "", test.want)
	}
	// The array a format is given is made, with Go's checks, though the
	// check makes up its text.
	scenariotest.Panic(t, scenariotest.One(fresh, (*box).shortHash, "Any", func(b *box) bool { return true }), "",
		"index out of range [0] with length 0")
}
