package wideints

import (
	"errors"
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
		"in structs, arrays and interfaces": (*box).structs, "in slices": (*box).lists, "in an atomic": (*box).atomics, "in a switch": (*box).switches, "with signs and conversions": (*box).signs, "in package variables": (*box).packageVariables,
		"moved about": (*box).moves, "only the result compared": (*box).onlyTheResultIsLarge, "only a local result": (*box).aLocalResultIsLarge,
		"one form": (*box).oneForm, "looked up in a map": (*box).looksUp, "a time in the year 9999": (*box).neverExpires, "a range": (*box).rangesOverALargeNumber, "the size of a semaphore": (*box).weighs, "in one of two outcomes of a step": (*box).oneStepTwoLimits,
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

// A variable of a rule holds a large constant, and the model small integers
// alone. Each rule has an opposite that breaks.
func TestARulesVariableHoldsALargeConstant(t *testing.T) {
	stores := func(b *box) { b.out = 42; b.limits() }
	for name, c := range map[string]struct{ holds, breaks func(*box) bool }{
		"ordered": {
			func(b *box) bool { limit := int64(1 << 40); return b.out < limit },
			func(b *box) bool { limit := int64(1 << 40); return b.out > limit },
		},
		"ordered, below": {
			func(b *box) bool { least := int64(-1 << 40); return least <= b.out },
			func(b *box) bool { least := int64(-1 << 40); return least >= b.out },
		},
		"equal": {
			func(b *box) bool { limit := int64(1 << 40); return b.out != limit },
			func(b *box) bool { limit := int64(1 << 40); return b.out == limit },
		},
		"copied, in parentheses": {
			func(b *box) bool {
				limit := int64(1 << 40)
				again := (limit)
				return (b.out) < (again) && again == limit
			},
			func(b *box) bool {
				limit := int64(1 << 40)
				again := (limit)
				return again < limit || (b.out) > (again)
			},
		},
		"on one side of an if": {
			func(b *box) bool {
				limit := int64(math.MaxInt64)
				if b.small == 7 {
					return b.out < limit
				}
				return b.out == 1
			},
			func(b *box) bool {
				limit := int64(math.MaxInt64)
				if b.small == 7 {
					return b.out == limit
				}
				return true
			},
		},
		"past int64": {
			func(b *box) bool { most := uint64(math.MaxUint64); return b.size < most },
			func(b *box) bool { most := uint64(math.MaxUint64); return b.size == most },
		},
		"over every object": {
			func(b *box) bool {
				for _, p := range go2tla.All[*part]() {
					limit := int64(1 << 40)
					if p.n >= limit {
						return false
					}
				}
				return true
			},
			func(b *box) bool {
				for _, p := range go2tla.All[*part]() {
					limit := int64(1 << 40)
					if p.n < limit {
						return false
					}
				}
				return true
			},
		},
		"a key of a map": {
			func(b *box) bool {
				key := int64(1 << 40)
				near := int64(3)
				return b.seen[key] == 0 && b.seen[1<<41] == 0 && (!go2tla.Done("a") || b.seen[near] == 5)
			},
			func(b *box) bool { key := int64(1 << 40); return b.seen[key] == 5 },
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			scenariotest.Verify(t, fresh, stores, "Holds", c.holds)
			scenariotest.Breaks(t, fresh, stores, "Holds", c.breaks)
		})
	}
}

// The objects a rule ranges over may hold a large integer, beside small ones.
func TestARuleRangesOverLargeFields(t *testing.T) {
	for _, over := range []struct {
		name  string
		rule  func(*box) bool
		holds bool
	}{
		{"none is over the quota", func(*box) bool {
			for _, p := range go2tla.All[*part]() {
				if p.n > quota {
					return false
				}
			}
			return true
		}, true},
		{"none is at the quota", func(*box) bool {
			for _, p := range go2tla.All[*part]() {
				at := p.n
				if at == quota {
					return false
				}
			}
			return true
		}, false},
		{"no two are the same", func(*box) bool {
			for _, p := range go2tla.All[*part]() {
				for _, q := range go2tla.All[*part]() {
					if p != q && p.n == q.n {
						return false
					}
				}
			}
			return true
		}, true},
	} {
		if over.holds {
			scenariotest.Verify(t, fresh, (*box).largeParts, "Rule", over.rule)
		} else {
			scenariotest.Breaks(t, fresh, (*box).largeParts, "Rule", over.rule)
		}
	}
}

// A use the model does not follow ends the check, and says which number and
// where. It never gives a verdict on another number.
func TestAUseTheModelDoesNotFollowEndsTheCheck(t *testing.T) {
	for name, c := range map[string]struct {
		run  func(*box)
		want []string
	}{
		"an index":                 {(*box).index, []string{"this reads 1099511627776, an integer past the 32 bits", "wideints.go:"}},
		"a key of a map":           {(*box).mapKey, []string{"this reads 1099511627776, an integer past the 32 bits", "wideints.go:"}},
		"a product past int64":     {(*box).product, []string{"a int64 left the range of its type", "wideints.go:"}},
		"a uint64 past int64":      {(*box).unsignedPastInt64, []string{"above 9223372036854775807", "wideints.go:"}},
		"a conversion to an int32": {(*box).narrow, []string{"a int32 left the range of its type", "wideints.go:"}},
		"a sum of small integers":  {(*box).computedPast, []string{"the 32 bits the checker computes in", "2147483647+1"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			stopped := scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, c.run, "Any", func(*box) bool { return true }), c.want...)
			if !strings.Contains(stopped.Error(), "Nothing was proven") {
				t.Errorf("the error does not say that nothing was proven: %v", stopped)
			}
		})
	}
}

// A state that holds a number computed another way is the same state. The caller
// starts, stores twice and ends, so with one state too many the search would
// pass the limit.
func TestANumberComputedTwoWaysIsOneState(t *testing.T) {
	check := scenariotest.One(fresh, (*box).storesOneNumber, "Any", func(*box) bool { return true })
	check.Verify(t, go2tla.MaxStates(4))
	// Control: the limit is as tight as it can be.
	if err := check.Check(t.Context(), go2tla.MaxStates(3)); !errors.As(err, new(*go2tla.Unfinished)) {
		t.Errorf("want one state fewer to stop the search, got %v", err)
	}
}

// A contract has no operators for such an integer, so a check with one ends
// at the first state that holds it.
func TestAContractDoesNotReadALargeInteger(t *testing.T) {
	contract := scenariotest.Contract(t, "Small", "EXTENDS GoData, Integers\nSmall == goHeap[goRoot][\"small\"] = 7\n", "INVARIANT Small")
	scenariotest.UnfinishedBecause(t, scenariotest.WithContract(scenariotest.Actor(fresh, (*box).keepsTheLargest), contract), "9223372036854775807, an integer past the 32 bits")
	// Control: code that only compares with one stores none.
	scenariotest.WithContract(scenariotest.Actor(fresh, (*box).onlyCompares), contract).Verify(t)
}
