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
	// count is set for a number the rule sets an upper bound.
	count *Count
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
// watch, and for a count and a statement that changes such a field, whether
// the statement changed that very number.
type facts struct {
	first   map[int]string
	changed map[[2]int]bool
}

// Watch adds a value of the rule and returns its number.
func (r *Rule) Watch(c Condition, fields []any, way string, count *Count) int {
	r.watches = append(r.watches, watch{mark: r.marks.next(mark{Condition: c, rule: true}), Condition: c, fields: fields, way: way, count: count})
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

// cause is why a rule was not put to the test. Rules with one cause share a
// line.
type cause struct {
	key, text string
	rules     []string
}

// still gives the cause of a rule that was not put to the test because what it
// reads stayed as it was in the first state, or false.
//
// A value that stayed is not enough. A test often sets a flag where it finds
// something wrong, and a check that passes never sees it set. So the code has
// to show that the value could not tell the rule anything:
//
//   - The code changes a count, and the rule never reads another value than in
//     the first state, because the count is restored in the same step. That
//     says enough of one count alone. A rule that reads a count only later, as
//     once a caller is done, may well see what the change left.
//   - No caller has code that sets the value. This says enough only where it
//     is so for all the rule reads, or the rest are such counts.
func (r *Rule) still(unset map[int]bool, known facts) (cause, bool) {
	stayed := func(w watch) bool { return !unset[w.mark] && unset[w.mark+1] }
	var counts, others []watch
	var at []string
	all := !r.unwatched
	for _, w := range r.watches {
		if unset[w.mark] {
			continue // the rule never came to it
		}
		if !stayed(w) {
			all = false
			continue
		}
		changed := false
		if w.count != nil && r.above0(w, unset, known) {
			for i, k := range r.marks.all {
				if known.changed[[2]int{w.mark, first + 2*i}] {
					changed = true
					if where := k.Pos.String(); !slices.Contains(at, where) {
						at = append(at, where)
					}
				}
			}
		}
		switch {
		case changed:
			counts = append(counts, w)
		case slices.ContainsFunc(w.fields, func(f any) bool { return r.marks.written[f] }):
			all = false
		default:
			others = append(others, w)
		}
	}
	if len(counts) > 0 {
		return cause{key: key("count", counts, known), text: say(counts, known) + ", though the code changes " + them(counts) + " at  " + strings.Join(at[:min(len(at), 3)], ", ")}, true
	}
	if all && len(others) > 0 {
		return cause{key: key("other", others, known), text: say(others, known) + ", and no caller sets " + them(others)}, true
	}
	return cause{}, false
}

// above0 reports a number that may be above 0 for all the rule says. A rule
// that allows no more than 0 is about the number not being seen, so it says
// something where the number stays 0. A limit that changes is no constant 0.
func (r *Rule) above0(w watch, unset map[int]bool, known facts) bool {
	for _, b := range w.count.Bounds {
		value, sure := b.Text, b.Constant
		for _, o := range r.watches {
			if !sure && o.Text == b.Text {
				if !unset[o.mark+1] {
					return true
				}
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
	if values := slices.DeleteFunc(slices.Clone(all), watch.pointer); len(values) > 0 {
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
func key(kind string, all []watch, known facts) string {
	var fields []string
	for _, w := range all {
		fields = append(fields, w.way+" "+known.first[w.mark])
	}
	slices.Sort(fields)
	return kind + strings.Join(slices.Compact(fields), " ")
}

func say(all []watch, known facts) string {
	all = shown(all)
	parts := make([]string, len(all))
	for i, w := range all {
		parts[i] = w.Text + "  is " + cmp.Or(known.first[w.mark], "the same")
	}
	return strings.Join(parts, ", ") + " wherever a rule reads " + them(all)
}

// answers of the watches: their number and the value of the first state. A
// text the checker breaks over lines is not read, and the report then says
// only that the value is the same.
var valueAnswer = regexp.MustCompile(`(?m)^<<"` + name + `Value", (\d+), (-?\d+|TRUE|FALSE|"[^"\\]*")>>\s*$`)

var changeAnswer = regexp.MustCompile(`(?m)^<<"` + name + `Change", (\d+), (\d+), TRUE>>\s*$`)

func readFacts(out []byte) facts {
	found, changed := map[int]string{}, map[[2]int]bool{}
	for _, m := range changeAnswer.FindAllSubmatch(out, -1) {
		w, err := strconv.Atoi(string(m[1]))
		c, err2 := strconv.Atoi(string(m[2]))
		if err == nil && err2 == nil {
			changed[[2]int{w, c}] = true
		}
	}
	for _, m := range valueAnswer.FindAllSubmatch(out, -1) {
		n, err := strconv.Atoi(string(m[1]))
		if err != nil {
			continue
		}
		switch value := string(m[2]); value {
		case "TRUE", "FALSE":
			found[n] = strings.ToLower(value)
		default:
			found[n] = value
		}
	}
	return facts{found, changed}
}

// asks gives what the module prints for the watches when the search ends.
func (m *Marks) asks() string {
	var b strings.Builder
	for _, r := range m.rules {
		for _, w := range r.watches {
			if !w.pointer() {
				fmt.Fprintf(&b, " /\\ (TLCGet(%[1]d) => PrintT(<<\"%[2]sValue\", %[1]d, TLCGet(%[3]d)>>))", w.mark, name, w.mark-first+values)
			}
			if w.count == nil {
				continue
			}
			for i, k := range m.all {
				if k.field == nil || k.field != w.fields[len(w.fields)-1] {
					continue
				}
				c := first + 2*i
				same := fmt.Sprintf("(TLCGet(%d) \\cap TLCGet(%d) # {})", w.mark-first+spots, c-first+values)
				fmt.Fprintf(&b, " /\\ (TLCGet(%[1]d) /\\ TLCGet(%[2]d) => PrintT(<<\"%[3]sChange\", %[1]d, %[2]d, %[4]s /\\ TLCGet(%[5]d)>>))", w.mark, c, name, same, w.mark-first+starts)
			}
		}
	}
	return b.String()
}

// pointer reports a pointer, which the model names by an identity of its own.
func (w watch) pointer() bool { return w.Kind == Nil }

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
		out = append(out, by[k].text+":  "+strings.Join(by[k].rules, ", "))
	}
	return out
}
