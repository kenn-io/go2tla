package bigconsts

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func asGo(d *device) bool   { return !modelcheck.Done("a") || d.out == 110 }
func equal(d *device) bool  { return !modelcheck.Done("a") || d.out == 1111 }
func always(d *device) bool { return true }

// A comparison with a constant above the checker's range has the answer
// Go gives, on either side and with each operator.
func TestAComparisonWithALargeConstantHasGosAnswer(t *testing.T) {
	d := fresh()
	d.exhausted()
	if d.out != 110 {
		t.Fatalf("Go stores %d", d.out)
	}
	scenariotest.Verify(t, fresh, (*device).exhausted, "AsGo", asGo)
	scenariotest.Breaks(t, fresh, (*device).exhausted, "Equal", equal)
}

// The other side is still read, with its checks, and the constant in
// arithmetic is refused where it is read.
func TestTheOtherSideIsReadAndArithmeticIsRefused(t *testing.T) {
	scenariotest.PanicWithPrefix(t, scenariotest.One(fresh, (*device).nilGeneration, "Any", always), "",
		"panic: runtime error: invalid memory address or nil pointer dereference")
	scenariotest.Refused(t, scenariotest.One(fresh, (*device).adds, "Any", always),
		"math.MaxUint64 is above the largest integer the checker holds")
}

func saturated(d *device) bool { return !modelcheck.Done("a") || d.out == 42 }

// min of an integer and math.MaxUint64 less another is the integer, since
// the model holds no integer that large: the step of a sum that stops at
// the top. What the constant is less is still read, with its checks.
func TestASumThatStopsAtTheTopAddsAsGoDoes(t *testing.T) {
	d, c := fresh(), fresh()
	d.saturates()
	c.saturatesControl()
	if d.out != 42 || c.out == 42 {
		t.Fatalf("Go stores %d and %d", d.out, c.out)
	}
	scenariotest.Verify(t, fresh, (*device).saturates, "Saturated", saturated)
	scenariotest.Breaks(t, fresh, (*device).saturatesControl, "Saturated", saturated)
	scenariotest.PanicWithPrefix(t, scenariotest.One(fresh, (*device).saturatesNil, "Any", always), "",
		"panic: runtime error: invalid memory address or nil pointer dereference")
}
