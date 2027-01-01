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
	// Nil is any other comparison with nil. It is counted too.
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

// Code is a part of the source.
type Code struct{ Spans []Span }

// Span is a stretch of a file, by offset.
type Span struct {
	File       string
	Start, End int
	// Callee is set for the body of a function, which other code may call too.
	Callee bool
}

func (s Span) holds(at token.Position) bool {
	return s.Start <= at.Offset && at.Offset < s.End && s.File == at.Filename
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
	return m.Start() + fmt.Sprintf("%[1]s == PrintT(<<\"%[1]s\", {i \\in %[2]s : ~TLCGet(i)}>>)%[3]s\n", name, m.registers(), m.asks()),
		"POSTCONDITION " + name + "\n"
}

// Start returns the line that a module with marked instructions needs, also one
// that asks for no answer: a mark reads its register before it sets it.
func (m *Marks) Start() string {
	if m.Len() == 0 {
		return ""
	}
	return "ASSUME \\A i \\in " + m.registers() + " : TLCSet(i, FALSE)\n"
}

func (m *Marks) registers() string { return fmt.Sprintf("(%d..%d)", first, m.last()) }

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
func (f *finding) lost() *Code {
	switch {
	case !f.evaluated:
		return &f.behind.Any
	case f.yes:
		return &f.behind.False
	}
	return &f.behind.True
}

// counted reports a finding that is only counted.
func (f *finding) counted() bool {
	switch f.Kind {
	case ErrNotNil:
		return !f.yes
	case ErrIsNil:
		return !f.evaluated || f.yes
	}
	return f.Kind == Nil || f.Kind == ConstantCase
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
		causes = append(causes, rule.untested(unset, known)...)
	}
	r.Rules = untestedBy(causes)
	// A function that ran has a finding of its own for what it did not do.
	asked := map[Span]bool{}
	ran := func(s Span) bool {
		yes, known := asked[s]
		if !known {
			for i := range m.all {
				k := &m.all[i]
				if !k.rule && k.Kind != Callee && (!unset[first+2*i] || !unset[first+2*i+1]) && s.holds(k.Pos) {
					yes = true
					break
				}
			}
			asked[s] = yes
		}
		return yes
	}
	explains := func(g, f *finding) bool {
		for _, s := range g.lost().Spans {
			if s.holds(f.Pos) && g.Condition != f.Condition && !(s.Callee && ran(s)) {
				return true
			}
		}
		return false
	}
	explained := func(by []finding, f finding) bool {
		for i := range by {
			if explains(&by[i], &f) {
				return true
			}
		}
		return false
	}
	var listed, counted, unpicked, never []finding
	all := m.findings(unset)
	for _, f := range all {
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
	went := len(listed)
	for i, f := range never {
		// Of two that explain each other, as in a recursion, the first stays.
		byNever := func(counted bool) bool {
			for j := range never {
				if g := &never[j]; g.counted() == counted && explains(g, &f) && (j <= i || !explains(&f, g)) {
					return true
				}
			}
			return false
		}
		switch {
		case explained(listed[:went], f):
		case explained(counted, f) || byNever(true):
			r.Behind++
		case explained(unpicked, f):
			r.Uncalled++
		case byNever(false):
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
	// One that is never true comes first: it often stands in front of a return
	// for a case that nobody tried, where one that is never false is the way the
	// code goes on.
	slices.SortStableFunc(listed, func(a, b finding) int {
		return cmp.Or(btoi(b.evaluated)-btoi(a.evaluated), btoi(a.yes)-btoi(b.yes))
	})
	shown := map[Condition]bool{}
	for _, f := range listed {
		r.Conditions = append(r.Conditions, f.String())
		shown[f.Condition] = true
	}
	for _, f := range all {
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
	// Rules has the causes that kept conditions of rules from their test.
	Rules []Untested
	// Conditions has a line for each condition of the code that did not go
	// both ways, never true before never false.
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
	// Defect says how a check stopped that ran again without the log, and then
	// did not stop that way.
	Defect string
}

// Most is how many places Text gives for the rules, and conditions for the code,
// unless it is asked for all.
const Most = 10

// Text is what a test logs, or "" where there is nothing to say. more says
// how to see the lines that were cut, and is "" to cut none.
func (r Report) Text(more string) string {
	if r.Defect != "" {
		return "go2tla: this check stopped with the log of what the search did not see, and ran again without it. Please report how it stopped: " + r.Defect
	}
	if r.Unread {
		return "go2tla: the rules hold, but the checker's answer about which conditions went only one way is missing or cannot be read"
	}
	var rules []string
	places, conditions := 0, r.Conditions
	for _, u := range r.Rules {
		show := u.Places
		if more != "" {
			show = show[:min(len(show), max(Most-places, 0))]
		}
		if places += len(u.Places); len(show) > 0 {
			rules = append(rules, u.Cause)
		}
		for _, p := range show {
			rules = append(rules, "  "+p)
		}
	}
	if more != "" {
		conditions = conditions[:min(len(conditions), Most)]
	}
	left, hint := r.left(), " ("+more+")"
	if more == "" {
		left, hint = "", ""
	}
	section := func(heading string, shown []string, cut int, rest string) string {
		lines := slices.Clone(shown)
		if more != "" && cut > 0 {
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
		section("these parts of them read the same values in every state, or were never reached", rules, places-Most, ""),
		section("these conditions only ever went one way", conditions, len(r.Conditions)-len(conditions), left),
	}
	if more == "" {
		sections = append(sections, section("these went one way too, and the short list leaves them out", r.Rest, 0, ""),
			section("these are in functions no caller came to", r.Apart, 0, ""))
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
