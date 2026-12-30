package dot

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

// A package that imports time with a dot reads a timer's Reset as one
// that imports it by name does.
func TestResetWithTimeImportedWithADot(t *testing.T) {
	b := fresh()
	b.resetAfterFire()
	if b.n != 2 {
		t.Fatalf("Go runs it %d times", b.n)
	}
	scenariotest.Verify(t, fresh, (*box).resetAfterFire, "RanTwice", func(b *box) bool { return !modelcheck.Done("a") || b.n == 2 })
}
