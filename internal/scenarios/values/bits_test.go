package values

import (
	"fmt"
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

// The bit operators give what Go gives, for negative numbers too, and each
// control, which changes one bit or one count, stores another number in Go
// and in the model.
func TestTheBitOperatorsGiveWhatGoGives(t *testing.T) {
	scenariotest.Stores42(t, fresh, func(b *box) int { return b.out }, []scenariotest.StoreCase[*box]{
		{"& and | on a byte of a slice", (*box).setBits, (*box).setBitsControl},
		{"&, |, ^ and &^ of a negative number", (*box).negativeBits, (*box).negativeBitsControl},
		{"<< and >>, with a count past the width", (*box).shifts, (*box).shiftsControl},
		{"^x of an int and of a byte", (*box).complements, (*box).complementsControl},
		{"the operator assignments", (*box).bitAssignments, (*box).bitAssignmentsControl},
	})
}

// A negative shift count stops the program with Go's message.
func TestANegativeShiftCountStopsTheProgram(t *testing.T) {
	message := func() (got string) {
		defer func() { got = fmt.Sprint(recover()) }()
		(*box).shiftNegative(fresh())
		return ""
	}()
	if message != "runtime error: negative shift amount" {
		t.Fatalf("Go stops with %q", message)
	}
	scenariotest.Panic(t, scenariotest.WithContract(scenariotest.Actor(fresh, (*box).shiftNegative), scenariotest.Stored(t, 42)),
		"panic: runtime error: negative shift amount")
}

// Go drops a bit that a << shifts out of the type, and the model does not
// follow that, as it does not follow a sum that wraps.
func TestABitShiftedOutOfItsTypeEndsTheCheckUnfinished(t *testing.T) {
	if got := scenariotest.Run(t, fresh, (*box).shiftOut).out; got != 2 {
		t.Fatalf("Go stores %d, want 2", got)
	}
	scenariotest.UnfinishedBecause(t, scenariotest.WithContract(scenariotest.Actor(fresh, (*box).shiftOut), scenariotest.Stored(t, 2)),
		"bits.go:91", "a byte left the range")
}
