package tla

import (
	"strings"
	"testing"
)

const unordered = `---- MODULE M ----
EXTENDS Integers
\* Uses what is below it.
\* Two lines of comment.
Top(a) == Middle(a) + Even(2)
Text == "Later is a name in a text"
RECURSIVE Even(_)
RECURSIVE Odd(_)
Even(n) == IF n = 0 THEN 1 ELSE Odd(n - 1)
Odd(n) == IF n = 0 THEN 0
  ELSE Even(n - Later)
\* Later is named in this comment only.
Middle(b) == LET c == Low IN
  c + b
Later == 1
Low == Later
`

// TLA+ is read from top to bottom, so a definition goes below what it uses.
func TestOrderWritesADefinitionBelowWhatItUses(t *testing.T) {
	const want = `---- MODULE M ----
EXTENDS Integers
Later == 1
Low == Later
\* Later is named in this comment only.
Middle(b) == LET c == Low IN
  c + b
RECURSIVE Even(_)
\* Uses what is below it.
\* Two lines of comment.
Top(a) == Middle(a) + Even(2)
RECURSIVE Odd(_)
Even(n) == IF n = 0 THEN 1 ELSE Odd(n - 1)
Odd(n) == IF n = 0 THEN 0
  ELSE Even(n - Later)
Text == "Later is a name in a text"
`
	if got := Order(unordered); got != want {
		t.Errorf("got:\n%s", got)
	}
}

// Helper is no recursive operator, and one of those uses it and is used by it.
func TestOrderPutsAHelperOfARecursiveOperatorAboveIt(t *testing.T) {
	const got = "Helper(n) == Walk(n - 1)\nRECURSIVE Walk(_)\nWalk(n) == IF n = 0 THEN 0 ELSE Helper(n)\n"
	const want = "RECURSIVE Walk(_)\nHelper(n) == Walk(n - 1)\nWalk(n) == IF n = 0 THEN 0 ELSE Helper(n)\n"
	if got := Order(got); got != want {
		t.Errorf("got:\n%s", got)
	}
}

// A definition that uses itself has no place below what it uses. It is still
// written, once, for the checker to refuse.
func TestOrderKeepsADefinitionThatUsesItself(t *testing.T) {
	const loop = "A == B\nB == A\n"
	if got := Order(loop); strings.Count(got, "A == B\n") != 1 || strings.Count(got, "B == A\n") != 1 {
		t.Errorf("got:\n%s", got)
	}
}

func TestDefinitionAt(t *testing.T) {
	for line, want := range map[int]string{1: "", 3: "", 5: "Top", 10: "Odd", 11: "Odd", 14: "Middle", 16: "Low"} {
		if got := DefinitionAt(unordered, line); got != want {
			t.Errorf("line %d is in %q, want %q", line, got, want)
		}
	}
}
