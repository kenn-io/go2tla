package go2tla

import (
	"fmt"
	"math"
	"math/big"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"go.kenn.io/go2tla/internal/extract"
)

// spanLiteral writes n nanoseconds the way the model holds a duration.
func spanLiteral(n *big.Int) string {
	second, day := big.NewInt(1_000_000_000), big.NewInt(86_400)
	seconds, nanos := new(big.Int).DivMod(n, second, new(big.Int))
	days, seconds := new(big.Int).DivMod(seconds, day, new(big.Int))
	return fmt.Sprintf("<<%s, %s, %s>>", days, seconds, nanos)
}

// The model computes a time.Duration in days, seconds and nanoseconds,
// because the checker computes in 32 bits. Each operator is held to Go's own
// result for durations from 1ns to 292 years, on both sides of zero, and
// must say so where the exact result does not fit an int64.
func TestTheModelsDurationsAgreeWithGo(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	pool := []time.Duration{
		0, 1, -1, 2, -2, 999, 1500, -2_500_000, 1_100_000_000, 1_000_000_000, -1_000_000_000, 2_147_483_647, 2_147_483_648, -2_147_483_647, -2_147_483_648,
		time.Minute, 10 * time.Minute, 90 * time.Second, 24 * time.Hour, -24 * time.Hour, 30 * 24 * time.Hour,
		math.MaxInt64, math.MaxInt64 - 1, math.MinInt64, math.MinInt64 + 1, 1 << 62, -1 << 62, 3, -3, 4, -4,
	}
	for range 25 {
		n := time.Duration(random.Int64() >> random.IntN(63))
		pool = append(pool, n, -n)
	}
	of := func(d time.Duration) *big.Int { return big.NewInt(int64(d)) }
	text := func(d time.Duration) string { return spanLiteral(of(d)) }
	yes := func(b bool) string { return strings.ToUpper(fmt.Sprint(b)) }
	var rows []string
	holds := func(got, want string) { rows = append(rows, "<<"+got+", "+want+">>") }
	// ranged holds an operator to the exact result, or to refusing it.
	ranged := func(got string, exact *big.Int) {
		if exact.IsInt64() {
			holds(got, spanLiteral(exact))
			return
		}
		holds("GoSpanFits("+got+")", "FALSE")
	}
	for _, a := range pool {
		A := text(a)
		ranged("GoSpanNeg("+A+")", new(big.Int).Neg(of(a)))
		holds("GoSpanText("+A+")", `"`+a.String()+`"`)
		if a != math.MinInt64 {
			holds("GoSpanSize("+A+")", text(a.Abs()))
		}
		if a > math.MinInt32 && a <= math.MaxInt32 {
			holds(fmt.Sprintf("GoSpanOf(%d)", a), A)
			holds("GoSpanNumber("+A+")", fmt.Sprint(int64(a)))
		} else {
			holds("GoSpanSmall("+A+")", "FALSE")
		}
		if n := a.Milliseconds(); n == int64(int32(n)) {
			holds("GoSpanCount("+A+", 86400000, 1000, 1000000)", fmt.Sprint(n))
		}
		if n := a.Microseconds(); n == int64(int32(n)) {
			holds("GoSpanCount("+A+", 0, 1000000, 1000)", fmt.Sprint(n))
		}
		for _, n := range []int{0, 1, 5, 31, 62, 63} {
			ranged(fmt.Sprintf("GoSpanShl(%s, %d)", A, n), new(big.Int).Lsh(of(a), uint(n)))
			holds(fmt.Sprintf("GoSpanShr(%s, %d)", A, n), text(a>>n))
		}
		for _, b := range pool {
			B := text(b)
			holds("GoSpanLess("+A+", "+B+")", yes(a < b))
			holds("("+A+" = "+B+")", yes(a == b))
			ranged("GoSpanAdd("+A+", "+B+")", new(big.Int).Add(of(a), of(b)))
			ranged("GoSpanSub("+A+", "+B+")", new(big.Int).Sub(of(a), of(b)))
			// Two factors that each pass 2.1s have a product past int64
			// or close to it, and the model refuses them all.
			if min(a.Abs(), b.Abs()) <= math.MaxInt32 {
				ranged("GoSpanMul("+A+", "+B+")", new(big.Int).Mul(of(a), of(b)))
			} else {
				holds("GoSpanFits(GoSpanMul("+A+", "+B+"))", "FALSE")
			}
			if b == 0 {
				continue
			}
			ranged("GoSpanQuo("+A+", "+B+")", new(big.Int).Quo(of(a), of(b)))
			holds("GoSpanRem("+A+", "+B+")", text(a%b))
			holds("GoSpanTruncate("+A+", "+B+")", text(a.Truncate(b)))
			holds("GoSpanRound("+A+", "+B+")", text(a.Round(b)))
		}
	}
	check := func(rows []string) verdict {
		t.Helper()
		return pairsAgree(t, "GoSpans", extract.Spans, rows)
	}
	if got := check(rows); got.Status != "ok" || !got.clean || got.Distinct != 1 {
		t.Errorf("the model's durations differ from Go's: %s %s", got.Status, got.Message)
	}
	t.Logf("%d results compared", len(rows))
	// Each control states a result Go does not give.
	for _, wrong := range []string{
		"<<GoSpanQuo(" + text(-7) + ", " + text(2) + "), " + text(-4) + ">>",
		"<<GoSpanRound(" + text(1500*time.Millisecond) + ", " + text(time.Second) + "), " + text(time.Second) + ">>",
		"<<GoSpanText(" + text(90*time.Second) + `), "90s">>`,
		"<<GoSpanFits(GoSpanAdd(" + text(math.MaxInt64) + ", " + text(1) + ")), TRUE>>",
		"<<GoSpanLess(" + text(-1) + ", " + text(0) + "), FALSE>>",
	} {
		if got := check([]string{wrong}); got.Status != "invariant-init" || got.Name != "Agrees" {
			t.Errorf("want %s to break the rule, got %s %s %s", wrong, got.Status, got.Name, got.Message)
		}
	}
}

// pairsAgree has the checker compare the two sides of each row, <<got, want>>,
// with the operators given.
func pairsAgree(t *testing.T, module, operators string, rows []string) verdict {
	t.Helper()
	var b strings.Builder
	fmt.Fprintf(&b, "---- MODULE %s ----\nEXTENDS Integers, Sequences, TLC\nVARIABLE held\n%s", module, operators)
	var parts []string
	for i := 0; i < len(rows); i += 100 {
		name := fmt.Sprintf("Rows%d", i)
		fmt.Fprintf(&b, "%s == <<%s>>\n", name, strings.Join(rows[i:min(i+100, len(rows))], ",\n  "))
		parts = append(parts, fmt.Sprintf("/\\ \\A i \\in 1..Len(%[1]s) : %[1]s[i][1] = %[1]s[i][2]", name))
	}
	b.WriteString("Agrees ==\n  " + strings.Join(parts, "\n  ") + "\nInit == held = 0\nNext == held' = held\n====\n")
	return arithmeticVerdict(t, module, b.String())
}
