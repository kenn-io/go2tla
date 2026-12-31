// Package oneway finds the conditions a search of a model saw go only one
// way. A check that passes says nothing about the code behind the other.
//
// Each condition the generated module branches on writes a register of the
// checker for the way it goes. Registers are not part of a state, so the
// condition keeps its value and the search its states. When the search ends
// the module prints the registers nothing wrote.
package oneway

import (
	"cmp"
	"fmt"
	"go/token"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Kind says how the report treats a condition.
type Kind int

const (
	// Plain is listed whichever way it never went.
	Plain Kind = iota
	// ErrNotNil is err != nil, and ErrIsNil is err == nil. One that never saw
	// an error is counted and not listed. A check often leaves failures out on
	// purpose, and most lines would then say so.
	ErrNotNil
	ErrIsNil
	// ConstantCase is a case of a switch that is a constant. A switch names
	// every value there is, and a check rarely comes to all of them, so a case
	// never taken is counted and not listed.
	ConstantCase
)

// Condition is a condition as the Go source has it.
type Condition struct {
	Pos  token.Position
	Text string
	Kind Kind
}

// Marks holds the conditions of one generated module, in the order of their
// registers. A nil Marks marks nothing.
type Marks struct{ all []mark }

type mark struct {
	Condition
	setup bool
}

const (
	// first keeps clear of registers a contract may use for itself.
	first = 730_001
	name  = "GoOneWay"
)

// Of returns cond, a TLA+ condition, so that it also records which way it
// goes. TLCSet is TRUE and writes a register. setup is set for the code that
// builds the first state.
func (m *Marks) Of(c Condition, setup bool, cond string) string {
	if m == nil {
		return cond
	}
	n := first + 2*len(m.all)
	m.all = append(m.all, mark{c, setup})
	return fmt.Sprintf("(IF %s THEN TLCSet(%d, TRUE) ELSE ~TLCSet(%d, TRUE))", cond, n, n+1)
}

// Len counts the marks, and Cut drops all but the first n: the code they were
// in is not in the module after all.
func (m *Marks) Len() int {
	if m == nil {
		return 0
	}
	return len(m.all)
}

func (m *Marks) Cut(n int) {
	if m != nil {
		m.all = m.all[:n]
	}
}

// Module returns the lines the generated module and its config need.
func (m *Marks) Module() (module, config string) {
	if m.Len() == 0 {
		return "", ""
	}
	registers := fmt.Sprintf("(%d..%d)", first, m.last())
	return fmt.Sprintf("ASSUME \\A i \\in %[2]s : TLCSet(i, FALSE)\n%[1]s == PrintT(<<\"%[1]s\", {i \\in %[2]s : ~TLCGet(i)}>>)\n", name, registers),
		"POSTCONDITION " + name + "\n"
}

func (m *Marks) last() int { return first + 2*len(m.all) - 1 }

// The checker breaks a long set over several lines, and prints a set that is
// all of its range as first..last.
var answer = regexp.MustCompile(`<<\s*"` + name + `",\s*(?:\{([\d,\s]*)\}|(\d+)\s*\.\.\s*(\d+))\s*>>`)

// Read finds, in what the checker printed for a search that ended, the
// conditions that never went one of their ways.
func (m *Marks) Read(out []byte) Report {
	if m.Len() == 0 {
		return Report{}
	}
	unset, ok := m.unset(out)
	if !ok {
		return Report{Unread: true}
	}
	return m.report(unset)
}

// unset reads the registers nothing wrote, and reports whether the answer is
// one the module can have printed.
func (m *Marks) unset(out []byte) (map[int]bool, bool) {
	found := answer.FindAllSubmatch(out, -1)
	if len(found) != 1 {
		return nil, false
	}
	set, from, to := string(found[0][1]), string(found[0][2]), string(found[0][3])
	unset := map[int]bool{}
	if from != "" {
		if from != strconv.Itoa(first) || to != strconv.Itoa(m.last()) {
			return nil, false
		}
		for n := first; n <= m.last(); n++ {
			unset[n] = true
		}
		return unset, true
	}
	if strings.TrimSpace(set) == "" {
		return unset, true
	}
	for text := range strings.SplitSeq(set, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(text))
		if err != nil || n < first || n > m.last() {
			return nil, false
		}
		unset[n] = true
	}
	return unset, true
}

// report puts the marks of one condition together. Several callers may run
// it, and one caller may from several calls, and what it did for any of them
// counts. A condition only Setup runs is left out: Setup runs once, so each
// goes one way.
func (m *Marks) report(unset map[int]bool) Report {
	type ways struct{ yes, no, called bool }
	seen := map[Condition]*ways{}
	var order []Condition
	for i, c := range m.all {
		w := seen[c.Condition]
		if w == nil {
			w = &ways{}
			seen[c.Condition] = w
			order = append(order, c.Condition)
		}
		w.yes = w.yes || !unset[first+2*i]
		w.no = w.no || !unset[first+2*i+1]
		w.called = w.called || !c.setup
	}
	slices.SortStableFunc(order, func(a, b Condition) int {
		return cmp.Or(strings.Compare(a.Pos.Filename, b.Pos.Filename), a.Pos.Offset-b.Pos.Offset)
	})
	var r Report
	for _, c := range order {
		w := seen[c]
		switch {
		case !w.called || w.yes && w.no:
		case c.Kind == ErrNotNil && !w.yes, c.Kind == ErrIsNil && !w.no:
			r.Errors++
		case c.Kind == ConstantCase:
			r.Cases++
		case !w.yes && !w.no:
			r.Never = append(r.Never, c.Pos.String())
		case !w.yes:
			r.OneWay = append(r.OneWay, fmt.Sprintf("%s  %s  is never true", c.Pos, c.Text))
		default:
			r.OneWay = append(r.OneWay, fmt.Sprintf("%s  %s  is never false", c.Pos, c.Text))
		}
	}
	return r
}

// Report is what a passing check did not see.
type Report struct {
	// OneWay names each condition that was evaluated and always went the same
	// way, in source order.
	OneWay []string
	// Never holds the positions of the conditions no caller came to. An
	// earlier condition, or a wait, kept the callers away, so their text would
	// add little.
	Never []string
	// Errors and Cases count the conditions left out of both.
	Errors, Cases int
	// Unread is set where the checker's answer is missing or cannot be read.
	Unread bool
}

// String is what a test logs, or "" where every condition went both ways.
func (r Report) String() string {
	if r.Unread {
		return "go2tla: the check passed, but the checker's answer about which conditions went only one way is missing or cannot be read"
	}
	lines := slices.Clone(r.OneWay)
	if len(r.Never) > 0 {
		lines = append(lines, "never evaluated: "+strings.Join(r.Never, ", "))
	}
	var left []string
	if r.Errors > 0 {
		left = append(left, count(r.Errors, "comparison")+" of an error with nil that never saw an error")
	}
	if r.Cases > 0 {
		left = append(left, count(r.Cases, "constant case")+" of a switch")
	}
	if len(left) > 0 {
		lines = append(lines, "not listed: "+strings.Join(left, ", "))
	}
	if len(lines) == 0 {
		return ""
	}
	return "go2tla: the check passed, and these conditions only ever went one way:\n  " + strings.Join(lines, "\n  ")
}

func count(n int, noun string) string {
	if n != 1 {
		noun += "s"
	}
	return strconv.Itoa(n) + " " + noun
}
