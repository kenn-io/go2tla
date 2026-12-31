package engine

import (
	"fmt"
	"math"
	"math/big"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"go.kenn.io/go2tla/internal/extract"
	"go.kenn.io/go2tla/internal/tla"
)

// An integer past 32 bits is held as the span of its value, and computed with
// in int64. Each operator is held to Go's result on every pair of a pool that
// has the edges of 32 and 64 bits on both sides of zero.
func TestTheModelsWideIntegersAgreeWithGo(t *testing.T) {
	random := rand.New(rand.NewPCG(7, 11))
	pool := []int64{0, 1, -1, 2, -7, 10, 1000, 1 << 16, 1<<30 - 1, 1 << 30, -1 << 30, -1<<30 - 1, 1 << 31, math.MaxInt32, math.MaxInt32 - 1, math.MinInt32, math.MinInt32 + 1, math.MinInt32 - 1, math.MaxUint32, math.MaxUint32 + 1,
		1_700_000_000_123, 86_400_000_000_000, 1 << 53, math.MaxInt64, math.MaxInt64 - 1, math.MinInt64, math.MinInt64 + 1}
	for range 6 {
		n := random.Int64() >> random.IntN(63)
		pool = append(pool, n, -n)
	}
	yes := func(b bool) string { return strings.ToUpper(fmt.Sprint(b)) }
	var rows []string
	holds := func(got, want string) { rows = append(rows, "<<"+got+", "+want+">>") }
	// number wants the one form an integer has. The checker stops at = of a
	// number and of an integer past 32 bits, so another form of the same
	// integer fails the test too.
	number := func(got string, want int64) { holds(got, extract.Integer(want)) }
	fits := func(n *big.Int) bool { return n.IsInt64() }
	for _, a := range pool {
		A := extract.Integer(a)
		holds("GoIntText("+A+")", fmt.Sprintf("%q", fmt.Sprint(a)))
		holds("GoWide("+A+")", yes(a != int64(int32(a))))
		number("GoIntWrap(GoIntSub(0, "+A+"))", -a)
		for _, n := range []int{0, 1, 31, 32, 63} {
			number(fmt.Sprintf("GoIntShr(%s, %d)", A, n), a>>n)
			if a<<n>>n == a {
				number(fmt.Sprintf("GoIntShl(%s, %d)", A, n), a<<n)
			}
		}
		for _, b := range pool {
			B := extract.Integer(b)
			holds("GoIntLess("+A+", "+B+")", yes(a < b))
			holds("GoIntSame("+A+", "+B+")", yes(a == b))
			number("GoIntWrap(GoIntAdd("+A+", "+B+"))", a+b)
			number("GoIntWrap(GoIntSub("+A+", "+B+"))", a-b)
			if product := new(big.Int).Mul(big.NewInt(a), big.NewInt(b)); fits(product) {
				number("GoIntMul("+A+", "+B+")", a*b)
			} else {
				holds("GoSpanFits(GoIntSpan(GoIntMul("+A+", "+B+")))", "FALSE")
			}
			number("GoIntBits(\"&\", "+A+", "+B+")", a&b)
			number("GoIntBits(\"|\", "+A+", "+B+")", a|b)
			number("GoIntBits(\"^\", "+A+", "+B+")", a^b)
			number("GoIntBits(\"&^\", "+A+", "+B+")", a&^b)
			if b != 0 {
				number("GoIntWrap(GoIntQuo("+A+", "+B+"))", a/b)
				number("GoIntRem("+A+", "+B+")", a%b)
			}
		}
	}
	// A time made from a count of seconds, milliseconds or microseconds.
	counts := append(slices.Clone(pool), 253_402_300_799, 253_402_300_799_999, 253_402_300_799_999_999, -62_135_596_800, -1500, 1500)
	const day = 24 * time.Hour
	for _, unit := range []time.Duration{time.Second, time.Millisecond, time.Microsecond} {
		perDay := int64(day / unit)
		for _, n := range counts {
			days, rest := n/perDay, n%perDay
			if rest < 0 {
				days, rest = days-1, rest+perDay
			}
			if days < -1_000_000_000 || days > 1_000_000_000 {
				continue
			}
			nanos := time.Duration(rest) * unit
			holds(fmt.Sprintf("GoTimeCounted(%s, %s, %s).at", extract.Integer(n), spanLiteral(big.NewInt(perDay)), spanLiteral(big.NewInt(int64(unit)))),
				fmt.Sprintf("<<%d, %d, %d>>", 719162+days, int64(nanos/time.Second), int64(nanos%time.Second)))
		}
	}
	operators := tla.Order(extract.WideTimes + "GoYearOne == <<>>\n" + extract.Wides + extract.Bits + extract.Unknowns + extract.Spans + "GoReadReason == \"\"\n")
	if got := pairsAgree(t, "GoWideInts", operators, rows); got.Status != "ok" || !got.clean || got.Distinct != 1 {
		t.Errorf("the model's integers differ from Go's: %s %s", got.Status, got.Message)
	}
	t.Logf("%d results compared", len(rows))
	// Each control states a result Go does not give.
	big, one := extract.Integer(math.MaxInt64), extract.Integer(1)
	for _, wrong := range []string{
		"<<GoIntLess(" + big + ", " + one + "), TRUE>>",
		"<<GoIntSame(" + big + ", " + extract.Integer(math.MaxInt64-1) + "), TRUE>>",
		"<<GoIntSame(GoIntWrap(GoIntAdd(" + big + ", " + one + ")), " + big + "), TRUE>>",
		"<<GoIntText(" + big + "), \"9223372036854775806\">>",
		// The same integer in another form is not the same value.
		"<<[unknown |-> <<-1, 86397, 852516352>>], -2147483647 - 1>>",
		"<<GoIntSame(GoIntBits(\"&\", " + big + ", 255), 254), TRUE>>",
	} {
		if got := pairsAgree(t, "GoWideInts", operators, []string{wrong}); got.Status == "ok" {
			t.Errorf("want %s to break the rule, got %s %s %s", wrong, got.Status, got.Name, got.Message)
		}
	}
}
