package engine

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"go.kenn.io/go2tla/internal/extract"
)

// The model divides with two operators of its own. The checker's \div rounds
// down where Go rounds toward zero, so every pair of the operands below, on
// both sides of zero, is held to Go's own / and %.
func TestTheModelsDivisionAgreesWithGo(t *testing.T) {
	signs := []int{-7, -2, -1, 0, 1, 2, 7}
	// A row is two operands and Go's result. quos holds the quotients and
	// rems the remainders.
	var quos, rems [][3]int
	for _, a := range signs {
		for _, b := range signs {
			// Go panics on a zero divisor, and the model reports that before
			// it divides.
			if b == 0 {
				continue
			}
			quos = append(quos, [3]int{a, b, a / b})
			rems = append(rems, [3]int{a, b, a % b})
		}
	}
	divided := func(t *testing.T, quos, rems [][3]int) verdict {
		t.Helper()
		tuples := func(rows [][3]int) string {
			var texts []string
			for _, r := range rows {
				texts = append(texts, fmt.Sprintf("<<%d, %d, %d>>", r[0], r[1], r[2]))
			}
			return "<<" + strings.Join(texts, ",\n  ") + ">>\n"
		}
		module := "---- MODULE GoDivision ----\nEXTENDS Integers, Sequences\nVARIABLE held\n" + extract.Division +
			"Quos == " + tuples(quos) + "Rems == " + tuples(rems) +
			"Agrees == /\\ \\A i \\in 1..Len(Quos) : GoQuo(Quos[i][1], Quos[i][2]) = Quos[i][3]\n" +
			"          /\\ \\A i \\in 1..Len(Rems) : GoRem(Rems[i][1], Rems[i][2]) = Rems[i][3]\n" +
			"Init == held = 0\nNext == held' = held\n====\n"
		return arithmeticVerdict(t, "GoDivision", module)
	}
	if len(quos) != 42 || len(rems) != 42 {
		t.Fatalf("%d quotients and %d remainders, want 42 of each", len(quos), len(rems))
	}
	if got := divided(t, quos, rems); got.Status != "ok" || !got.clean || got.Distinct != 1 {
		t.Errorf("the model's division differs from Go's on a pair of operands: %s %s", got.Status, got.Message)
	}
	// The controls say Go rounds -7 / 2 down, as \div does, and that its
	// remainder is never negative, as % is.
	for _, control := range []struct {
		rows        *[][3]int
		right, down [3]int
	}{
		{&quos, [3]int{-7, 2, -3}, [3]int{-7, 2, -4}},
		{&rems, [3]int{-7, 2, -1}, [3]int{-7, 2, 1}},
	} {
		at := slices.Index(*control.rows, control.right)
		if at < 0 {
			t.Fatalf("the rows have no %v", control.right)
		}
		kept := *control.rows
		*control.rows = slices.Clone(kept)
		(*control.rows)[at] = control.down
		if got := divided(t, quos, rems); got.Status != "invariant-init" || got.Name != "Agrees" {
			t.Errorf("want the row %v to break the rule, got %s %s %s", control.down, got.Status, got.Name, got.Message)
		}
		*control.rows = kept
	}
}
