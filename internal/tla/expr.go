package tla

import (
	"strconv"
	"strings"
)

// SetValued reports generated expressions that require set evaluation
// even if every explicit successor could otherwise run inline.
func SetValued(text string) bool {
	if Index(text, "UNION") >= 0 {
		return true
	}
	if !strings.Contains(text, " : ") {
		return false
	}
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '"':
			i = SkipString(text, i)
		case '{':
			end := Closing(text, i)
			if end < 0 {
				return true
			}
			if _, _, found := Cut(text[i+1:end], " : "); found {
				return true
			}
		}
	}
	return false
}

// NextIdent finds the next identifier outside string literals. An unterminated
// string makes the expression unsafe to simplify.
func NextIdent(text string, i int) (start, end int, ok bool) {
	for ; i < len(text); i++ {
		switch {
		case text[i] == '"':
			i = SkipString(text, i)
			if i >= len(text) {
				return 0, 0, false
			}
		case isIdentStart(text[i]):
			j := i + 1
			for j < len(text) && IdentChar(text[j]) {
				j++
			}
			return i, j, true
		}
	}
	return len(text), len(text), true
}

func isIdentStart(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_'
}

func IdentChar(c byte) bool {
	return isIdentStart(c) || c >= '0' && c <= '9'
}

func Atomic(s string) bool {
	if len(s) == 0 {
		return false
	}
	switch c := s[0]; {
	case isIdentStart(c):
		return identifier(s)
	case c == '"':
		return SkipString(s, 0) == len(s)-1
	case c >= '0' && c <= '9' || c == '+' || c == '-':
		_, err := strconv.Atoi(s)
		return err == nil
	}
	return s == "<<>>" || s == "{}"
}

func identifier(s string) bool {
	if len(s) == 0 || !isIdentStart(s[0]) {
		return false
	}
	for i := 1; i < len(s); i++ {
		if !IdentChar(s[i]) {
			return false
		}
	}
	return true
}

// Name accepts a module, rule or action name. Generated expressions also
// use identifiers with a leading underscore. Callers check reserved words
// for their particular context.
func Name(s string) bool {
	return identifier(s) && s[0] != '_'
}

// A bare record field must start with a letter. TLA+ also reserves
// keywords and the prefixes of the two fairness operators.
func RecordField(name string) bool {
	switch name {
	case "ACTION", "ASSUME", "ASSUMPTION", "AXIOM", "BY", "CASE", "CHOOSE",
		"CONSTANT", "CONSTANTS", "COROLLARY", "DEF", "DEFINE", "DEFS", "DOMAIN",
		"ELSE", "ENABLED", "EXCEPT", "EXTENDS", "FALSE", "HAVE", "HIDE", "IF",
		"IN", "INSTANCE", "LAMBDA", "LEMMA", "LET", "LOCAL", "MODULE", "NEW",
		"OBVIOUS", "OMITTED", "ONLY", "OTHER", "PICK", "PROOF", "PROPOSITION",
		"QED", "RECURSIVE", "SHOW", "STATE", "SUBSET", "SUFFICES", "TAKE",
		"TEMPORAL", "THEN", "THEOREM", "TRUE", "UNCHANGED", "UNION", "USE",
		"VARIABLE", "VARIABLES", "WITH", "WITNESS":
		return false
	}
	return Name(name) && !strings.HasPrefix(name, "WF_") && !strings.HasPrefix(name, "SF_")
}

func Unparen(s string) string {
	for len(s) >= 2 && s[0] == '(' && Closing(s, 0) == len(s)-1 {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	return s
}

func KeywordAt(text string, i int, kw string) bool {
	if !strings.HasPrefix(text[i:], kw) {
		return false
	}
	if i > 0 && IdentChar(text[i-1]) {
		return false
	}
	end := i + len(kw)
	if end < len(text) && IdentChar(text[end]) {
		return false
	}
	return true
}

// SplitIf matches the outer THEN and ELSE, skipping nested conditionals,
// brackets and strings. Only the initial letters can begin a keyword.
func SplitIf(text string) (cond, thenPart, elsePart string, ok bool) {
	if !KeywordAt(text, 0, "IF") {
		return "", "", "", false
	}
	ifDepth, thenIdx := 0, -1
	for i := range TopLevel(text) {
		switch text[i] {
		case 'I':
			if KeywordAt(text, i, "IF") {
				ifDepth++
			}
		case 'T':
			if ifDepth == 1 && thenIdx < 0 && KeywordAt(text, i, "THEN") {
				thenIdx = i
			}
		case 'E':
			if !KeywordAt(text, i, "ELSE") {
				continue
			}
			if ifDepth == 1 && thenIdx >= 0 {
				return strings.TrimSpace(text[2:thenIdx]),
					strings.TrimSpace(text[thenIdx+4 : i]),
					strings.TrimSpace(text[i+4:]), true
			}
			ifDepth--
		}
	}
	return "", "", "", false
}

func SplitLet(text string) (name, value, body string, ok bool) {
	if !KeywordAt(text, 0, "LET") {
		return "", "", "", false
	}
	letDepth, inIdx := 0, -1
	for i := range TopLevel(text) {
		if KeywordAt(text, i, "LET") {
			letDepth++
		} else if KeywordAt(text, i, "IN") {
			letDepth--
			if letDepth == 0 {
				inIdx = i
				break
			}
		}
	}
	if inIdx < 0 {
		return "", "", "", false
	}
	header := strings.TrimSpace(text[3:inIdx])
	body = strings.TrimSpace(text[inIdx+2:])
	// Lowering emits one binding. More than one needs the general evaluator.
	name, value, ok = Pair(header, " == ")
	return name, value, body, ok && identifier(name)
}
