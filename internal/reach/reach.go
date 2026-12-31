// Package reach asks the checker, in the search that tests the rules, which of
// the states a scenario names in Reached some order of the callers comes to.
package reach

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"go.kenn.io/go2tla/internal/extract"
)

// States are the named states of a scenario, each a condition on the state of
// the model. The methods add nothing to a model that has none.
//
// Each state has a register of the checker, which an invariant sets where the
// state is met. A register is not part of a state of the model and the
// invariant is always true, so the search takes the steps it took without them.
type States []extract.TranslatedRule

const (
	// marker starts each line of the checker's answer.
	marker = "GoReached"
	// registers is the register before the first one used here. The number is
	// high so that another use of registers in the model does not meet these.
	registers = 1_000_000
)

// ours is the start of an answer. Other lines may have the marker in them, as a
// text of the program that something else prints.
var ours = regexp.MustCompile(`^<<\s*"` + marker + `"`)

var answer = regexp.MustCompile(`^<<"` + marker + `", (\d+), (TRUE|FALSE)>>$`)

// Definitions gives the definitions to add to the module, beside the rules.
//
// The checker prints one line for each state. It breaks a long set over
// several lines and writes a run of numbers as 1..40, which a reader has to
// know. A short tuple has one form.
func (s States) Definitions() string {
	if len(s) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\\* The states the scenario has to reach. An invariant notes each in a register.\n")
	for i, state := range s {
		n := registers + i + 1
		// The condition is not read again once it was met.
		fmt.Fprintf(&b, "%s%d == TLCGet(%d) \\/ ~(%s /\\ (%s)) \\/ TLCSet(%d, TRUE)\n", marker, i+1, n, extract.SetUp, state.Expr, n)
	}
	fmt.Fprintf(&b, "%[1]sAnswer == \\A n \\in 1..%[2]d : PrintT(<<\"%[1]s\", n, TLCGet(%[3]d + n)>>)\n", marker, len(s), registers)
	fmt.Fprintf(&b, "ASSUME \\A n \\in 1..%d : TLCSet(%d + n, FALSE)\n", len(s), registers)
	return b.String()
}

// Config gives the lines to add to the config, after those of the rules, so
// that a broken rule is the result in a state both are about.
func (s States) Config() string {
	if len(s) == 0 {
		return ""
	}
	var b strings.Builder
	for i := range s {
		fmt.Fprintf(&b, "INVARIANT %s%d\n", marker, i+1)
	}
	b.WriteString("POSTCONDITION " + marker + "Answer\n")
	return b.String()
}

// Missed reads the names of the states no order came to from what the checker
// printed. The answer counts only after a search that finished and broke no
// rule: the checker prints one after any search, and one that stopped early
// may have missed a state it had yet to come to. Unless there is one answer
// for each state, Missed fails, since a lost one would look like a pass.
func (s States) Missed(printed []byte) ([]string, error) {
	answers := make([]string, len(s))
	for line := range strings.Lines(string(printed)) {
		line = strings.TrimSpace(line)
		if !ours.MatchString(line) {
			continue
		}
		n := 0
		m := answer.FindStringSubmatch(line)
		if m != nil {
			n, _ = strconv.Atoi(m[1])
		}
		if n < 1 || n > len(s) || answers[n-1] != "" {
			return nil, fmt.Errorf("the checker's answer on which states it reached cannot be read: %q", line)
		}
		answers[n-1] = m[2]
	}
	var missed []string
	for i, state := range s {
		switch answers[i] {
		case "":
			return nil, fmt.Errorf("the checker did not say whether it reached %s", state.Name)
		case "FALSE":
			missed = append(missed, state.Name)
		}
	}
	return missed, nil
}

// Failed gives the name of the state whose condition the checker could not
// evaluate, or "" where its message is about something else.
func (s States) Failed(message string) string {
	for i, state := range s {
		if strings.Contains(message, fmt.Sprintf("invariant %s%d ", marker, i+1)) {
			return state.Name
		}
	}
	return ""
}
