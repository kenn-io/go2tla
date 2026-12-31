// Package tla reads and writes the subset of TLA+ emitted for a Go instruction.
package tla

import (
	"iter"
	"strings"
)

// Index finds generated syntax at any nesting depth. The same text
// in a string literal is data, even if it looks like an entire step.
func Index(text, syntax string) int {
	for pos := 0; pos < len(text); {
		offset := strings.Index(text[pos:], syntax)
		if offset < 0 {
			break
		}
		at := pos + offset
		for pos < at {
			start := strings.IndexByte(text[pos:at], '"')
			if start < 0 {
				return at
			}
			pos = SkipString(text, pos+start) + 1
		}
		if pos == at {
			return at
		}
	}
	return -1
}

// Uses reports generated syntax anywhere outside the strings of text.
func Uses(text, syntax string) bool { return Index(text, syntax) >= 0 }

// Replace puts with in the place of generated syntax, the first n times or
// everywhere where n is negative. A string keeps what it says: it may be a text
// of the Go program that only looks like the syntax.
func Replace(text, syntax, with string, n int) string {
	var out strings.Builder
	for ; n != 0; n-- {
		at := Index(text, syntax)
		if at < 0 {
			break
		}
		out.WriteString(text[:at])
		out.WriteString(with)
		text = text[at+len(syntax):]
	}
	if out.Len() == 0 {
		return text
	}
	return out.String() + text
}

// Code empties each string of a module's text and leaves its comments out, for
// a reader that only asks which operators it uses. A comment may hold a name
// with a quote in it, which starts no string.
func Code(text string) string {
	var out strings.Builder
	out.Grow(len(text))
	for i := 0; i < len(text); i++ {
		switch {
		case text[i] == '"':
			out.WriteString(`""`)
			i = SkipString(text, i)
		case strings.HasPrefix(text[i:], `\*`):
			end := strings.IndexByte(text[i:], '\n')
			if end < 0 {
				return out.String()
			}
			i += end
			out.WriteByte('\n')
		default:
			out.WriteByte(text[i])
		}
	}
	return out.String()
}

// WithoutComments leaves the comments of a module that somebody wrote out: from
// \\* to the end of the line, and between (* and *), which nest.
func WithoutComments(text string) string {
	var out strings.Builder
	depth := 0
	for i := 0; i < len(text); i++ {
		switch rest := text[i:]; {
		case strings.HasPrefix(rest, "(*"):
			depth++
			i++
		case depth > 0 && strings.HasPrefix(rest, "*)"):
			depth--
			i++
			out.WriteByte(' ')
		case depth > 0:
		case strings.HasPrefix(rest, `\*`):
			end := strings.IndexByte(rest, '\n')
			if end < 0 {
				return out.String()
			}
			i += end
			out.WriteByte('\n')
		case text[i] == '"':
			end := min(SkipString(text, i), len(text)-1)
			out.WriteString(text[i : end+1])
			i = end
		default:
			out.WriteByte(text[i])
		}
	}
	return out.String()
}

// TopLevel yields byte positions outside quoted strings and balanced
// brackets, of which the << and >> of a tuple are a pair. An unmatched
// closing bracket can end an EXCEPT clause.
func TopLevel(text string) iter.Seq[int] {
	return func(yield func(int) bool) {
		for i := 0; i < len(text); i++ {
			switch {
			case text[i] == '"':
				i = SkipString(text, i)
			case text[i] == '(', text[i] == '[', text[i] == '{', tupleAt(text, i, '<'):
				i = Closing(text, i)
				if i < 0 {
					return
				}
			default:
				if !yield(i) {
					return
				}
			}
		}
	}
}

// Closing returns the index of the bracket that closes the one at open, or
// -1. For a tuple, open is the first < of its << and the index is that of
// the last > of its >>. A tuple counts as a bracket because its elements are
// separated by ", " as the clauses of an EXCEPT are: an array literal is
// written <<1, 0>>, and a reader that took its comma for the end of a clause
// cut the tuple in two.
func Closing(text string, open int) int {
	depth := 0
	for i := open; i < len(text); i++ {
		switch {
		case text[i] == '"':
			i = SkipString(text, i)
		case tupleAt(text, i, '<'):
			i++
			depth++
		case text[i] == '(', text[i] == '[', text[i] == '{':
			depth++
		case tupleAt(text, i, '>'):
			i++
			fallthrough
		case text[i] == ')', text[i] == ']', text[i] == '}':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

// tupleAt reports whether the two bytes at i are the << that opens a tuple,
// for side '<', or the >> that closes one, for side '>'. Lowering writes
// both only for a tuple, and a comparison with a space on each side.
func tupleAt(text string, i int, side byte) bool {
	return i+1 < len(text) && text[i] == side && text[i+1] == side
}

// SkipString returns the index of the quote that ends the TLA+ string that
// starts at i.
func SkipString(text string, i int) int {
	for i++; i < len(text); i++ {
		switch text[i] {
		case '\\':
			i++
		case '"':
			return i
		}
	}
	return i
}

// ClauseValue returns the value at the start of text, up to the end of its
// clause of an EXCEPT.
func ClauseValue(text string) string {
	for i := range TopLevel(text) {
		switch text[i] {
		case ')', ']', '}', ',':
			return text[:i]
		}
	}
	return text
}

// Cut and Split recognize separators only outside strings and brackets.
func Cut(s, sep string) (before, after string, found bool) {
	for i := range TopLevel(s) {
		if strings.HasPrefix(s[i:], sep) {
			return s[:i], s[i+len(sep):], true
		}
	}
	return s, "", false
}

// Pair reads two operands separated by exactly one top-level operator.
func Pair(s, sep string) (string, string, bool) {
	left, right, found := Cut(s, sep)
	_, _, more := Cut(right, sep)
	return strings.TrimSpace(left), strings.TrimSpace(right), found && !more
}

func Split(s, sep string) iter.Seq[string] {
	return func(yield func(string) bool) {
		start := 0
		for i := range TopLevel(s) {
			if i >= start && strings.HasPrefix(s[i:], sep) {
				if !yield(s[start:i]) {
					return
				}
				start = i + len(sep)
			}
		}
		yield(s[start:])
	}
}

func Unquote(s string) (string, bool) {
	if len(s) < 2 || s[0] != '"' || SkipString(s, 0) != len(s)-1 {
		return "", false
	}
	if !strings.Contains(s, `\`) {
		return s[1 : len(s)-1], true
	}
	var b strings.Builder
	for i := 1; i < len(s)-1; i++ {
		if s[i] == '\\' && i+1 < len(s)-1 {
			i++
			switch s[i] {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case '"', '\\':
				b.WriteByte(s[i])
			default:
				return "", false
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String(), true
}

// oldValues locates EXCEPT's @, skipping strings and the @@ override operator.
func oldValues(s string) iter.Seq[int] {
	return func(yield func(int) bool) {
		for i := 0; i < len(s); i++ {
			switch s[i] {
			case '"':
				i = SkipString(s, i)
			case '@':
				if i+1 < len(s) && s[i+1] == '@' {
					i++
				} else if !yield(i) {
					return
				}
			}
		}
	}
}

func HasOldValue(s string) bool {
	for range oldValues(s) {
		return true
	}
	return false
}

func ReplaceOldValue(s, repl string) string {
	var b strings.Builder
	start := 0
	for i := range oldValues(s) {
		b.WriteString(s[start:i])
		b.WriteString(repl)
		start = i + 1
	}
	if start == 0 {
		return s
	}
	b.WriteString(s[start:])
	return b.String()
}
