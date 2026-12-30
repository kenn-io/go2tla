package globals

import "slices"

// actionParams is a table of the parameters each action takes, as a map
// whose values are slices. The package only reads them.
var actionParams = map[string][]string{
	"retry": {"none", "network", "provider"},
	"wait":  []string{"none", "certificate"},
}

// validParam looks the parameters of an action up and asks whether one is
// among them, as an action is validated.
func (b *box) validParam(action, param string) {
	params, ok := actionParams[action]
	b.done = ok && slices.Contains(params, param)
	b.n = len(params) + len(actionParams["wait"]) + len(params[1])*100
	for _, values := range actionParams {
		b.n += len(values)
	}
	if actionParams["none"] == nil {
		b.n += 10
	}
}

// validRetry asks for a parameter retry takes: 3 + 2 + 700 for "network",
// its second parameter, + 5 + 10 is 720.
func (b *box) validRetry() { b.validParam("retry", "network") }

// validRetryControl asks for one wait takes, which has two parameters and
// "certificate" second.
func (b *box) validRetryControl() { b.validParam("wait", "certificate") }

// grownParams, sortedParams, passedParams and itemParams are tables the
// package may change: through a variable it keeps a value in, by sorting
// one in place, through a function it hands the table to, and through a
// method of an element.
var (
	grownParams  = map[string][]int{"a": {2, 1}}
	sortedParams = map[string][]int{"a": {2, 1}}
	passedParams = map[string][]int{"a": {2, 1}}
	itemParams   = map[string][]param{"a": {{n: 1}}}
)

type param struct{ n int }

func (p *param) bump() { p.n++ }

func (b *box) changeKept() {
	values := grownParams["a"]
	values[0] = 3
}

func (b *box) sortParams() { slices.Sort(sortedParams["a"]) }

func changeIn(table map[string][]int) {
	values := table["a"]
	values[0] = 3
}

func (b *box) passParams() { changeIn(passedParams) }

func (b *box) bumpItem() { itemParams["a"][0].bump() }

// logLevels is a table the package hands to slices.Contains, through a
// helper, and tablePath one it compares with slices.Equal.
var (
	logLevels = []string{"debug", "info", "warn"}
	tablePath = []string{"updates", "channel"}
)

func validateLevel(level string, allowed []string) bool {
	return slices.Contains(allowed, level)
}

// checkLevels reads both tables: 3 levels, and a path of 2.
func (b *box) checkLevels() {
	b.done = validateLevel("info", logLevels) && slices.Equal(tablePath, []string{"updates", "channel"}) && slices.Index(logLevels, "warn") == 2
	b.n = len(logLevels)*10 + len(tablePath)
}

// levelParams is a table of a named integer with a method that changes it
// in place.
var levelParams = map[string][]level{"a": {1}}

type level int

func (v *level) raise() { *v++ }

func (b *box) raiseLevel() { levelParams["a"][0].raise() }
