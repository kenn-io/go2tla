// Package splits holds the fixtures for a range over strings.SplitSeq and
// strings.FieldsSeq, which the model splits as Go does.
package splits

import "strings"

type box struct {
	list string
	path string
	sep  string
	// What the rules read: the parts joined with "|", and how many.
	text string
	n    int
	ok   bool
}

func fresh() *box {
	return &box{list: "10.0.0.1,10.0.0.2,,", path: "/docs/guide/intro", sep: ","}
}

// add records one part.
func (b *box) add(part string) {
	if b.n > 0 {
		b.text += "|"
	}
	b.text += part
	b.n++
}

// list splits text the code holds at a comma: an empty part at the end
// for each comma there.
func (b *box) splitList() {
	for part := range strings.SplitSeq(b.list, ",") {
		b.add(part)
	}
}

// ends splits with an empty part at each end.
func (b *box) ends() {
	for part := range strings.SplitSeq(",a,", ",") {
		b.add(part)
	}
}

// none splits text with no separator in it: one part, the text.
func (b *box) none() {
	for part := range strings.SplitSeq("abc", ";") {
		b.add(part)
	}
}

// wideSep splits at a separator of two characters.
func (b *box) wideSep() {
	for part := range strings.SplitSeq("a::b:c", "::") {
		b.add(part)
	}
}

// chars splits at "", between characters, one of them of two bytes.
func (b *box) chars() {
	for part := range strings.SplitSeq("hé!", "") {
		b.add(part)
	}
}

// empty splits empty text: one empty part.
func (b *box) empty() {
	for part := range strings.SplitSeq("", ",") {
		b.add(part)
	}
	b.ok = b.n == 1
}

// emptyChars splits empty text at "": no part.
func (b *box) emptyChars() {
	for part := range strings.SplitSeq("", "") {
		b.add(part)
	}
	b.ok = b.n == 0
}

// validPath checks a path's segments, as a docs site validates a path, and
// stops at the first empty one.
func validPath(path string) bool {
	for segment := range strings.SplitSeq(path[1:], "/") {
		if segment == "" || segment[0] == '.' {
			return false
		}
	}
	return true
}

func (b *box) checkPath() { b.ok = validPath(b.path) }

func (b *box) checkEmptySegment() { b.ok = validPath("/docs//intro") }

func (b *box) checkDotSegment() { b.ok = validPath("/docs/.git") }

// words splits around runs of ASCII whitespace, which drops them, and the
// ones at either end.
func (b *box) words() {
	for word := range strings.FieldsSeq("  go\tmodel\n\v check \r") {
		b.add(word)
	}
}

// blank splits text of whitespace alone: no word.
func (b *box) blank() {
	for word := range strings.FieldsSeq(" \t ") {
		b.add(word)
	}
	b.ok = b.n == 0
}

// wide splits text with a no-break space, which Go takes as whitespace.
func (b *box) wide() {
	for word := range strings.FieldsSeq("go model") {
		b.add(word)
	}
}

// heldSep splits at a separator that is not a constant.
func (b *box) heldSep() {
	for part := range strings.SplitSeq(b.list, b.sep) {
		b.add(part)
	}
}

// validSegments accepts only lowercase words separated by slashes.
func validSegments(path string) bool {
	for word := range strings.SplitSeq(path[1:], "/") {
		if word == "" {
			return false
		}
		if strings.IndexFunc(word, func(r rune) bool { return r < 'a' || r > 'z' }) != -1 {
			return false
		}
	}
	return true
}

func (b *box) checkSegments() { b.ok = validSegments(b.path) }

// badSep splits at a byte that is not UTF-8.
func (b *box) badSep() {
	for part := range strings.SplitSeq(b.list, "\xff") {
		b.add(part)
	}
}

// A character outside the Basic Multilingual Plane is one part, one
// separator, or part of a word, just as any other character is.
func (b *box) emojiChars() {
	for part := range strings.SplitSeq("a🙂b", "") {
		b.add(part)
	}
}

func (b *box) emojiSep() {
	for part := range strings.SplitSeq("a🙂b", "🙂") {
		b.add(part)
	}
}

func (b *box) emojiWords() {
	for word := range strings.FieldsSeq("go 🙂") {
		b.add(word)
	}
}
