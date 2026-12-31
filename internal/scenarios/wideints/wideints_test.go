package wideints

import (
	"math"
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

// The model holds an integer past 32 bits, and gives Go's result for what the
// code does with it. Each function stores 42 where it computed that, in Go and
// in the model.
func TestIntegersPast32BitsAgreeWithGo(t *testing.T) {
	for name, run := range map[string]func(*box){
		"compared only": (*box).onlyCompares, "a least value": (*box).least, "an overflow guard": (*box).overflowGuard,
		"arithmetic": (*box).arithmetic, "wrapping around": (*box).wraps, "masks and shifts": (*box).masks,
		"a complement of a uint32": (*box).complements, "printed": (*box).prints, "times and durations": (*box).times,
		"in structs, arrays and interfaces": (*box).structs, "in slices": (*box).lists, "in an atomic": (*box).atomics, "in a switch": (*box).switches, "in one of two outcomes of a step": (*box).oneStepTwoLimits,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := scenariotest.Run(t, fresh, run).out; got != 42 {
				t.Fatalf("Go stores %d, want 42", got)
			}
			scenariotest.Verify(t, fresh, run, "Stored", func(b *box) bool { return !go2tla.Done("a") || b.out == 42 })
			scenariotest.Breaks(t, fresh, run, "Stored", func(b *box) bool { return !go2tla.Done("a") || b.out != 42 })
		})
	}
}

// A rule compares with a constant past 32 bits too.
func TestARuleComparesWithALargeConstant(t *testing.T) {
	scenariotest.Verify(t, fresh, (*box).keepsTheLargest, "Largest", func(b *box) bool { return !go2tla.Done("a") || b.limit == math.MaxInt64 })
	scenariotest.Breaks(t, fresh, (*box).keepsTheLargest, "Largest", func(b *box) bool { return !go2tla.Done("a") || b.limit == math.MaxInt64-1 })
	scenariotest.Verify(t, fresh, (*box).keepsTheLargest, "Below", func(b *box) bool {
		return b.small < math.MaxInt64 && b.limit <= math.MaxInt64 && b.size < math.MaxUint64
	})
	scenariotest.Breaks(t, fresh, (*box).keepsTheLargest, "Below", func(b *box) bool { return b.limit < math.MaxInt64 })
}

// A use the model does not follow ends the check, and says which number and
// where. It never gives a verdict on another number.
func TestAUseTheModelDoesNotFollowEndsTheCheck(t *testing.T) {
	for name, c := range map[string]struct {
		run  func(*box)
		want []string
	}{
		"an index":                             {(*box).index, []string{"this reads 1099511627776, an integer past the 32 bits", "wideints.go:"}},
		"a key of a map":                       {(*box).mapKey, []string{"this reads 1099511627776, an integer past the 32 bits", "wideints.go:"}},
		"a product past int64":                 {(*box).product, []string{"a int64 left the range of its type", "wideints.go:"}},
		"a uint64 past int64":                  {(*box).unsignedPastInt64, []string{"above 9223372036854775807", "wideints.go:"}},
		"a conversion to an int32":             {(*box).narrow, []string{"a int32 left the range of its type", "wideints.go:"}},
		"an unknown one in an array of arrays": {(*box).unknownInARow, []string{"holds what the check does not know", "wideints.go:"}},
		"a sum of small integers":              {(*box).computedPast, []string{"the 32 bits the checker computes in", "2147483647+1"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			stopped := scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, c.run, "Any", func(*box) bool { return true }), "", c.want...)
			if !strings.Contains(stopped.Error(), "Nothing was proven") {
				t.Errorf("the error does not say that nothing was proven: %v", stopped)
			}
		})
	}
}

// A contract has no operators for such an integer, so a check with one ends
// at the first state that holds it.
func TestAContractDoesNotReadALargeInteger(t *testing.T) {
	contract := scenariotest.Contract(t, "Small", "EXTENDS GoData, Integers\nSmall == goHeap[goRoot][\"small\"] = 7\n", "INVARIANT Small")
	scenariotest.UnfinishedBecause(t, scenariotest.Actor(fresh, (*box).keepsTheLargest), contract, "9223372036854775807, an integer past the 32 bits")
	// Control: code that only compares with one stores none.
	scenariotest.Actor(fresh, (*box).onlyCompares).Verify(t, contract)
}
