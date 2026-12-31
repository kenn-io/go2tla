package slices

import (
	"fmt"
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func TestSliceWritesAgreeWithGo(t *testing.T) {
	setup := func() *box { return &box{list: []int{7, 1, 2, 3, 4, 8}} }
	scenariotest.AsGo(t, setup, map[string]func(*box){
		"overlapping copy to the right": func(b *box) {
			b.out = copy(b.list[2:5], b.list[1:4])
		},
		"overlapping copy to the left": func(b *box) {
			b.out = copy(b.list[1:4], b.list[2:5])
		},
		"clear inside a subslice": func(b *box) {
			middle := b.list[1:5]
			clear(middle[1:3])
		},
	}, func(b *box) string {
		x := b.list
		return fmt.Sprintf(`Box["out"] = %d /\ goHeap[Box["list"].a].range = <<%d, %d, %d, %d, %d, %d>>`,
			b.out, x[0], x[1], x[2], x[3], x[4], x[5])
	})
}
