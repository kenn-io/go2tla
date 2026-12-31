package extract

import (
	"go/ast"
	"go/constant"
	"go/types"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

// Go indexes strings by byte. A model stores characters and maps each to
// its UTF-8 bytes with GoUTF8. GoChar maps those bytes back to the character.
// Package constants supply the non-ASCII characters. Values the checker
// supplies for outside calls use only ASCII.

// textIndex reads s[i] of a string: its byte at i. An index past the end
// stops the program with Go's message.
func (l *lowerer) textIndex(x *ast.IndexExpr) string {
	bytes, n := l.bytesOf(x.X)
	i := l.checkedIndex(x, n)
	return bytes + "[" + i + " + 1]"
}

// textSlice reads s[lo:hi] of a string: the text of its bytes from lo to
// hi. Bounds below zero, past the end, or the wrong way round stop the
// program with Go's message. Bounds that cut a character of several bytes
// make text that is not UTF-8, which the model does not hold, and end the
// check.
func (l *lowerer) textSlice(x *ast.SliceExpr) string {
	bytes, n := l.bytesOf(x.X)
	low, high := l.sliceBounds(x, n, "")
	part := "SubSeq(" + bytes + ", " + low + " + 1, " + high + ")"
	l.halts(x.Pos(), "~GoDecodes("+part+")", types.ExprString(x)+" cuts a character of several bytes, which makes text that is not UTF-8,")
	return "GoText(" + part + ")"
}

// nulRune stands for NUL in the model's strings: the lowering marks labels
// with NUL, so a TLA+ string cannot hold one.
const nulRune = '\uE000'

// isBytes reports a slice of bytes.
func isBytes(t types.Type) bool {
	st, ok := t.Underlying().(*types.Slice)
	if !ok {
		return false
	}
	b, ok := st.Elem().Underlying().(*types.Basic)
	return ok && b.Kind() == types.Uint8
}

// textBytes reads []byte(s): a new array that holds the bytes of s. Go does
// not say what capacity it has, so the capacity is open, as after an append
// that moves.
func (l *lowerer) textBytes(x *ast.CallExpr) string {
	elements, n := l.bytesOf(x.Args[0])
	return l.array(x, elements, n, "-1")
}

// byteTuple preserves the raw bytes, including invalid UTF-8.
func byteTuple(text string) string {
	// Reserve both delimiters and up to three digits plus a separator per byte.
	buf := make([]byte, 0, 4+len(text)*5)
	buf = append(buf, '<', '<')
	for i := range len(text) {
		if i != 0 {
			buf = append(buf, ',', ' ')
		}
		buf = strconv.AppendInt(buf, int64(text[i]), 10)
	}
	return string(append(buf, '>', '>'))
}

// bytesOf gives the bytes of a string, and how many there are.
func (l *lowerer) bytesOf(e ast.Expr) (string, string) {
	if tv := l.info.value(e); tv.Value != nil && tv.Value.Kind() == constant.String && unkept(constant.StringVal(tv.Value)) != "" {
		// The bytes of a constant the model cannot hold as text are known
		// here. Any other constant is written as text, so that its
		// characters are in the tables string(b) decodes with.
		text := constant.StringVal(tv.Value)
		return byteTuple(text), strconv.Itoa(len(text))
	}
	bytes := "GoBytes(" + l.expr(e) + ")"
	return bytes, "Len(" + bytes + ")"
}

// bytesText reads string(b) of a []byte: the text its bytes are. Bytes that
// are not UTF-8, or that are a character the model has no entry for, end
// the check.
func (l *lowerer) bytesText(x *ast.CallExpr) string {
	elements := elementsOf(l.read(x.Args[0]))
	l.halts(x.Pos(), "~GoDecodes("+elements+")", types.ExprString(x)+" makes text of bytes that are not UTF-8, or not a character the model knows,")
	return "GoText(" + elements + ")"
}

// runeText reads string(r) of an integer: the character with that code, or
// U+FFFD where the code is no character, as in Go.
func (l *lowerer) runeText(x *ast.CallExpr) string {
	r := l.expr(x.Args[0])
	bytes := "GoRune(" + r + ")"
	l.halts(x.Pos(), "~GoDecodes("+bytes+")", types.ExprString(x)+" makes a character the model does not know, one no constant of the package has,")
	return "GoText(" + bytes + ")"
}

// Every model that uses text starts with the same two ASCII tables.
var asciiTables = sync.OnceValues(func() (string, string) {
	var chars [utf8.RuneSelf]rune
	for i := range chars {
		chars[i] = rune(i)
	}
	return textTables(chars[:])
})

func textTables(chars []rune) (string, string) {
	forward, back := make([]string, len(chars)), make([]string, len(chars))
	for i, r := range chars {
		char, bytes := quote(string(r)), byteTuple(string(r))
		forward[i], back[i] = char+" :> "+bytes, bytes+" :> "+char
	}
	return strings.Join(forward, " @@ "), strings.Join(back, " @@ ")
}

// beyondASCII lists the characters outside ASCII that parts of a module use.
func beyondASCII(parts ...string) []rune {
	extra := map[rune]bool{}
	// string(r) gives U+FFFD where r is no character. Bytes that decode
	// to it with no constant that has it end the check.
	for _, body := range parts {
		if strings.Contains(body, "GoRune(") {
			extra[utf8.RuneError] = true
		}
		for _, r := range body {
			if r >= utf8.RuneSelf && r != nulRune {
				extra[r] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(extra))
}

// textDefinitions writes the operators that turn text into bytes and back,
// with a table for every ASCII character and every other one the module uses.
func textDefinitions(parts ...string) string {
	extra := beyondASCII(parts...)
	asciiBytes, asciiChars := asciiTables()
	var sep, extraBytes, extraChars string
	length := "Len(t)"
	if len(extra) > 0 {
		sep = " @@ "
		extraBytes, extraChars = textTables(extra)
		length = "Len(GoBytes(t))"
	}
	return `\* The bytes of each character a string can hold, and back.
GoUTF8 == (` + asciiBytes + sep + extraBytes + `)
GoChar == (` + asciiChars + sep + extraChars + `)
RECURSIVE GoBytes(_)
GoBytes(t) == IF t = "" THEN <<>> ELSE GoUTF8[SubSeq(t, 1, 1)] \o GoBytes(Tail(t))
\* a orders before b as Go orders strings: by their bytes, and a prefix first.
RECURSIVE GoBytesBefore(_, _)
GoBytesBefore(x, y) == IF y = <<>> THEN FALSE ELSE IF x = <<>> THEN TRUE ELSE IF x[1] # y[1] THEN x[1] < y[1] ELSE GoBytesBefore(SubSeq(x, 2, Len(x)), SubSeq(y, 2, Len(y)))
GoBefore(a, b) == GoBytesBefore(GoBytes(a), GoBytes(b))
\* Len counts UTF-16 units in Everystate, but SubSeq and Tail count characters.
\* Take one character at a time so the sequence has one entry per Go rune.
RECURSIVE GoChars(_)
GoChars(t) == IF t = "" THEN <<>> ELSE <<SubSeq(t, 1, 1)>> \o GoChars(Tail(t))
\* The parts strings.SplitSeq gives of t at sep: one for each character where sep is "".
RECURSIVE GoSplitAt(_, _, _)
GoSplitAt(cs, sep, part) == IF cs = <<>> THEN <<part>> ELSE IF Len(cs) >= Len(sep) /\ SubSeq(cs, 1, Len(sep)) = sep THEN <<part>> \o GoSplitAt(SubSeq(cs, Len(sep) + 1, Len(cs)), sep, "") ELSE GoSplitAt(Tail(cs), sep, part \o Head(cs))
GoSplit(t, sep) == IF sep = "" THEN GoChars(t) ELSE GoSplitAt(GoChars(t), GoChars(sep), "")
\* The parts strings.FieldsSeq gives of t: the runs between ASCII whitespace.
GoSpace(c) == GoUTF8[c] \in {<<9>>, <<10>>, <<11>>, <<12>>, <<13>>, <<32>>}
RECURSIVE GoFieldsAt(_, _)
GoFieldsAt(cs, part) == IF cs = <<>> THEN (IF part = "" THEN <<>> ELSE <<part>>) ELSE IF GoSpace(Head(cs)) THEN (IF part = "" THEN <<>> ELSE <<part>>) \o GoFieldsAt(Tail(cs), "") ELSE GoFieldsAt(Tail(cs), part \o Head(cs))
GoFields(t) == GoFieldsAt(GoChars(t), "")
\* t holds whitespace other than ASCII, which unicode.IsSpace finds.
GoWideSpace(t) == LET cs == GoChars(t) IN \E i \in DOMAIN cs : GoCode(cs[i]) \in {133, 160, 5760, 8232, 8233, 8239, 8287, 12288} \cup 8192..8202
\* Go's len of a string counts its bytes.
GoLen(t) == ` + length + `
GoSpan(c) == IF c < 128 THEN 1 ELSE IF c < 224 THEN 2 ELSE IF c < 240 THEN 3 ELSE 4
RECURSIVE GoDecodes(_)
GoDecodes(b) == b = <<>> \/ (GoSpan(b[1]) <= Len(b) /\ SubSeq(b, 1, GoSpan(b[1])) \in DOMAIN GoChar /\ GoDecodes(SubSeq(b, GoSpan(b[1]) + 1, Len(b))))
RECURSIVE GoText(_)
GoText(b) == IF b = <<>> THEN "" ELSE GoChar[SubSeq(b, 1, GoSpan(b[1]))] \o GoText(SubSeq(b, GoSpan(b[1]) + 1, Len(b)))
\* The code of a character, from its UTF-8 bytes.
GoCode(c) == LET b == GoUTF8[c] IN IF Len(b) = 1 THEN b[1] ELSE IF Len(b) = 2 THEN (b[1] - 192) * 64 + (b[2] - 128)
  ELSE IF Len(b) = 3 THEN (b[1] - 224) * 4096 + (b[2] - 128) * 64 + (b[3] - 128)
  ELSE (b[1] - 240) * 262144 + (b[2] - 128) * 4096 + (b[3] - 128) * 64 + (b[4] - 128)
\* The UTF-8 bytes of a rune, or of U+FFFD where it is no character.
GoRune(r) == IF r < 0 \/ r > 1114111 \/ (r >= 55296 /\ r <= 57343) THEN <<239, 191, 189>>
  ELSE IF r < 128 THEN <<r>> ELSE IF r < 2048 THEN <<192 + (r \div 64), 128 + (r % 64)>>
  ELSE IF r < 65536 THEN <<224 + (r \div 4096), 128 + ((r \div 64) % 64), 128 + (r % 64)>>
  ELSE <<240 + (r \div 262144), 128 + ((r \div 4096) % 64), 128 + ((r \div 64) % 64), 128 + (r % 64)>>
`
}

// usesText reports a module body that uses the operators textDefinitions
// writes.
func usesText(body string) bool {
	for _, name := range []string{"GoBytes(", "GoText(", "GoLen(", "GoDecodes(", "GoRune(", "GoCode(", "GoUTF8[", "GoBefore(", "GoSplit(", "GoFields(", "GoWideSpace("} {
		if strings.Contains(body, name) {
			return true
		}
	}
	return false
}
