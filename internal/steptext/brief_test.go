package steptext

import (
	"strings"
	"testing"
)

func TestALongLineBreaksBetweenItsLargestParts(t *testing.T) {
	long := strings.Repeat("x", 60)
	for name, test := range map[string]struct{ line, want string }{
		"short": {`A enters f(a: 1, b: 2)`, `A enters f(a: 1, b: 2)`},
		"between arguments": {
			`A enters f(a: {p: 1, q: 2}, b: {p: "` + long + `", q: 2, r: "` + long + `"})`,
			"A enters f(a: {p: 1, q: 2},\n    " + `b: {p: "` + long + `", q: 2,` + "\n    " + `r: "` + long + `"})`,
		},
		"not in a text": {
			`d.name: "" -> "` + long + `, ` + long + `"`,
			`d.name: "" -> "` + long + `, ` + long + `"`,
		},
		"a part longer than a line": {
			`f("` + long + long + `", 2)`,
			`f("` + long + long + `",` + "\n    2)",
		},
	} {
		t.Run(name, func(t *testing.T) {
			if got := wrap(test.line, ""); got != test.want {
				t.Errorf("got\n%s\nwant\n%s", got, test.want)
			}
		})
	}
}
