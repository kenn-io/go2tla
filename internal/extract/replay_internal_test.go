package extract

import "testing"

func TestTheLeastIntegerCanBeReadBack(t *testing.T) {
	got := readable(`[a |-> -2147483648, b |-> "is -2147483648", c |-> <<-2147483647, -2147483648>>]`)
	want := `[a |-> (-2147483647 - 1), b |-> "is -2147483648", c |-> <<-2147483647, (-2147483647 - 1)>>]`
	if got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
