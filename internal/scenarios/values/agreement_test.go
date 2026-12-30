package values

import (
	"math"
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

// Narrow sums stop the check on overflow. Shifting by the full width
// drops every bit, and a signed 64-bit sum can wrap back into range.
func TestIntegerEdgesAgreeWithGo(t *testing.T) {
	scenariotest.AsGo(t, fresh, map[string]func(*box){
		"int8 complement at the upper bound": func(b *box) {
			x := int8(math.MaxInt8 - 1)
			x++
			b.out = int(^x)
		},
		"uint8 shift out the top bit": func(b *box) {
			x := uint8(math.MaxUint8)
			width := 8
			b.out = int(x<<width) + int(x>>(width-1))
		},
		"int16 decrement to the lower bound": func(b *box) {
			x := int16(math.MinInt16 + 1)
			x--
			b.out = int(x)
		},
		"uint16 shift at the upper bound": func(b *box) {
			x := uint16(math.MaxUint16 - 1)
			x++
			width := 16
			b.out = int(x<<width) + int(x>>(width-1))
		},
		"int32 increment to the upper bound": func(b *box) {
			x := int32(math.MaxInt32 - 1)
			x++
			b.out = int(x)
		},
		"uint32 shift with the high bit set": func(b *box) {
			x := uint32(math.MaxUint32)
			width := 32
			b.out = int(x<<width) + int(x>>(width-1))
		},
		"int64 sum wraps to a small negative value": func(b *box) {
			x := int64(math.MaxInt64)
			x += math.MaxInt64 - 1
			b.out = int(x)
		},
		"uint64 shift past the largest bit the checker holds": func(b *box) {
			x := uint64(math.MaxInt64)
			width := 64
			b.out = int(x<<width) + int(x>>(width-2))
		},
	}, func(b *box) string {
		return `Box["out"] = ` + scenariotest.Int(b.out)
	})
}
