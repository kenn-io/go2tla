package oneway

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// watch records the value at one place where a rule reads one. Its mark is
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
	// counts is set for a number in an object, for which each read gives the
	// spot it is from.
	counts bool
}

// Value says what a value is, for what the log may say of it.
type Value struct {
	// Pointer and Hidden are set for values of which the log shows only whether
	// they are nil or empty. The model names a pointer by an identity of its own,
	// and a text may hold anything, also what looks like an answer of the
	// checker.
	Pointer, Hidden bool
	// Alias is set where code may write the value without naming its field, as
	// an entry of a map through a copy of the map.
	Alias bool
	// Loop is set for a value of the object of a loop, which is another one for
	// each object.
	Loop bool
}

// facts is what the checker said beside the registers: the first value of each
// watch, or whether that is nil or empty, and for a number and a statement that adds to
// such a field, whether the statement wrote that very number. missing is set
// where the checker left one out.
type facts struct {
	first   map[int]string
	changed map[[2]int]bool
	missing bool
}

// Watch adds a value of the rule and returns its number.
func (r *Rule) Watch(c Condition, fields []any, way string, v Value, counts bool) int {
	r.watches = append(r.watches, watch{mark: r.marks.next(mark{Condition: c, rule: true}), Condition: c, fields: fields, way: way, Value: v, counts: counts})
	return len(r.watches) - 1
}

// Read returns a condition that is always true and records value, a name in
// the model for what the rule just read. spot is the object a number is in and
// the way to it there, as the model writes them at this place of the rule. In a
// loop it is another one for each object.
func (r *Rule) Read(w int, value, spot string) string {
	n := r.watches[w].mark
	begin := fmt.Sprintf("TLCSet(%d, TRUE) /\\ TLCSet(%d, %s)", n, n-first+values, value)
	again := fmt.Sprintf("(%s = TLCGet(%d) \\/ TLCSet(%d, TRUE))", value, n-first+values, n+1)
	if r.watches[w].counts {
		at := n - first + spots
		begin += fmt.Sprintf(" /\\ TLCSet(%d, {%s}) /\\ TLCSet(%d, TLCGet(\"level\") = 1)", at, spot, n-first+starts)
		again = fmt.Sprintf("(%[2]s \\in TLCGet(%[1]d) \\/ TLCSet(%[1]d, TLCGet(%[1]d) \\cup {%[2]s})) /\\ ", at, spot) + again
	}
	return fmt.Sprintf("(TLCGet(%d) \\/ (IF TLCGet(%d) THEN (%s) ELSE (%s)))", n+1, n, again, begin)
}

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
	return fmt.Sprintf("~((TLCGet(%[1]d) /\\ %[3]s \\in TLCGet(%[2]d)) \\/ (TLCSet(%[2]d, IF TLCGet(%[1]d) THEN TLCGet(%[2]d) \\cup {%[3]s} ELSE {%[3]s}) /\\ TLCSet(%[1]d, TRUE)))", n, n-first+values, spot)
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
	return strings.Join(slices.Compact(fields), " ")
}

func say(all []watch, known facts) string {
	all = shown(all)
	parts := make([]string, len(all))
	for i, w := range all {
		parts[i] = w.Text + "  is " + known.first[w.mark]
		if known.first[w.mark] == "" {
			parts[i] = w.Text + "  never changes"
		}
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
		v, given := known.first[w.mark]
		known.missing = known.missing || !given && !open[w.mark]
		switch {
		case w.Pointer && given:
			known.first[w.mark] = map[string]string{"true": "nil", "false": "not nil"}[v]
		case w.Hidden && given:
			known.first[w.mark] = map[string]string{"true": `""`}[v]
		}
	}, func(w watch, c int) {
		_, given := known.changed[[2]int{w.mark, c}]
		known.missing = known.missing || !given && !open[w.mark] && !open[c]
	})
	return known
}

// asked calls value for each watch whose value the module prints, and change
// for each number and each statement that adds to its field.
func (m *Marks) asked(value func(watch), change func(w watch, c int)) {
	for _, r := range m.rules {
		for _, w := range r.watches {
			value(w)
			if !w.counts {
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
		value := fmt.Sprintf("TLCGet(%d)", w.mark-first+values)
		if w.Pointer || w.Hidden {
			value = "(" + value + " = \"\")"
		}
		fmt.Fprintf(&b, " /\\ (TLCGet(%[1]d) => PrintT(<<\"%[2]sValue\", %[1]d, %[3]s>>))", w.mark, name, value)
	}, func(w watch, c int) {
		same := fmt.Sprintf("(TLCGet(%d) \\cap TLCGet(%d) # {})", w.mark-first+spots, c-first+values)
		fmt.Fprintf(&b, " /\\ (TLCGet(%[1]d) /\\ TLCGet(%[2]d) => PrintT(<<\"%[3]sChange\", %[1]d, %[2]d, %[4]s /\\ TLCGet(%[5]d)>>))", w.mark, c, name, same, w.mark-first+starts)
	})
	return b.String()
}
