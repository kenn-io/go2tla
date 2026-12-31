package engine

import (
	"fmt"
	"strings"
	"testing"

	"go.kenn.io/go2tla/internal/extract"
	"go.kenn.io/go2tla/internal/tla"
)

// The search for a value the check does not know reads how the checker prints
// a value, piece by piece. It must find one wherever it starts, so each of
// these is put after every number of characters up to past two pieces.
func TestAnUnknownValueIsFoundAtAnyPlace(t *testing.T) {
	var rows []string
	for _, tc := range []struct {
		text string
		want bool
	}{
		{"[unknown |-> 7]", true},
		{"[unknown |-> 7", true},
		{"[unknown ", true},
		{"<unknown>", true},
		// The span of an integer past 32 bits is known.
		{"[unknown |-> <<0, 4, 294967296>>]", false},
		{"[unknown", false},
		{"<unknown", false},
	} {
		for before := range 150 {
			for _, fill := range []string{"a", "\U0001f600"} {
				for _, after := range []int{0, 90} {
					value := strings.Repeat(fill, before) + tc.text + strings.Repeat("b", after)
					rows = append(rows, fmt.Sprintf("<<GoHoldsUnknown(\"%s\"), %s>>", value, strings.ToUpper(fmt.Sprint(tc.want))))
				}
			}
		}
	}
	rows = append(rows, "<<GoHoldsUnknown(<<1, <<2, \"wall\">>>>), TRUE>>", "<<GoHoldsUnknown(\"\"), FALSE>>")
	operators := tla.Order(extract.Unknowns)
	if got := pairsAgree(t, "GoFinds", operators, rows); got.Status != "ok" || !got.clean || got.Distinct != 1 {
		t.Errorf("a value is missed, or one is found that is known: %s %s", got.Status, got.Message)
	}
	// Control: a wrong answer is reported.
	if got := pairsAgree(t, "GoFinds", operators, []string{"<<GoHoldsUnknown(\"<unknown>\"), FALSE>>"}); got.Status == "ok" {
		t.Error("want the wrong answer reported")
	}
}
