package extract

import (
	"go/token"
	"go/types"
	"slices"
	"testing"
)

// A comparison gets a number for each way it can go that the policy's own values
// leave out, and no other, since each costs states.
func TestNumbersForComparisons(t *testing.T) {
	type comparison struct {
		op token.Token
		n  int64
	}
	result, field := []string{"-1", "0", "1"}, []string{"-1", "0"}
	for name, test := range map[string]struct {
		kind types.BasicKind
		own  []string
		with []comparison
		want []int64
	}{
		"above a threshold":            {types.Int, result, []comparison{{token.GTR, 5}}, []int64{6}},
		"below one":                    {types.Int, result, []comparison{{token.LSS, -7}}, []int64{-8}},
		"in, below and above a range":  {types.Int, result, []comparison{{token.GTR, 10}, {token.LSS, 20}}, []int64{11, 20}},
		"equal to a number":            {types.Int, result, []comparison{{token.EQL, 404}}, []int64{404}},
		"a sign":                       {types.Int, result, []comparison{{token.LSS, 0}, {token.EQL, 0}}, nil},
		"a field above zero":           {types.Int, field, []comparison{{token.GTR, 0}}, []int64{1}},
		"equal to every one it has":    {types.Int, result, []comparison{{token.EQL, -1}, {token.EQL, 0}, {token.EQL, 1}}, []int64{2}},
		"the end of a small range":     {types.Int, result, []comparison{{token.GTR, 5}, {token.LSS, 8}, {token.EQL, 6}}, []int64{6, 7, 8}},
		"past the ends of its type":    {types.Uint8, []string{"0", "1"}, []comparison{{token.GTR, 255}, {token.LSS, 0}}, nil},
		"the last number of its type":  {types.Int8, result, []comparison{{token.GEQ, 127}}, []int64{127}},
		"past what the checker counts": {types.Int64, result, []comparison{{token.GTR, 1 << 40}}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			made := madeUp{}
			demands := map[madeUp]demand{}
			for _, c := range test.with {
				flowOrigins{made: []flowMade{{madeUp: made}}}.meets(c.op, flowOrigins{consts: []flowConst{{number: c.n}}}, demands)
			}
			if got := numbersFor(demands[made], types.Typ[test.kind], test.own); !slices.Equal(got, test.want) {
				t.Errorf("got %v, want %v", got, test.want)
			}
		})
	}
}
