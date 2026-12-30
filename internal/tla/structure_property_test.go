//go:build (linux && !android && (amd64 || arm64)) || (darwin && !ios && arm64) || (windows && (amd64 || arm64))

package tla

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"hegel.dev/go/hegel"
)

// A name is interpolated into a module, a config or a file path. Check
// the grammar even when a single byte is invalid UTF-8 or a separator.
func TestNameGrammar(t *testing.T) {
	grammar := regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*$`)
	hegel.Test(t, func(ht *hegel.T) {
		s := hegel.Draw(ht, hegel.Text().Alphabet("AaZz09_").MaxSize(32))
		i := hegel.Draw(ht, hegel.Integers(0, len(s)))
		b := byte(hegel.Draw(ht, hegel.Integers(0, 255)))
		for _, name := range []string{s, s[:i] + string([]byte{b}) + s[i:]} {
			if Name(name) != grammar.MatchString(name) {
				ht.Fatalf("name acceptance differs for %q", name)
			}
		}
	}, hegel.WithDatabase(t.TempDir()))
}

// Separators, brackets and EXCEPT's @ inside a string are data, even when
// the string is nested inside several different constructors.
func TestClauseBoundaries(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		text := hegel.Draw(ht, hegel.Text().Alphabet("x <>[]{}(),!@=\\\"\n\t").MaxSize(60))
		literal := strconv.Quote(text)
		if got, ok := Unquote(literal); !ok || got != text {
			ht.Fatalf("unquote %q: got %q", literal, got)
		}
		value := literal
		for _, pair := range hegel.Draw(ht, hegel.Lists(hegel.SampledFrom([][2]string{
			{"<<1, ", ">>"}, {"[a |-> 2, b |-> ", "]"}, {"{3, ", "}"}, {"(", ")"},
		})).MaxSize(8)) {
			value = pair[0] + value + pair[1]
			if end := Closing(value+" tail", 0); end != len(value)-1 {
				ht.Fatalf("closing bracket of %q at %d", value, end)
			}
		}
		op := hegel.Draw(ht, hegel.SampledFrom([]string{" = ", " == ", " :> "}))
		nested := "<<" + value + ", (x" + op + "y)>>"
		if left, right, ok := Pair(nested+op+value, op); !ok || left != nested || right != value {
			ht.Fatalf("split %q around %q into %q and %q", nested+op+value, op, left, right)
		}
		if _, _, ok := Pair(value+op+nested+op+value, op); ok {
			ht.Fatal("accepted three operands as a pair")
		}
		want := []string{"!.l[2][3] = " + value, "!.pc = IF 1 < 2 THEN 4 ELSE 5"}
		clauses := strings.Join(want, ", ")
		if got := slices.Collect(Split(clauses, ", ")); !slices.Equal(got, want) {
			ht.Fatalf("split %q as %q", clauses, got)
		}
		if got := ClauseValue(value + ", " + want[1]); got != value {
			ht.Fatalf("read %q as %q", value, got)
		}
		if HasOldValue(value) || ReplaceOldValue(value+" @@ @", "s.h") != value+" @@ s.h" {
			ht.Fatalf("misread @ in %q", value)
		}
	}, hegel.WithDatabase(t.TempDir()))
}

// Build the expected assignments independently of the printer. An optimizer
// must see the same writes in order, whether the state stands alone or is
// one arm of a larger expression.
func TestSuccessors(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		values := hegel.Draw(ht, hegel.Lists(hegel.SampledFrom([]string{
			"1", "s.l[2]", "<<1, <<2, 3>>>>", `[k |-> ", ", v |-> " = "]`,
			`"{[s EXCEPT !.pc = 0]}"`, `"\", !.pc = 5]}"`, "[s.h EXCEPT ![1] = @ + 1]",
		})).MaxSize(8))
		jump := Jump{Target: hegel.Draw(ht, hegel.Integers(0, 1024))}
		to := strconv.Itoa(jump.Target)
		if hegel.Draw(ht, hegel.Booleans()) {
			jump.Cond = hegel.Draw(ht, hegel.SampledFrom([]string{"ready", `s.x = " THEN 0 ELSE 1"`, "IF ok THEN a ELSE b", "x = <<1, 2>>"}))
			jump.ElsePC = hegel.Draw(ht, hegel.Integers(0, 1024))
			to = "IF " + jump.Cond + " THEN " + to + " ELSE " + strconv.Itoa(jump.ElsePC)
		}
		var writes []string
		var want []Update
		for i, v := range values {
			target := "!.l[" + strconv.Itoa(i+1) + "]"
			writes = append(writes, target+" = "+v)
			want = append(want, Update{target, v})
		}
		want = append(want, Update{"!.pc", to})
		clauses := strings.Join(append(writes, "!.pc = "+to), ", ")
		state := "{[s EXCEPT " + clauses + "]}"
		if got := Transition(to, writes...); got != state {
			ht.Fatalf("emitted %s, want %s", got, state)
		}
		if got, ok := ParseJump(to); !ok || got != jump {
			ht.Fatalf("read %s as %+v", to, got)
		}
		if target, ok := JumpOnly(state); ok != (len(writes) == 0 && jump.Cond == "") || ok && target != jump.Target {
			ht.Fatalf("jump-only classification of %s: %d, %t", state, target, ok)
		}
		inner, ok := SingleState(state)
		if !ok || inner.Clauses != clauses {
			ht.Fatalf("lost clauses of %s", state)
		}
		var got []Update
		for u, valid := range Updates(inner.Clauses) {
			if !valid {
				ht.Fatalf("rejected %s", inner.Clauses)
			}
			got = append(got, u)
		}
		if !slices.Equal(got, want) {
			ht.Fatalf("read %s as %v, want %v", inner.Clauses, got, want)
		}

		// A set comprehension cannot be inlined. The next arm still can.
		many := "{[s EXCEPT " + clauses + `] : x \in xs}`
		if got := Choices(to, "x", "xs", writes...); got != many {
			ht.Fatalf("emitted %s, want %s", got, many)
		}
		prefix := "IF " + strconv.Quote(state) + " = x THEN " + many + " ELSE "
		text := prefix + state
		if _, ok := SingleState(text); ok || !SetValued(text) {
			ht.Fatalf("expected multiple successors in %s", text)
		}
		count := 0
		for s, valid := range States(text) {
			count++
			if count == 1 && !valid {
				continue
			}
			if count != 2 || !valid || s.Start != len(prefix) || s.End != len(text) || s.PC != to || s.Writes != strings.Join(writes, ", ") {
				ht.Fatalf("unexpected successor %d in %s: %+v", count, text, s)
			}
		}
		if count != 2 {
			ht.Fatalf("found %d arms in %s", count, text)
		}
		if _, ok := ParseJump("IF ready THEN " + to + " ELSE " + strings.Repeat("9", 32)); ok {
			ht.Fatal("accepted an overflowing destination")
		}
	}, hegel.WithDatabase(t.TempDir()))
}

// An allocation needs a pool precisely when control flow can return to it.
// Compare the emitter's cycle analysis with transitive closure on small graphs.
func TestInstructionCycles(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		n := hegel.Draw(ht, hegel.Integers(1, 10))
		steps := make([]string, n+1)
		var paths [11][11]bool
		for pc := 1; pc <= n; pc++ {
			a := hegel.Draw(ht, hegel.Integers(0, n))
			paths[pc][a] = true
			target := strconv.Itoa(a)
			if hegel.Draw(ht, hegel.Booleans()) {
				b := hegel.Draw(ht, hegel.Integers(0, n))
				paths[pc][b] = true
				target = "IF ready THEN " + target + " ELSE " + strconv.Itoa(b)
			}
			message := hegel.Draw(ht, hegel.Text().Alphabet("ab\\\"").MaxSize(4)) + "!.pc = " + strconv.Itoa(pc) + "]"
			steps[pc] = "{[s EXCEPT !.l[1] = " + strconv.Quote(message) + ", !.pc = " + target + "]}"
		}
		for k := 1; k <= n; k++ {
			for i := 1; i <= n; i++ {
				for j := 1; j <= n; j++ {
					paths[i][j] = paths[i][j] || paths[i][k] && paths[k][j]
				}
			}
		}
		for pc, cyclic := range Cycles(n, func(pc int) string { return steps[pc] }) {
			if cyclic != paths[pc][pc] {
				ht.Fatalf("instruction %d: cyclic = %t, want %t", pc, cyclic, !cyclic)
			}
		}
		// An opaque jump must never let the emitter shrink any allocation pool.
		steps[hegel.Draw(ht, hegel.Integers(1, n))] = "{[s EXCEPT !.pc = unknown]}"
		if slices.Contains(Cycles(n, func(pc int) string { return steps[pc] })[1:], false) {
			ht.Fatal("an unknown jump was treated as acyclic")
		}
	}, hegel.WithDatabase(t.TempDir()))
}
