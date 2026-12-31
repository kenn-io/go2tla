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
	// Nil is any other comparison with nil. It is counted too, unless the code
	// it kept the search from sets a field a rule reads.
	Nil
	// ConstantCase is a case of a switch that is a constant. A switch names
	// every value there is, and a check rarely comes to all of them, so a case
	// never taken is counted and not listed.
	ConstantCase
	// Callee is the choice of a function for a call through an interface or a
	// function value. The model has a choice for every function of the package
	// that fits. One no state makes is not listed, and the conditions in it are
	// counted.
	Callee
)

// Condition is a condition as the Go source has it.
type Condition struct {
	Pos  token.Position
	Text string
	Kind Kind
}

// Marks holds the conditions of one generated module, in the order of their
// registers. A nil Marks marks nothing.
type Marks struct {
	all   []mark
	rules []*Rule
	// entered holds the functions the code calls by name, or starts in.
	entered map[token.Position]bool
	// written holds the fields code of the callers sets.
	written map[any]bool
}

// Entered notes a function that runs without being chosen, by its position.
func (m *Marks) Entered(at token.Position) {
	if m == nil {
		return
	}
	if m.entered == nil {
		m.entered = map[token.Position]bool{}
	}
	m.entered[at] = true
}

type mark struct {
	Condition
	setup, rule bool
	behind      Behind
	// field is set for a statement that adds to a field or takes from it.
	field any
}

// Behind is the code that runs only through a condition: where it is true,
// where it is false, and where it is evaluated at all.
type Behind struct{ True, False, Any Code }

// Code is a part of the source and the most it does to the shared state.
type Code struct {
	Spans  []Span
	Effect Effect
}

// Effect orders what a reader wants to know first.
type Effect int

const (
	// NoWrite sets nothing the callers share, as far as the source tells.
	NoWrite Effect = iota
	SharedWrite
	// RuleWrite sets a field a rule reads.
	RuleWrite
)

// Span is a stretch of a file, by offset.
type Span struct {
	File       string
	Start, End int
	// Callee is set for the body of a function, which other code may call too.
	Callee bool
}

func (s Span) holds(at token.Position) bool {
	return s.File == at.Filename && s.Start <= at.Offset && at.Offset < s.End
}

const (
	// The registers are numbers of their own for a contract that uses some, and
	// each kind has room for more than a model can have. first starts those of
	// the marks.
	first = 400_000_001
	// values starts the registers that keep the first value of each watch, and
	// the spots each statement wrote. spots starts those that keep the spots of
	// a watched count, and starts those that keep whether it was first read in
	// the first state.
	values = 500_000_001
	spots  = 600_000_001
	starts = 700_000_001
	name   = "GoOneWay"
)

// Of returns cond, a TLA+ condition, so that it also records which way it
// goes. TLCSet is TRUE and writes a register. setup is set for the code that
// builds the first state.
func (m *Marks) Of(c Condition, behind Behind, setup bool, cond string) string {
	if m == nil {
		return cond
	}
	return record(m.next(mark{Condition: c, behind: behind, setup: setup}), cond)
}

// next adds a mark and returns its first register.
func (m *Marks) next(k mark) int {
	m.all = append(m.all, k)
	return first + 2*len(m.all) - 2
}

func record(n int, cond string) string {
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
	return fmt.Sprintf("ASSUME \\A i \\in %[2]s : TLCSet(i, FALSE)\n%[1]s == PrintT(<<\"%[1]s\", {i \\in %[2]s : ~TLCGet(i)}>>)%[3]s\n", name, registers, m.asks()),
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
	known := m.facts(out, unset)
	if known.missing {
		return Report{Unread: true}
	}
	return m.report(unset, known)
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

// finding is a condition a caller runs that did not go both ways.
type finding struct {
	Condition
	behind    Behind
	evaluated bool
	yes       bool // the way it went, where it was evaluated
}

// lost is the code the finding kept the search from.
func (f finding) lost() Code {
	switch {
	case !f.evaluated:
		return f.behind.Any
	case f.yes:
		return f.behind.False
	}
	return f.behind.True
}

// effect is the most the finding says about what the callers share. A write
// that would not run if the condition went the other way counts as much as one
// that does not run now: if s.left == 0 { return } keeps the write after it.
func (f finding) effect() Effect {
	return max(f.behind.True.Effect, f.behind.False.Effect)
}

// counted reports a finding that is only counted.
func (f finding) counted() bool {
	switch f.Kind {
	case ErrNotNil:
		return !f.yes
	case ErrIsNil:
		return !f.evaluated || f.yes
	case Nil:
		return f.lost().Effect < RuleWrite
	}
	return f.Kind == ConstantCase
}

func (f finding) String() string {
	way := "evaluated"
	if f.evaluated {
		way = "true"
		if f.yes {
			way = "false"
		}
	}
	return fmt.Sprintf("%s  %s  is never %s", f.Pos, f.Text, way)
}

// findings puts the marks of one condition together, in source order. Several
// callers may run it, and one caller may from several calls, and what it did
// for any of them counts. A condition only Setup runs is left out: Setup runs
// once, so each goes one way.
func (m *Marks) findings(unset map[int]bool) []finding {
	type ways struct {
		yes, no, called bool
		behind          Behind
	}
	seen := map[Condition]*ways{}
	var order []Condition
	for i, c := range m.all {
		if c.rule {
			continue
		}
		w := seen[c.Condition]
		if w == nil {
			w = &ways{behind: c.behind}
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
	var found []finding
	for _, c := range order {
		if w := seen[c]; w.called && !(w.yes && w.no) {
			found = append(found, finding{c, w.behind, w.yes || w.no, w.yes})
		}
	}
	return found
}

// report sorts the findings into those to list and those to count. A condition
// that was never evaluated is not listed where another finding explains it: it
// is in code that one kept the search from.
func (m *Marks) report(unset map[int]bool, known facts) Report {
	var r Report
	var causes []cause
	for _, rule := range m.rules {
		c, ok := rule.still(unset, known)
		if !ok {
			c, ok = rule.untested(unset, known)
		}
		if !ok {
			continue
		}
		causes = append(causes, c)
	}
	r.Rules = lines(causes)
	// A function that ran has a finding of its own for what it did not do.
	ran := func(s Span) bool {
		for i, k := range m.all {
			if !k.rule && k.Kind != Callee && (!unset[first+2*i] || !unset[first+2*i+1]) && s.holds(k.Pos) {
				return true
			}
		}
		return false
	}
	explains := func(g, f finding) bool {
		return g.Condition != f.Condition && slices.ContainsFunc(g.lost().Spans, func(s Span) bool { return s.holds(f.Pos) && !(s.Callee && ran(s)) })
	}
	explained := func(by []finding, f finding) bool {
		return slices.ContainsFunc(by, func(g finding) bool { return explains(g, f) })
	}
	var listed, counted, unpicked, never []finding
	for _, f := range m.findings(unset) {
		switch {
		case f.Kind == Callee:
			if !(f.evaluated && f.yes) && !m.entered[f.Pos] {
				unpicked = append(unpicked, f)
			}
		case !f.evaluated:
			never = append(never, f)
		case f.counted():
			counted = append(counted, f)
		default:
			listed = append(listed, f)
		}
	}
	went := slices.Clone(listed)
	for i, f := range never {
		// Of two that explain each other, as in a recursion, the first stays.
		var plain, quiet []finding
		for j, g := range never {
			switch {
			case j > i && explains(f, g):
			case g.counted():
				quiet = append(quiet, g)
			default:
				plain = append(plain, g)
			}
		}
		switch {
		case explained(went, f):
		case explained(counted, f) || explained(quiet, f):
			r.Behind++
		case explained(unpicked, f):
			r.Uncalled++
		case explained(plain, f):
		case f.counted():
			counted = append(counted, f)
		default:
			listed = append(listed, f)
		}
	}
	for _, f := range counted {
		switch f.Kind {
		case ConstantCase:
			r.Cases++
		case Nil:
			r.Nils++
		default:
			r.Errors++
		}
	}
	// The same question asked again says less than another one.
	repeated, asked := map[Condition]bool{}, map[string]bool{}
	for _, f := range listed {
		repeated[f.Condition] = asked[f.Text]
		asked[f.Text] = true
	}
	// One that is never true comes first: it often stands in front of a return
	// for a case that nobody tried, where one that is never false is the way the
	// code goes on.
	slices.SortStableFunc(listed, func(a, b finding) int {
		return cmp.Or(int(b.effect())-int(a.effect()), cmp.Compare(btoi(repeated[a.Condition]), btoi(repeated[b.Condition])),
			cmp.Compare(btoi(b.evaluated), btoi(a.evaluated)), cmp.Compare(btoi(a.yes), btoi(b.yes)))
	})
	shown := map[Condition]bool{}
	for _, f := range listed {
		r.Conditions = append(r.Conditions, f.String())
		shown[f.Condition] = true
	}
	for _, f := range m.findings(unset) {
		switch {
		case f.Kind == Callee || shown[f.Condition]:
		case !f.evaluated && explained(unpicked, f):
			r.Apart = append(r.Apart, f.String())
		default:
			r.Rest = append(r.Rest, f.String())
		}
	}
	return r
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// Report is what a search in which the rules hold did not see.
type Report struct {
	// Rules has a line for each cause that kept rules from their test.
	Rules []string
	// Conditions has a line for each condition of the code that did not go
	// both ways, the most useful first: before all others the ones that kept
	// the search from code that sets what a rule reads, then from other writes
	// of shared state.
	Conditions []string
	// Rest has a line, in source order, for each condition that is not in
	// Conditions: the ones that are counted, and the ones another line explains.
	// Apart has those in functions no caller came to.
	Rest, Apart []string
	// Errors, Nils and Cases count the conditions left out by their kind, and
	// Behind those never evaluated because of one of them. Uncalled counts the
	// conditions in functions no state chose for a call.
	Errors, Nils, Cases, Behind, Uncalled int
	// Unread is set where the checker's answer is missing or cannot be read.
	Unread bool
}

// Most is how many lines Text gives for the rules, and for the conditions,
// unless it is asked for all.
const Most = 10

// Text is what a test logs, or "" where there is nothing to say. more says
// how to see the lines that were cut, and is "" to cut none.
func (r Report) Text(more string) string {
	if r.Unread {
		return "go2tla: the rules hold, but the checker's answer about which conditions went only one way is missing or cannot be read"
	}
	rules, conditions := r.Rules, r.Conditions
	if more != "" {
		rules = rules[:min(len(rules), Most)]
		conditions = conditions[:min(len(conditions), Most)]
	}
	left, hint := r.left(), " ("+more+")"
	if more == "" {
		left, hint = "", ""
	}
	section := func(heading string, shown, all []string, rest string) string {
		lines := slices.Clone(shown)
		if cut := len(all) - len(shown); cut > 0 {
			lines = append(lines, fmt.Sprintf("and %d more: %s", cut, more))
		}
		if rest != "" {
			lines = append(lines, "not listed"+hint+": "+rest)
		}
		if len(lines) == 0 {
			return ""
		}
		return "go2tla: the rules hold, but " + heading + ":\n  " + strings.Join(lines, "\n  ")
	}
	sections := []string{
		section("these were not put to the test in any state", rules, r.Rules, ""),
		section("these conditions only ever went one way", conditions, r.Conditions, left),
	}
	if more == "" {
		sections = append(sections, section("these went one way too, and the short list leaves them out", r.Rest, r.Rest, ""),
			section("these are in functions no caller came to", r.Apart, r.Apart, ""))
	}
	return strings.Join(slices.DeleteFunc(sections, func(s string) bool { return s == "" }), "\n")
}

func (r Report) left() string {
	var left []string
	add := func(n int, one, many string) {
		if n == 1 {
			left = append(left, "1 "+one)
		} else if n > 1 {
			left = append(left, strconv.Itoa(n)+" "+many)
		}
	}
	add(r.Errors, "comparison of an error with nil that never saw an error", "comparisons of an error with nil that never saw an error")
	add(r.Nils, "other comparison with nil", "other comparisons with nil")
	add(r.Cases, "constant case of a switch", "constant cases of a switch")
	add(r.Behind, "condition in the code behind these", "conditions in the code behind these")
	add(r.Uncalled, "condition in a function no caller came to", "conditions in functions no caller came to")
	return strings.Join(left, ", ")
}
