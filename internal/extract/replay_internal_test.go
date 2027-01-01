package extract

import (
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestTheLeastIntegerCanBeReadBack(t *testing.T) {
	got := readable(`[a |-> -2147483648, b |-> "is -2147483648", c |-> <<-2147483647, -2147483648>>]`)
	want := `[a |-> (-2147483647 - 1), b |-> "is -2147483648", c |-> <<-2147483647, (-2147483647 - 1)>>]`
	if got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// Where the checker was cut off, a step that may have more ways through it is
// left out: an instruction it did not go on from may have led to the end.
func TestAStepThatWasCutOffHasNoWay(t *testing.T) {
	ran := func(to, from string, step, pc int) string {
		return strconv.Quote("GoReplay <<" + to + ", " + from + ", " + strconv.Itoa(step) + `, "A", ` + strconv.Itoa(pc) + ", <<>>, <<>>>>")
	}
	end := func(step int, at string) string {
		return strconv.Quote("GoReplayed <<" + strconv.Itoa(step) + ", " + at + ">>")
	}
	const start, a, b, c = "<<0, 0>>", "<<1, 1>>", "<<2, 2>>", "<<3, 3>>"
	printed := strings.Join([]string{
		// One way, and a way that stops.
		ran(a, start, 1, 4), ran(b, start, 1, 4), ran(c, a, 1, 5), end(1, c),
		// Two ways to one end.
		ran(a, start, 2, 6), ran(b, start, 2, 7), ran(c, a, 2, 8), ran(c, b, 2, 9), end(2, c),
		// No way.
		ran(a, start, 3, 1),
		ran(a, start, 4, 2), end(4, a),
	}, "\n")
	for all, want := range map[bool]map[int][]string{
		true:  {1: {"0>2:4", "2>1:5"}, 2: {"0>3:6", "0>4:7", "3>1:8", "4>1:9"}, 4: {"0>1:2"}},
		false: {2: {"0>2:6", "0>3:7", "2>1:8", "3>1:9"}},
	} {
		steps := Replayed([]byte(printed), all)
		if len(steps) != len(want) {
			t.Errorf("all %v: got the steps %v", all, steps)
		}
		for n, step := range steps {
			var got []string
			for _, in := range step {
				got = append(got, strconv.Itoa(in.From)+">"+strconv.Itoa(in.To)+":"+strconv.Itoa(in.PC))
			}
			if slices.Sort(got); !slices.Equal(got, want[n]) {
				t.Errorf("all %v, step %d: got %v, want %v", all, n, got, want[n])
			}
		}
	}
}
