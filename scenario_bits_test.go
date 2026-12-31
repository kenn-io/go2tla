package go2tla

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"go.kenn.io/go2tla/internal/extract"
)

// Both arithmetic models compare tables of Go results in the initial state.
func arithmeticVerdict(t *testing.T, name, module string) verdict {
	t.Helper()
	const config = "INIT Init\nNEXT Next\nINVARIANT Agrees\n"
	dir := t.TempDir()
	root, cfg := filepath.Join(dir, name+".tla"), filepath.Join(dir, name+".cfg")
	WriteTestFile(t, root, module, 0o600)
	WriteTestFile(t, cfg, config, 0o600)
	report, err := runSearch(t.Context(), root, cfg, nil, root)
	// Without the checker the test skips, or fails where CI is set.
	unchecked(t, err)
	if err != nil {
		t.Fatal(err)
	}
	return report
}

// The model reads Go's bit operators with operators of its own, on numbers
// of any sign. Every pair of the operands below, on both sides of zero, is
// held to Go's own &, |, ^ and &^, and every shift of them by a count up to
// 9 to Go's << and >>.
func TestTheModelsBitOperatorsAgreeWithGo(t *testing.T) {
	values := []int{-130, -9, -6, -2, -1, 0, 1, 2, 5, 6, 77, 255}
	// A row is the operator, two operands and Go's result.
	var rows []string
	row := func(op string, a, b, want int) {
		rows = append(rows, fmt.Sprintf("<<%q, %d, %d, %d>>", op, a, b, want))
	}
	for _, a := range values {
		for _, b := range values {
			row("&", a, b, a&b)
			row("|", a, b, a|b)
			row("^", a, b, a^b)
			row("&^", a, b, a&^b)
		}
		for n := range 10 {
			row("<<", a, n, a<<n)
			row(">>", a, n, a>>n)
		}
	}
	agrees := func(t *testing.T, rows []string) verdict {
		t.Helper()
		module := "---- MODULE GoBitwise ----\nEXTENDS Integers, Sequences\nVARIABLE held\n" + extract.Bits +
			"Rows == <<" + strings.Join(rows, ",\n  ") + ">>\n" +
			"Of(r) == CASE r[1] = \"<<\" -> GoShl(r[2], r[3]) [] r[1] = \">>\" -> GoShr(r[2], r[3]) [] OTHER -> GoBits(r[1], r[2], r[3])\n" +
			"Agrees == \\A i \\in 1..Len(Rows) : Of(Rows[i]) = Rows[i][4]\n" +
			"Init == held = 0\nNext == held' = held\n====\n"
		return arithmeticVerdict(t, "GoBitwise", module)
	}
	if len(rows) != 12*12*4+12*10*2 {
		t.Fatalf("%d rows", len(rows))
	}
	if got := agrees(t, rows); got.Status != "ok" || !got.clean || got.Distinct != 1 {
		t.Errorf("the model's bit operators differ from Go's on a pair of operands: %s %s", got.Status, got.Message)
	}
	// The control reads -6 & 7 as if the bits of -6 were those of 6.
	control := fmt.Sprintf("<<%q, %d, %d, %d>>", "&", -6, 7, 6&7)
	if got := agrees(t, append([]string{control}, rows...)); got.Status != "invariant-init" || got.Name != "Agrees" {
		t.Errorf("want the control row to break the rule, got %s %s %s", got.Status, got.Name, got.Message)
	}
}
