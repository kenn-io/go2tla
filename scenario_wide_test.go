package go2tla

import (
	"fmt"
	"math"
	"math/rand/v2"
	"strings"
	"testing"

	"go.kenn.io/go2tla/internal/extract"
	"go.kenn.io/go2tla/internal/tla"
)

// An integer past 32 bits is held as the span of its value, and computed with
// in int64. Each operator is held to Go's result on every pair of a pool that
// has the edges of 32 and 64 bits on both sides of zero.
func TestTheModelsWideIntegersAgreeWithGo(t *testing.T) {
	random := rand.New(rand.NewPCG(7, 11))
	pool := []int64{0, 1, -1, 2, -7, 10, 1000, math.MaxInt32, math.MinInt32, math.MaxInt32 + 1, math.MinInt32 - 1, math.MaxUint32, math.MaxUint32 + 1,
		1_700_000_000_123, 86_400_000_000_000, math.MaxInt64, math.MaxInt64 - 1, math.MinInt64, math.MinInt64 + 1}
	for range 6 {
		n := random.Int64() >> random.IntN(63)
		pool = append(pool, n, -n)
	}
	yes := func(b bool) string { return strings.ToUpper(fmt.Sprint(b)) }
	var rows []string
	holds := func(got, want string) { rows = append(rows, "<<"+got+", "+want+">>") }
	// number compares as integers, since the least 32-bit one has two forms.
	number := func(got string, want int64) { holds("GoIntSame("+got+", "+extract.Integer(want)+")", "TRUE") }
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
			if small := a == int64(int32(a)) && a != math.MinInt32; small && b != 0 && (a*b)/b == a {
				number("GoIntMul("+A+", "+B+")", a*b)
				number("GoIntMul("+B+", "+A+")", a*b)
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
	operators := tla.Order(extract.Wides + extract.Bits + extract.Unknowns + extract.Spans + "GoReadReason == \"\"\n")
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
		"<<GoIntSame(GoIntBits(\"&\", " + big + ", 255), 254), TRUE>>",
	} {
		if got := pairsAgree(t, "GoWideInts", operators, []string{wrong}); got.Status != "invariant-init" || got.Name != "Agrees" {
			t.Errorf("want %s to break the rule, got %s %s %s", wrong, got.Status, got.Name, got.Message)
		}
	}
}
