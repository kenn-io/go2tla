package oneway

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Rule holds the marks of one rule, to tell which of its conditions the search
// never put to the test.
//
// The report goes by facts about values and not by the form of the rule. A
// value is fixed where each read of the rule gave the same one, and the code
// shows that no order of the callers gives another: nobody has code to set it,
// or the code moves a count and restores it before the rule can see it. All
// that is said is about one condition, never about the rule:
//
//   - It read fixed values only.
//   - The rule never came to it, since the condition before it read fixed
//     values only or is a boolean that was never the other way, or since a loop
//     had no object.
//
// Anything else may be what the rule is about. In sold > cap && open the first
// condition is what a lock prevents, so that it never holds is a pass and no
// gap. A line that is not true teaches a reader to skip the list, so the
// report is silent where it is in doubt.
type Rule struct {
	name    string
	marks   *Marks
	parts   []part
	guards  []guard
	watches []watch
}

// part is a condition of a rule that has a mark.
type part struct {
	Condition
	register int // of its first way
	// fails is set for one where one answer makes the rule return false.
	fails bool
	// reads holds the watches of the values it reads, and -1 for one that has
	// none.
	reads []int
	// room tells how far a comparison is from making the rule fail.
	room *Room
	// flag is set for one that is a boolean and no more.
	flag bool
	// moved is set for one that the checker reads in another place than Go. Its
	// mark says nothing of what Go would do, so it has none.
	moved bool
}

// Room is a comparison that holds for as long as Low is less than High, by
// Least or more.
type Room struct {
	Low, High Side
	Least     int
}

// Side is a number of a comparison: a constant, or the watch of what is read.
type Side struct {
	Constant bool
	Value    int // the constant, or the number of the watch
}

// guard is a part that keeps the rule from the parts in next for as long as it
// is never way.
type guard struct {
	part int
	way  bool
	next []int
	// skips is set for one that is a way past those parts, as the first operand
	// of n == 0 || n <= limit. Only there a count that is never seen says
	// something: in n > 0 && open it is the state the rule forbids.
	skips bool
	// loop is set for a search over objects, whose part is true for each
	// object. The rule comes to it where the part before is through, or always
	// for a before of -1.
	loop    bool
	before  int
	through bool
}

// Rule adds a rule. It returns nil for marks that mark nothing.
func (m *Marks) Rule(name string) *Rule {
	if m == nil {
		return nil
	}
	r := &Rule{name: name, marks: m}
	m.rules = append(m.rules, r)
	return r
}

// Part adds a condition of the rule and returns its number. The ones Go
// evaluates on their own are added in the order of the source.
func (r *Rule) Part(c Condition) int {
	r.parts = append(r.parts, part{Condition: c, register: r.marks.next(mark{Condition: c, rule: true})})
	return len(r.parts) - 1
}

// Fails notes that one answer of a condition makes the rule return false.
func (r *Rule) Fails(n int) { r.parts[n].fails = true }

// Compares notes what keeps a comparison from making the rule fail.
func (r *Rule) Compares(n int, room Room) { r.parts[n].room = &room }

// Flag notes a condition that is a boolean the rule reads, and no more.
func (r *Rule) Flag(n int) { r.parts[n].flag = true }

// Reads notes the watches of what a condition reads, -1 for a value without.
func (r *Rule) Reads(n int, watches []int) {
	for _, w := range watches {
		if !slices.Contains(r.parts[n].reads, w) {
			r.parts[n].reads = append(r.parts[n].reads, w)
		}
	}
}

// Moved notes conditions that the checker reads in another place than Go.
func (r *Rule) Moved(parts []int) {
	for _, n := range parts {
		r.parts[n].moved = true
	}
}

// Of is Marks.Of for a condition of the rule.
func (r *Rule) Of(n int, cond string) string { return record(r.parts[n].register, cond) }

// Guard notes that the rule comes to the parts in next only where the part n
// is way.
func (r *Rule) Guard(n int, way bool, next []int, skips bool) {
	r.guards = append(r.guards, guard{part: n, way: way, next: next, skips: skips})
}

// Loop notes a search over objects that comes to the parts in next only with
// an object, for which the part n is true. The rule comes to the search where
// the part before is through, or always for a before of -1.
func (r *Rule) Loop(n, before int, through bool, next []int) {
	r.guards = append(r.guards, guard{part: n, way: true, next: next, loop: true, before: before, through: through})
}

// untested gives the causes that kept conditions of the rule from their test.
func (r *Rule) untested(open map[int]bool, known facts) []cause {
	was := func(n int, way bool) bool {
		if way {
			return !open[r.parts[n].register]
		}
		return !open[r.parts[n].register+1]
	}
	var causes []cause
	add := func(c cause, p part, came bool) {
		for i := range causes {
			if causes[i].key == c.key && causes[i].is == c.is {
				causes[i].rules[0].add(p.Text, came)
				return
			}
		}
		c.rules = []named{{name: r.name, is: c.is, text: c.text}}
		c.rules[0].add(p.Text, came)
		causes = append(causes, c)
	}
	for n, p := range r.parts {
		if !p.fails {
			continue
		}
		if !p.moved && (was(n, true) || was(n, false)) {
			if c, counts, ok := r.fixed(p, open, known); ok && (!counts && c.zero || counts && r.hasRoom(p, known)) {
				add(c, p, true)
			}
			continue
		}
		for _, g := range r.guards {
			if !slices.Contains(g.next, n) {
				continue
			}
			at := r.parts[g.part]
			if g.loop {
				if !was(g.part, true) && (g.before < 0 || !r.parts[g.before].moved && was(g.before, g.through)) {
					text := at.Text + "  is always empty"
					add(cause{key: text, text: text, texts: text}, p, false)
					break
				}
				continue
			}
			if p.moved || at.moved || !was(g.part, !g.way) || was(g.part, g.way) {
				continue
			}
			if c, counts, ok := r.fixed(at, open, known); ok && (!counts || g.skips) {
				add(c, p, false)
				break
			}
			if at.flag {
				text := fmt.Sprintf("%s  is never %v", at.Text, g.way)
				add(cause{key: text, text: text, texts: text}, p, false)
				break
			}
		}
	}
	return causes
}

// fixed reports that a part read fixed values only, with the cause that says
// so. counts is set where one of them is a count the code writes.
func (r *Rule) fixed(p part, open map[int]bool, known facts) (c cause, counts, ok bool) {
	var moved, unset []watch
	var at []string
	for _, i := range p.reads {
		if i < 0 {
			return cause{}, false, false
		}
		w := r.watches[i]
		if open[w.mark] {
			continue // the rule never came to it
		}
		if !open[w.mark+1] {
			return cause{}, false, false
		}
		wrote := false
		for k, m := range r.marks.all {
			if known.changed[[2]int{w.mark, first + 2*k}] {
				wrote = true
				if where := m.Pos.String(); !slices.Contains(at, where) {
					at = append(at, where)
				}
			}
		}
		switch {
		case wrote:
			moved = append(moved, w)
		case w.Alias || slices.ContainsFunc(w.fields, func(f any) bool { return r.marks.written[f] }):
			return cause{}, false, false
		default:
			unset = append(unset, w)
		}
	}
	switch {
	case len(moved) > 0:
		return counted(moved, known, at), true, true
	case len(unset) > 0:
		return nobody(unset, known), false, true
	}
	return cause{}, false, false
}

// hasRoom reports that a comparison would hold for a count one further too. At
// its edge it is put to the test each time it is read: the next step of the
// count breaks the rule.
func (r *Rule) hasRoom(p part, known facts) bool {
	if p.room == nil {
		return false
	}
	value := func(s Side) (int, bool) {
		if s.Constant {
			return s.Value, true
		}
		if s.Value < 0 {
			return 0, false
		}
		n, err := strconv.Atoi(known.first[r.watches[s.Value].mark])
		return n, err == nil
	}
	low, ok1 := value(p.room.Low)
	high, ok2 := value(p.room.High)
	return ok1 && ok2 && high-low > p.room.Least
}

// cause is why conditions were not put to the test. Rules with one cause share
// a line.
type cause struct {
	key string
	// text says it for one rule, and texts for several. is says what the rule
	// read, where the rules of a line read other values.
	text, texts, is string
	// zero is set where nobody sets a value that is still 0 or false. Any other
	// one Setup chose, and a rule that tests it checks the choice.
	zero  bool
	rules []named
}

// named is a rule in a line, with the conditions that had only fixed values
// and those it never came to.
type named struct {
	name, is, text string
	read, missing  []string
}

func (n *named) add(text string, came bool) {
	list := &n.missing
	if came {
		list = &n.read
	}
	if !slices.Contains(*list, text) {
		*list = append(*list, text)
	}
}

func (n named) String() string {
	s := n.name
	if len(n.read) > 0 {
		s += " (" + strings.Join(n.read, ", ") + ")"
	}
	if len(n.missing) > 0 {
		s += " never came to  " + strings.Join(n.missing, ", ")
	}
	return s
}

func counted(counts []watch, known facts, at []string) cause {
	more, places := "", strings.Join(at, " ")
	if len(at) > 3 {
		at, more = at[:3], fmt.Sprintf(" and %d more", len(at)-3)
	}
	is, because := say(counts, known), " "+them(counts)+", though the code writes "+them(counts)+" at  "+strings.Join(at, ", ")+more
	return cause{key: key(counts, known) + " " + places, text: is + " wherever the rule reads" + because, texts: is + " wherever these rules read" + because}
}

func nobody(unset []watch, known facts) cause {
	is := say(unset, known)
	return cause{
		zero: slices.ContainsFunc(unset, func(w watch) bool { v := known.first[w.mark]; return v == "0" || v == "false" }),
		key:  "nobody", is: is, text: is + " wherever the rule reads " + them(unset) + ", and no caller sets " + them(unset),
		texts: "these rules read what never changed and no caller sets",
	}
}

// lines puts the causes in the order of the rules, and the rules of one cause
// on one line. One rule alone has a line for each cause.
func lines(causes []cause) []string {
	var order []string
	by := map[string]*cause{}
	for _, c := range causes {
		if same := by[c.key]; same != nil {
			same.rules = append(same.rules, c.rules...)
			continue
		}
		by[c.key] = &c
		order = append(order, c.key)
	}
	var out []string
	for _, k := range order {
		c := by[k]
		if !slices.ContainsFunc(c.rules, func(r named) bool { return r.name != c.rules[0].name }) {
			for _, r := range c.rules {
				out = append(out, r.text+":  "+r.String())
			}
			continue
		}
		names := make([]string, len(c.rules))
		for i, r := range c.rules {
			names[i] = r.String()
			if r.is != "" {
				names[i] += ", where  " + r.is
			}
		}
		out = append(out, c.texts+":  "+strings.Join(names, ";  "))
	}
	return out
}
