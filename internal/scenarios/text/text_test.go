package text

import (
	"fmt"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func separatedRule(b *box) bool {
	return !modelcheck.Done("a") || b.out == "hub\x00project" && b.n == 11
}
func countedRule(b *box) bool     { return !modelcheck.Done("a") || b.n == 6 }
func toBytesRule(b *box) bool     { return !modelcheck.Done("a") || b.n == 6 && b.b == 169 }
func roundTripRule(b *box) bool   { return !modelcheck.Done("a") || b.out == "jéllo" && b.host == "hi" }
func appendedRule(b *box) bool    { return !modelcheck.Done("a") || b.out == "v1:hi" }
func characterRule(b *box) bool   { return !modelcheck.Done("a") || b.out == "éh" }
func noCharacterRule(b *box) bool { return !modelcheck.Done("a") || b.n == 3 }
func loweredRule(b *box) bool     { return !modelcheck.Done("a") || b.out == "hix" }
func wideBytesRule(b *box) bool   { return !modelcheck.Done("a") || b.n == 195 && b.b == 169 }
func slicedRule(b *box) bool      { return !modelcheck.Done("a") || b.out == "hé-llo" }
func appendedTextRule(b *box) bool {
	return !modelcheck.Done("a") || b.out == "{héllo\"}"
}

// Text reads as Go has it: a constant keeps every character, len counts
// bytes, and a conversion between text and bytes copies the bytes. Each
// rule holds where Go ends as the fixture says, and fails on a control
// that Go ends otherwise.
func TestTextReadsAsGo(t *testing.T) {
	scenariotest.RulesAsGo(t, fresh, "Gives", map[string]scenariotest.RuleCase[*box]{
		"a constant with a NUL":    {(*box).separated, (*box).separatedControl, separatedRule, func(b *box) bool { return b.out == "hub\x00project" && b.n == 11 }},
		"len counts bytes":         {(*box).counted, (*box).countedControl, countedRule, func(b *box) bool { return b.n == 6 }},
		"[]byte(s)":                {(*box).toBytes, (*box).toBytesControl, toBytesRule, func(b *box) bool { return b.n == 6 && b.b == 169 }},
		"string(b)":                {(*box).roundTrip, (*box).roundTripControl, roundTripRule, func(b *box) bool { return b.out == "jéllo" && b.host == "hi" }},
		"append to []byte(s)":      {(*box).appended, (*box).appendedControl, appendedRule, func(b *box) bool { return b.out == "v1:hi" }},
		"string(r)":                {(*box).character, (*box).characterControl, characterRule, func(b *box) bool { return b.out == "éh" }},
		"string(r) of no rune":     {(*box).noCharacter, (*box).counted, noCharacterRule, func(b *box) bool { return b.n == 3 }},
		"s[i] of a string":         {(*box).lowered, (*box).loweredControl, loweredRule, func(b *box) bool { return b.out == "hix" }},
		"s[i] of a wide character": {(*box).wideBytes, (*box).wideBytesControl, wideBytesRule, func(b *box) bool { return b.n == 195 && b.b == 169 }},
		"s[lo:hi] of a string":     {(*box).sliced, (*box).slicedControl, slicedRule, func(b *box) bool { return b.out == "hé-llo" }},
		"append(b, s...)":          {(*box).appendedText, (*box).appendedTextControl, appendedTextRule, func(b *box) bool { return b.out == "{héllo\"}" }},
	})
}

func anything(b *box) bool { return true }

func three(b *box) bool { return !modelcheck.Done("a") || b.n == 3 }
func two(b *box) bool   { return !modelcheck.Done("a") || b.n == 2 }

// The same on a Setup whose text is ASCII, where the model's tables hold
// only what the code under check makes: U+FFFD from string(r), and the
// characters of a constant turned into bytes.
func TestTextOnlyTheCodeMakesReadsAsGo(t *testing.T) {
	for name, test := range map[string]struct {
		run, control func(*box)
		rule         func(*box) bool
		want         int
	}{
		"len of U+FFFD":                      {(*box).noCharacter, (*box).constantRoundTripControl, three, 3},
		"a constant's bytes made text again": {(*box).constantRoundTrip, (*box).constantRoundTripControl, two, 2},
	} {
		t.Run(name, func(t *testing.T) {
			b, c := plain(), plain()
			test.run(b)
			test.control(c)
			if b.n != test.want || c.n == test.want {
				t.Fatalf("Go gives %d and %d, and the fixture is written for %d and another", b.n, c.n, test.want)
			}
			check := scenariotest.One(plain, test.run, "Gives", test.rule)
			check.Verify(t, "")
			check.Actors = map[string]func(*box){"a": test.control}
			check.ExpectViolation(t, "", "Gives")
		})
	}
}

// Bytes that are not UTF-8 have no text in the model, so string(b) of them
// ends the check.
func TestTextOfBytesThatAreNotUTF8EndsTheCheck(t *testing.T) {
	scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, (*box).notUTF8, "Any", anything), "",
		"string(b.data) makes text of bytes that are not UTF-8")
}

// An operand a call outside the package only logs is still read for what
// stops Go: an index past the bytes of a string.
func TestALoggedIndexPastTheBytesStops(t *testing.T) {
	check := scenariotest.One(plain, (*box).logged, "Any", anything)
	scenariotest.PanicWithPrefix(t, check, "", "panic: runtime error: index out of range [2] with length 2")
	check.Actors = map[string]func(*box){"a": (*box).loggedControl}
	check.Rules = map[string]func(*box) bool{"Logged": func(b *box) bool { return !modelcheck.Done("a") || b.n == 1 }}
	check.Verify(t, "")
}

// Bytes of a character no constant holds, as U+FFFD, have no text in the
// model, so the check ends rather than count them as one character.
func TestBytesOfACharacterNoConstantHoldsEndTheCheck(t *testing.T) {
	check := scenariotest.One(plain, (*box).replacement, "Any", anything)
	scenariotest.UnfinishedBecause(t, check, "",
		"string(raw) makes text of bytes that are not UTF-8, or not a character the model knows")
}

// Each method an interface call may run gets the bytes of the conversion
// it is given.
func TestEachMethodAnInterfaceRunsGetsTheBytes(t *testing.T) {
	b, c := sizedExactly(), sizedPadded()
	b.sized()
	c.sized()
	if b.n != 2 || c.n != 102 {
		t.Fatalf("Go gives %d and %d", b.n, c.n)
	}
	// Each implementation is checked where it is the one the call runs,
	// with the other as the control, so a method the model reads after
	// another must get the bytes too.
	padded := func(b *box) bool { return !modelcheck.Done("a") || b.n == 102 }
	for _, test := range []struct {
		setup, control func() *box
		rule           func(*box) bool
	}{
		{sizedExactly, sizedPadded, two},
		{sizedPadded, sizedExactly, padded},
	} {
		check := scenariotest.One(test.setup, (*box).sized, "Gives", test.rule)
		check.Verify(t, "")
		check.Setup = test.control
		check.ExpectViolation(t, "", "Gives")
	}
}

// A slice of a string that cuts a character of several bytes makes text
// the model does not hold, so the check ends.
func TestASliceThatCutsACharacterEndsTheCheck(t *testing.T) {
	scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, (*box).cut, "Any", anything), "",
		"b.name[:at] cuts a character of several bytes")
}

// An index or a slice past the bytes of a string stops the program with
// Go's message.
func TestAnIndexOrASlicePastAStringStops(t *testing.T) {
	for _, test := range []struct {
		run  func(*box)
		want string
	}{
		{(*box).indexPast, "index out of range [5] with length 2"},
		{(*box).slicePast, "slice bounds out of range [:5] with length 2"},
		{(*box).sliceBackward, "slice bounds out of range [2:1]"},
	} {
		inGo := func() (got string) {
			defer func() { got = fmt.Sprint(recover()) }()
			test.run(fresh())
			return ""
		}()
		if inGo != "runtime error: "+test.want {
			t.Fatalf("Go stops with %q", inGo)
		}
		scenariotest.PanicWithPrefix(t, scenariotest.One(fresh, test.run, "Any", anything), "", "panic: runtime error: "+test.want)
	}
}

// orderedBits is what Go gives ordered: each pair's bits, 4 for each.
const orderedBits = 3 | 12<<4 | 3<<8 | 12<<12 | 10<<16

func orderedRule(b *box) bool        { return !modelcheck.Done("a") || b.n == orderedBits }
func orderedControlRule(b *box) bool { return !modelcheck.Done("a") || b.n == orderedBits+1 }

// <, <=, > and >= of two strings compare their bytes, as Go does.
func TestStringsOrderAsGo(t *testing.T) {
	b := fresh()
	b.ordered()
	if b.n != orderedBits {
		t.Fatalf("Go gives %b", b.n)
	}
	scenariotest.Verify(t, fresh, (*box).ordered, "Ordered", orderedRule)
	scenariotest.Breaks(t, fresh, (*box).ordered, "Ordered", orderedControlRule)
}
