package runes

import (
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

// A range over a string produces each character, at the index of its first
// byte, as Go does. Each control stores another number, in Go and in the
// model.
func TestARangeOverAStringRunsAsGoDoes(t *testing.T) {
	scenariotest.Stores42(t, fresh, func(b *box) int { return b.out }, []scenariotest.StoreCase[*box]{
		{"the index of each character's first byte", (*box).sumIndexes, (*box).sumIndexesControl},
		{"the index and the code of a character of two bytes", (*box).findWide, (*box).findWideControl},
		{"the value alone", (*box).countDigits, (*box).countDigitsControl},
		{"the string read once", (*box).readOnce, (*box).readOnceControl},
		{"an empty string", (*box).empty, (*box).emptyControl},
		{"a character of four bytes", (*box).wideRune, (*box).wideRuneControl},
	})
}
