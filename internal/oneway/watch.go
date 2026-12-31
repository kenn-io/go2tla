package oneway

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// watch follows one value a rule reads through every state, also through
// those in which the rule does not come to it: in !Done("a") || ok the rule
// reads ok only where it is true. Its mark is set the first way in the first
// state, and the second way in a state where the value is another one.
type watch struct {
	mark int
	Condition
	// fields are the fields it is read from. The last is its own.
	fields []any
	// count is set for a number the rule sets a bound above 0.
	count bool
}

// Watch adds a value of the rule, which value gives in the model, and returns
// a condition that is always true and follows it.
func (r *Rule) Watch(c Condition, fields []any, count bool, value string) string {
	n := r.marks.next(mark{Condition: c, rule: true})
	r.watches = append(r.watches, watch{mark: n, Condition: c, fields: fields, count: count})
	return fmt.Sprintf("(TLCGet(%[2]d) \\/ (IF TLCGet(%[1]d) THEN (%[4]s = TLCGet(%[3]d) \\/ TLCSet(%[2]d, TRUE)) ELSE (TLCSet(%[1]d, TRUE) /\\ TLCSet(%[3]d, %[4]s))))",
		n, n+1, n-first+values, value)
}

// Unwatched notes that the rule reads something no watch follows. Whether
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
// model evaluates it, that the statement at c adds to field or takes from it.
func (m *Marks) Change(c Condition, field any) string {
	return fmt.Sprintf("~TLCSet(%d, TRUE)", m.next(mark{Condition: c, rule: true, field: field}))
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
//   - The code changes a count, and no state shows it, because it is restored
//     in the same step. That says enough of one count alone.
//   - No caller has code that sets the value. This says enough only where it
//     is so for all the rule reads, or the rest are such counts.
func (r *Rule) still(unset map[int]bool, values map[int]string) (cause, bool) {
	stayed := func(w watch) bool { return !unset[w.mark] && unset[w.mark+1] }
	var counts, others []watch
	var at []string
	all := !r.unwatched
	for _, w := range r.watches {
		if unset[w.mark] {
			continue // behind a pointer that is nil, which has a watch
		}
		if !stayed(w) {
			all = false
			continue
		}
		changed := false
		if w.count {
			for i, k := range r.marks.all {
				if k.field != nil && k.field == w.fields[len(w.fields)-1] && !unset[first+2*i] {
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
		text := say(counts, values)
		return cause{key: key("count", counts), text: text + ", though the code changes " + them(counts) + " at  " + strings.Join(at[:min(len(at), 3)], ", ")}, true
	}
	if all && len(others) > 0 {
		return cause{key: key("other", others), text: say(others, values) + ", and no caller sets " + them(others)}, true
	}
	return cause{}, false
}

func them(all []watch) string {
	if len(all) == 1 {
		return "it"
	}
	return "them"
}

// key is the same for two rules that read the same fields, whatever they call
// what they read them from.
func key(kind string, all []watch) string {
	var fields []string
	for _, w := range all {
		fields = append(fields, fmt.Sprintf("%p", w.fields[len(w.fields)-1]))
	}
	slices.Sort(fields)
	return kind + strings.Join(slices.Compact(fields), " ")
}

func say(all []watch, values map[int]string) string {
	// The pointers on the way to a value say nothing beside it.
	if values := slices.DeleteFunc(slices.Clone(all), watch.pointer); len(values) > 0 {
		all = values
	}
	parts := make([]string, len(all))
	for i, w := range all {
		parts[i] = w.Text + "  is " + cmp.Or(values[w.mark], "the same")
	}
	return strings.Join(parts, ", ") + " in every state"
}

// answers of the watches: their number and the value of the first state. A
// text the checker breaks over lines is not read, and the report then says
// only that the value is the same.
var valueAnswer = regexp.MustCompile(`(?m)^<<"` + name + `Value", (\d+), (-?\d+|TRUE|FALSE|"[^"\\]*")>>\s*$`)

func readValues(out []byte) map[int]string {
	found := map[int]string{}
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
	return found
}

// watched gives the registers of all watches.
func (m *Marks) watched() []string {
	var all []string
	for _, r := range m.rules {
		for _, w := range r.watches {
			if !w.pointer() {
				all = append(all, strconv.Itoa(w.mark))
			}
		}
	}
	return all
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
