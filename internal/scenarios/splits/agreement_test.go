package splits

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func TestSplitsAgreeWithGo(t *testing.T) {
	scenariotest.AsGo(t, fresh, map[string]func(*box){
		"one part per rune of mixed widths": func(b *box) {
			for part := range strings.SplitSeq("aé界🙂b", "") {
				b.add(part)
			}
		},
		"adjacent separators of two runes": func(b *box) {
			for part := range strings.SplitSeq("a🙂:🙂:b🙂:", "🙂:") {
				b.add(part)
			}
		},
		"strings sorted by their bytes": func(b *box) {
			words := []string{"é", "ab", "b", "B", "a", "🙂"}
			sort.Strings(words)
			for _, word := range words {
				b.add(word)
			}
		},
		"strings compared by their bytes": func(b *box) {
			for _, pair := range [][2]string{{"ab", "b"}, {"B", "a"}, {"é", "z"}, {"a", "a"}, {"ab", "a"}} {
				switch {
				case pair[0] < pair[1]:
					b.add("lt")
				case pair[0] >= pair[1] && pair[0] != pair[1]:
					b.add("gt")
				default:
					b.add("eq")
				}
			}
		},
		"emoji beside runs of whitespace": func(b *box) {
			for part := range strings.FieldsSeq("\t🙂  go\n🙂\t") {
				b.add(part)
			}
		},
		"separator matches do not overlap": func(b *box) {
			for part := range strings.SplitSeq("ababaaba", "aba") {
				b.add(part)
			}
		},
		"split keeps the original string after reassignment": func(b *box) {
			for part := range strings.SplitSeq(b.list, ",") {
				b.list = ""
				b.add(part)
			}
		},
		"continue and break between fields": func(b *box) {
			for part := range strings.FieldsSeq("go\t #  界\r\n stop now") {
				if part == "#" {
					continue
				}
				if part == "stop" {
					break
				}
				b.add(part)
			}
		},
	}, func(b *box) string {
		return fmt.Sprintf(`Box["text"] = %q /\ Box["n"] = %d`, b.text, b.n)
	})
}
