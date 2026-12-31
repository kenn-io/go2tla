package oneway

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// watch records one value a rule reads, where the rule reads it. Its mark is
// set the first way by the first read, and the second way by a read of another
// value. What the value was in a state where the rule did not come to it is
// not known.
type watch struct {
	mark int
	Condition
	// fields are the fields it is read from. The last is its own.
	fields []any
	// way tells it from any other value: the same for two rules that read one
	// value, whatever they call what they read it from.
	way string
	Value
	// count is set for a number the rule sets an upper bound.
	count *Count
}

// Value says what a value is, for what the log may say of it.
type Value struct {
	// Pointer and Hidden are set for values the log does not show. The model
	// names a pointer by an identity of its own, and a text may hold anything,
	// also what looks like an answer of the checker.
	Pointer, Hidden bool
	// Alias is set where code may write the value without naming its field, as
	// an entry of a map through a copy of the map.
	Alias bool
}

// Count is a number with an upper bound in the rule.
type Count struct {
	// Spot names, in the model, the object the number is in and the way to it
	// there. In a loop it is another one for each object.
	Spot   string
	Bounds []Bound
}

// Bound is what the rule compares a number with: a constant, whose value is
// then in Text, or a value it reads. Strict is set for n < bound.
type Bound struct {
	Text             string
	Constant, Strict bool
}

// facts is what the checker said beside the registers: the first value of each
// watch that the log may show, and for a count and a statement that adds to
// such a field, whether the statement wrote that very number. missing is set
// where the checker left one out.
type facts struct {
	first   map[int]string
	changed map[[2]int]bool
	missing bool
}

// Watch adds a value of the rule and returns its number.
func (r *Rule) Watch(c Condition, fields []any, way string, v Value, count *Count) int {
	r.watches = append(r.watches, watch{mark: r.marks.next(mark{Condition: c, rule: true}), Condition: c, fields: fields, way: way, Value: v, count: count})
	return len(r.watches) - 1
}

// Read returns a condition that is always true and records value, a name in
// the model for what the rule just read.
func (r *Rule) Read(w int, value string) string {
	n, count := r.watches[w].mark, r.watches[w].count
	begin := fmt.Sprintf("TLCSet(%d, TRUE) /\\ TLCSet(%d, %s)", n, n-first+values, value)
	again := fmt.Sprintf("(%s = TLCGet(%d) \\/ TLCSet(%d, TRUE))", value, n-first+values, n+1)
	if count != nil {
		at := n - first + spots
		begin += fmt.Sprintf(" /\\ TLCSet(%d, {%s}) /\\ TLCSet(%d, TLCGet(\"level\") = 1)", at, count.Spot, n-first+starts)
		again = fmt.Sprintf("(%[2]s \\in TLCGet(%[1]d) \\/ TLCSet(%[1]d, TLCGet(%[1]d) \\cup {%[2]s})) /\\ ", at, count.Spot) + again
	}
	return fmt.Sprintf("(TLCGet(%d) \\/ (IF TLCGet(%d) THEN (%s) ELSE (%s)))", n+1, n, again, begin)
}

// Unwatched notes that the rule reads something no watch records. Whether
// nothing it reads ever changed is then not known.
func (r *Rule) Unwatched() { r.unwatched = true }

// Written notes that code a caller runs sets a field, whether or not a state
// comes to it.
func (m *Marks) Written(field any) {
	if m == nil {
		return
	}
	if m.written == nil {
		m.written = map[any]bool{}
	}
	m.written[field] = true
}

// Change returns a condition that is never true, and that notes, where the
// model evaluates it, that the statement at c adds to field or takes from it,
// and in which spots.
func (m *Marks) Change(c Condition, field any, spot string) string {
	n := m.next(mark{Condition: c, rule: true, field: field})
	return fmt.Sprintf("~(TLCSet(%[2]d, IF TLCGet(%[1]d) THEN TLCGet(%[2]d) \\cup {%[3]s} ELSE {%[3]s}) /\\ TLCSet(%[1]d, TRUE))", n, n-first+values, spot)
}

// cause is why a rule, or a part of one, was not put to the test. Rules with
// one cause share a line.
type cause struct {
	key string
	// text says it for one rule, and texts for several.
	text, texts string
	rules       []named
}

// named is a rule in a line of its own, and among others of its cause.
type named struct{ alone, among string }

// state is what the search showed of a value a rule reads.
type state int

const (
	unread state = iota
	// tested is a value that was another one at times, or one the code could
	// have set and did not: a test often sets a flag where it finds something
	// wrong, and a check that passes never sees it set.
	tested
	// uncounted is a count the code adds to, of which the rule never read
	// another value than in the first state.
	uncounted
	// unset is a value that stayed, and that no caller has code to set.
	unset
)

// states judges each value the rule reads, and gives the statements that add
// to the counts.
func (r *Rule) states(open map[int]bool, known facts) ([]state, []string) {
	states := make([]state, len(r.watches))
	var at []string
	for i, w := range r.watches {
		if open[w.mark] {
			continue
		}
		states[i] = tested
		if !open[w.mark+1] {
			continue
		}
		if w.count != nil && r.above0(w, known) {
			for k, m := range r.marks.all {
				if known.changed[[2]int{w.mark, first + 2*k}] {
					states[i] = uncounted
					if where := m.Pos.String(); !slices.Contains(at, where) {
						at = append(at, where)
					}
				}
			}
		}
		written := w.Alias || slices.ContainsFunc(w.fields, func(f any) bool { return r.marks.written[f] })
		if states[i] == tested && !written {
			states[i] = unset
		}
	}
	return states, at
}

// tried reports a condition at which the rule can fail and that the search put
// to the test: it was read, and not only with values that could not tell the
// rule anything.
func (r *Rule) tried(p part, open map[int]bool, states []state) bool {
	if !p.fails || open[p.register] && open[p.register+1] {
		return false
	}
	if len(p.reads) == 0 {
		return true
	}
	return slices.ContainsFunc(p.reads, func(w int) bool { return w < 0 || states[w] == tested })
}

// whole reports that the search tried no way in which the rule can fail. known
// holds parts that are certain not to have been read.
func (r *Rule) whole(open map[int]bool, states []state, unread []int) bool {
	for n, p := range r.parts {
		if r.tried(p, open, states) || p.moved && !slices.Contains(unread, n) {
			return false
		}
	}
	return true
}

// still gives the cause of a rule, or of a comparison in it, that was not put
// to the test because of the values it read, or false.
//
//   - A count the code adds to, where the rule never read another value than in
//     the first state. This is said of the comparison, and of the rule where
//     nothing else in it was tried. A rule that reads a count only later, as
//     once a caller is done, may well see what the code left.
//   - Values that stayed and that no caller has code to set, where the rule
//     reads nothing else.
func (r *Rule) still(open map[int]bool, known facts) (cause, bool) {
	states, at := r.states(open, known)
	whole := !r.unwatched && r.whole(open, states, nil)
	var counts, others []watch
	var in []string
	for _, p := range r.parts {
		if !p.fails || open[p.register] && open[p.register+1] || r.tried(p, open, states) {
			continue
		}
		named := false
		for _, w := range p.reads {
			if states[w] == uncounted {
				named = true
				if !slices.ContainsFunc(counts, func(c watch) bool { return c.mark == r.watches[w].mark }) {
					counts = append(counts, r.watches[w])
				}
			}
		}
		if named {
			in = append(in, p.Text)
		}
	}
	if whole && len(counts) == 0 {
		for i, w := range r.watches {
			if states[i] == uncounted {
				counts = append(counts, w)
			}
		}
	}
	if len(counts) > 0 {
		name := r.name
		if !whole {
			name += " in part (" + strings.Join(in, ", ") + ")"
		}
		return r.counted(counts, known, at, name), true
	}
	for i, w := range r.watches {
		switch states[i] {
		case tested:
			return cause{}, false
		case unset:
			others = append(others, w)
		}
	}
	if whole && len(others) > 0 {
		is := say(others, known)
		return cause{
			key: "other", rules: []named{{r.name, r.name + " (" + is + ")"}},
			text:  is + " wherever the rule reads " + them(others) + ", and no caller sets " + them(others),
			texts: "nothing these rules read ever changed, and no caller sets it",
		}, true
	}
	return cause{}, false
}

// counted is the cause of a rule that a count kept from its test.
func (r *Rule) counted(counts []watch, known facts, at []string, name string) cause {
	is, more := say(counts, known)+" wherever ", ""
	if len(at) > 3 {
		at, more = at[:3], fmt.Sprintf(" and %d more", len(at)-3)
	}
	because := " " + them(counts) + ", though the code writes " + them(counts) + " at  " + strings.Join(at, ", ") + more
	return cause{key: key(counts, known), rules: []named{{name, name}}, text: is + "the rule reads" + because, texts: is + "these rules read" + because}
}

// above0 reports a number that may be above 0 for all the rule says. A rule
// that allows no more than 0 is about the number not being seen, so it says
// something where the number stays 0.
func (r *Rule) above0(w watch, known facts) bool {
	for _, b := range w.count.Bounds {
		value, sure := b.Text, b.Constant
		for _, o := range r.watches {
			if !sure && o.Text == b.Text {
				value, sure = known.first[o.mark], true
			}
		}
		n, err := strconv.Atoi(value)
		if sure && err == nil && (n > 1 || n == 1 && !b.Strict) {
			return true
		}
	}
	return false
}

// shown gives the values a line names. The pointers on the way to a value say
// nothing beside it.
func shown(all []watch) []watch {
	if values := slices.DeleteFunc(slices.Clone(all), func(w watch) bool { return w.Pointer }); len(values) > 0 {
		return values
	}
	return all
}

func them(all []watch) string {
	if len(shown(all)) == 1 {
		return "it"
	}
	return "them"
}

// key is the same for two rules that read the same values.
func key(all []watch, known facts) string {
	var fields []string
	for _, w := range all {
		fields = append(fields, w.way+" "+known.first[w.mark])
	}
	slices.Sort(fields)
	return "count" + strings.Join(slices.Compact(fields), " ")
}

func say(all []watch, known facts) string {
	all = shown(all)
	parts := make([]string, len(all))
	for i, w := range all {
		parts[i] = w.Text + "  is " + cmp.Or(known.first[w.mark], "the same")
	}
	return strings.Join(parts, ", ")
}

// The answers of the watches: the value of the first read, and whether a
// statement wrote a count. Neither has a text in it, so each is one line.
var (
	valueAnswer  = regexp.MustCompile(`(?m)^<<"` + name + `Value", (\d+), (-?\d+|TRUE|FALSE)>>\s*$`)
	changeAnswer = regexp.MustCompile(`(?m)^<<"` + name + `Change", (\d+), (\d+), (TRUE|FALSE)>>\s*$`)
)

// facts reads the answers, and notes where one is missing that the registers
// say was given.
func (m *Marks) facts(out []byte, open map[int]bool) facts {
	known := facts{first: map[int]string{}, changed: map[[2]int]bool{}}
	number := func(b []byte) int { n, _ := strconv.Atoi(string(b)); return n }
	for _, a := range valueAnswer.FindAllSubmatch(out, -1) {
		known.first[number(a[1])] = strings.ToLower(string(a[2]))
	}
	for _, a := range changeAnswer.FindAllSubmatch(out, -1) {
		known.changed[[2]int{number(a[1]), number(a[2])}] = string(a[3]) == "TRUE"
	}
	m.asked(func(w watch) {
		_, given := known.first[w.mark]
		known.missing = known.missing || !given && !open[w.mark]
	}, func(w watch, c int) {
		_, given := known.changed[[2]int{w.mark, c}]
		known.missing = known.missing || !given && !open[w.mark] && !open[c]
	})
	return known
}

// asked calls value for each watch whose value the module prints, and change
// for each count and each statement that adds to its field.
func (m *Marks) asked(value func(watch), change func(w watch, c int)) {
	for _, r := range m.rules {
		for _, w := range r.watches {
			if !w.Pointer && !w.Hidden {
				value(w)
			}
			if w.count == nil {
				continue
			}
			for i, k := range m.all {
				if k.field != nil && k.field == w.fields[len(w.fields)-1] {
					change(w, first+2*i)
				}
			}
		}
	}
}

// asks gives what the module prints for the watches when the search ends.
func (m *Marks) asks() string {
	var b strings.Builder
	m.asked(func(w watch) {
		fmt.Fprintf(&b, " /\\ (TLCGet(%[1]d) => PrintT(<<\"%[2]sValue\", %[1]d, TLCGet(%[3]d)>>))", w.mark, name, w.mark-first+values)
	}, func(w watch, c int) {
		same := fmt.Sprintf("(TLCGet(%d) \\cap TLCGet(%d) # {})", w.mark-first+spots, c-first+values)
		fmt.Fprintf(&b, " /\\ (TLCGet(%[1]d) /\\ TLCGet(%[2]d) => PrintT(<<\"%[3]sChange\", %[1]d, %[2]d, %[4]s /\\ TLCGet(%[5]d)>>))", w.mark, c, name, same, w.mark-first+starts)
	})
	return b.String()
}

// lines puts the causes in the order of the rules, and the rules of one cause
// on one line.
func lines(causes []cause) []string {
	var order []string
	by := map[string]*cause{}
	for _, c := range causes {
		if known := by[c.key]; known != nil {
			known.rules = append(known.rules, c.rules...)
			continue
		}
		by[c.key] = &c
		order = append(order, c.key)
	}
	var out []string
	for _, k := range order {
		c := by[k]
		text, names := c.texts, make([]string, len(c.rules))
		for i, r := range c.rules {
			names[i] = r.among
		}
		if len(c.rules) == 1 {
			text, names[0] = c.text, c.rules[0].alone
		}
		out = append(out, text+":  "+strings.Join(names, ", "))
	}
	return out
}
