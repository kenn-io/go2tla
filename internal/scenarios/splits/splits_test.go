package splits

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func listRule(b *box) bool {
	return !modelcheck.Done("a") || b.text == "10.0.0.1|10.0.0.2||" && b.n == 4
}
func endsRule(b *box) bool       { return !modelcheck.Done("a") || b.text == "|a|" && b.n == 3 }
func noneRule(b *box) bool       { return !modelcheck.Done("a") || b.text == "abc" && b.n == 1 }
func wideSepRule(b *box) bool    { return !modelcheck.Done("a") || b.text == "a|b:c" && b.n == 2 }
func charsRule(b *box) bool      { return !modelcheck.Done("a") || b.text == "h|é|!" && b.n == 3 }
func okRule(b *box) bool         { return !modelcheck.Done("a") || b.ok }
func notOKRule(b *box) bool      { return !modelcheck.Done("a") || !b.ok }
func listControl(b *box) bool    { return !modelcheck.Done("a") || b.n == 2 }
func endsControl(b *box) bool    { return !modelcheck.Done("a") || b.text == "a" }
func noneControl(b *box) bool    { return !modelcheck.Done("a") || b.n == 0 }
func wideSepControl(b *box) bool { return !modelcheck.Done("a") || b.text == "a|b|c" }
func charsControl(b *box) bool   { return !modelcheck.Done("a") || b.n == 4 }
func wordsControl(b *box) bool   { return !modelcheck.Done("a") || b.n == 5 }
func wordsRule(b *box) bool      { return !modelcheck.Done("a") || b.text == "go|model|check" && b.n == 3 }
func emojiCharsRule(b *box) bool { return !modelcheck.Done("a") || b.text == "a|🙂|b" && b.n == 3 }
func emojiSepRule(b *box) bool   { return !modelcheck.Done("a") || b.text == "a|b" && b.n == 2 }
func unsplitRule(b *box) bool    { return !modelcheck.Done("a") || b.text == "a🙂b" && b.n == 1 }
func emojiWordsRule(b *box) bool { return !modelcheck.Done("a") || b.text == "go|🙂" && b.n == 2 }

// A range over strings.SplitSeq or strings.FieldsSeq takes the parts Go
// gives, in Go's order. Each rule holds where Go ends as inGo says, and a
// control rule that expects another split fails.
func TestASplitGivesThePartsGoGives(t *testing.T) {
	for name, test := range map[string]struct {
		run           func(*box)
		rule, control func(*box) bool
		inGo          func(*box) bool
	}{
		"text the code holds":           {(*box).splitList, listRule, listControl, func(b *box) bool { return b.text == "10.0.0.1|10.0.0.2||" && b.n == 4 }},
		"empty parts at the ends":       {(*box).ends, endsRule, endsControl, func(b *box) bool { return b.text == "|a|" && b.n == 3 }},
		"no separator":                  {(*box).none, noneRule, noneControl, func(b *box) bool { return b.text == "abc" && b.n == 1 }},
		"a separator of two characters": {(*box).wideSep, wideSepRule, wideSepControl, func(b *box) bool { return b.text == "a|b:c" && b.n == 2 }},
		"between characters":            {(*box).chars, charsRule, charsControl, func(b *box) bool { return b.text == "h|é|!" && b.n == 3 }},
		"emoji as a character":          {(*box).emojiChars, emojiCharsRule, charsControl, func(b *box) bool { return b.text == "a|🙂|b" && b.n == 3 }},
		"emoji as a separator":          {(*box).emojiSep, emojiSepRule, unsplitRule, func(b *box) bool { return b.text == "a|b" && b.n == 2 }},
		"emoji as a word":               {(*box).emojiWords, emojiWordsRule, wordsControl, func(b *box) bool { return b.text == "go|🙂" && b.n == 2 }},
		"empty text":                    {(*box).empty, okRule, notOKRule, func(b *box) bool { return b.ok }},
		"empty text between characters": {(*box).emptyChars, okRule, notOKRule, func(b *box) bool { return b.ok }},
		"a path":                        {(*box).checkPath, okRule, notOKRule, func(b *box) bool { return b.ok }},
		"a path with an empty segment":  {(*box).checkEmptySegment, notOKRule, okRule, func(b *box) bool { return !b.ok }},
		"a path with a dot segment":     {(*box).checkDotSegment, notOKRule, okRule, func(b *box) bool { return !b.ok }},
		"words":                         {(*box).words, wordsRule, wordsControl, func(b *box) bool { return b.text == "go|model|check" && b.n == 3 }},
		"whitespace alone":              {(*box).blank, okRule, notOKRule, func(b *box) bool { return b.ok }},
	} {
		t.Run(name, func(t *testing.T) {
			b := fresh()
			test.run(b)
			if !test.inGo(b) {
				t.Fatalf("Go gives %q, %d parts, ok %v", b.text, b.n, b.ok)
			}
			scenariotest.Verify(t, fresh, test.run, "Split", test.rule)
			scenariotest.Breaks(t, fresh, test.run, "Split", test.control)
		})
	}
}

// What the check does not split is refused or ends the check, rather than
// read as some other split: a separator that is not a constant, and text
// in which FieldsSeq finds whitespace other than ASCII.
func TestASplitTheCheckCannotReadIsRefused(t *testing.T) {
	scenariotest.Refused(t, scenariotest.One(fresh, (*box).heldSep, "OK", okRule),
		"strings.SplitSeq splits at b.sep, which is not a constant, and a scenario check splits only at a constant")
	b := fresh()
	b.wide()
	if b.n != 2 {
		t.Fatalf("Go gives %d words", b.n)
	}
	scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, (*box).wide, "Any", func(b *box) bool { return true }), "",
		"splits text with whitespace other than ASCII")
	// A separator that is not UTF-8 is refused, not changed into one that
	// splits elsewhere.
	scenariotest.Refused(t, scenariotest.One(fresh, (*box).badSep, "OK", okRule),
		`"\xff" holds bytes that are not UTF-8, which the model does not keep`)
}

// A loop over the segments that asks strings.IndexFunc with a predicate of
// the rune about each segment is read: the split is exact, and IndexFunc
// follows the outside call policy, which reaches both answers.
func TestASplitWithARunePredicateIsRead(t *testing.T) {
	b := fresh()
	b.checkSegments()
	if !b.ok {
		t.Fatalf("Go rejects %q", b.path)
	}
	scenariotest.Breaks(t, fresh, (*box).checkSegments, "Split", notOKRule)
	scenariotest.Breaks(t, fresh, (*box).checkSegments, "Split", okRule)
}
