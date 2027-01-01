package desk

import (
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

// Two ways through a step may end alike. A change then names its line where all
// of them made it on that line, and otherwise says that nobody can tell.
func TestAChangeNamesALineOnlyWhereEveryWayAgrees(t *testing.T) {
	for name, test := range map[string]struct {
		run  func(*Post)
		rule func(*Post) bool
		want []string
	}{
		"two cases that do the same": {(*Post).Either, func(p *Post) bool { return p.other == 0 }, []string{
			"Post.mark: 0 -> 5  (line not known)", "Post.other: 0 -> 1  (ways.go:34)"}},
		"the first of two cases":  {(*Post).Differs, func(p *Post) bool { return p.mark != 5 }, []string{"Post.mark: 0 -> 5  (ways.go:42)"}},
		"the second of two cases": {(*Post).Differs, func(p *Post) bool { return p.mark != 6 }, []string{"Post.mark: 0 -> 6  (ways.go:44)"}},
		"a comparison that the clock keeps": {(*Post).Late, func(p *Post) bool { return p.other == 0 }, []string{
			"Post.mark: 0 -> 5  (ways.go:61)", "Post.other: 0 -> 1  (ways.go:53)"}},
		"the entries of a map": {(*Post).Empty, func(p *Post) bool { return p.mark == 0 }, []string{
			`Post.mark: 0 -> 21  (ways.go:68)`, `Post.open["a"] deleted, was 1  (ways.go:69)`}},
		"any entry of a map": {(*Post).Order, func(p *Post) bool { return p.mark == 0 }, []string{
			"Post.mark: 0 -> 1  (line not known)", "Post.other: 0 -> 2  (ways.go:81)"}},
		"what it makes": {(*Post).Makes, func(p *Post) bool { return p.other == 0 }, []string{
			`new map[string]int#Ann.1 {"a": 3}  (ways.go:89, 90, 91)`, "new [2]int = [7, 8]  (ways.go:94, 95)"}},
	} {
		t.Run(name, func(t *testing.T) {
			v := scenariotest.Printed(t, go2tla.Scenario[*Post]{
				Setup: newPost, Actors: map[string]func(*Post){"Ann": test.run}, Rules: map[string]func(*Post) bool{"Rule": test.rule},
			}, "Rule")
			text := strings.Join(v.Steps, "\n") + "\n"
			for _, want := range test.want {
				if !strings.Contains(text, " "+want+"\n") {
					t.Errorf("the text has no %q:\n%s", want, text)
				}
			}
		})
	}
}
