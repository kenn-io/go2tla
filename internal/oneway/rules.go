package oneway

import (
	"fmt"
	"slices"
)

// Rule holds the marks of one rule, to tell whether the search ever put it to
// the test.
//
// Logic alone cannot tell. In n == 0 || n == 1 the second operand may never be
// read because n is always 0, which is a pass, and in idle || n <= limit
// because the pool is always idle, which tests nothing. So the report goes by
// how people write a guard, and says nothing where it is in doubt: a rule that
// is named without need teaches a reader to skip the list. Guard and Loop say
// what counts.
type Rule struct {
	name   string
	marks  *Marks
	parts  []part
	guards []guard
	// watches follow what the rule reads, and unwatched is set where they do
	// not follow all of it.
	watches   []watch
	unwatched bool
}

// part is a condition of a rule that has a mark.
type part struct {
	Condition
	register int // of its first way
	fails    bool
	// reads holds the watches of the values it reads, and -1 for one that has
	// none.
	reads []int
	// moved is set for one that the checker reads in another place than Go. Its
	// mark says nothing of what Go would do, so it has none.
	moved bool
}

// guard is a part that keeps the rule from the parts in next for as long as it
// is never way.
type guard struct {
	part  int
	way   bool
	next  []int
	early bool
	// loop is set for a search over objects, whose part is true for each
	// object. outer is the part of the loop around it, or -1.
	loop  bool
	outer int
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
// is way. early is set for one that otherwise returns true, after which
// nothing of the rule is read.
func (r *Rule) Guard(n int, way bool, next []int, early bool) {
	r.guards = append(r.guards, guard{part: n, way: way, next: next, early: early})
}

// Loop notes a search over objects that comes to the parts in next only with
// an object, for which the part n is true. It is the first thing the rule
// does, or the first thing in the loop of the part outer.
func (r *Rule) Loop(n, outer int, next []int) {
	r.guards = append(r.guards, guard{part: n, way: true, next: next, loop: true, outer: outer})
}

// untested gives the cause of a rule, or of a part of it, that a guard kept
// from its test, or false. An early return keeps the rule from what is behind
// it whatever was tried before. For any other guard nothing else may have been
// tried, since the rule may be about that.
//
// What a guard did is read from its own mark. That the parts behind it were
// not read does not show it: a loop over no objects leaves them unread too.
func (r *Rule) untested(open map[int]bool, known facts) (cause, bool) {
	was := func(n int, way bool) bool {
		if way {
			return !open[r.parts[n].register]
		}
		return !open[r.parts[n].register+1]
	}
	states, _ := r.states(open, known)
	for _, g := range r.guards {
		kept := was(g.part, !g.way) && !was(g.part, g.way)
		if g.loop {
			kept = !was(g.part, true) && (g.outer < 0 || was(g.outer, true))
		}
		whole := r.whole(open, states, g.next)
		if !kept || !whole && !g.early {
			continue
		}
		for _, n := range g.next {
			if !r.parts[n].fails {
				continue
			}
			at, why := r.parts[g.part], fmt.Sprintf("is never %v", g.way)
			if g.loop {
				why = "is always empty"
			}
			name := r.name
			if !whole {
				name += " in part"
			}
			name = fmt.Sprintf("%s (%s) never came to  %s", name, at.Pos, r.parts[n].Text)
			// A guard on a count that no rule saw change has the cause of the
			// rules that compare it.
			if counts, at := r.countsOf(at, open, known); len(counts) > 0 {
				return r.counted(counts, known, at, name), true
			}
			why = at.Text + "  " + why
			return cause{key: why, text: why, texts: why, rules: []named{{name, name}}}, true
		}
	}
	return cause{}, false
}

// countsOf gives the counts a guard reads and where the code writes them, if it
// reads nothing but counts that stayed as they were in the first state.
func (r *Rule) countsOf(p part, open map[int]bool, known facts) ([]watch, []string) {
	var counts []watch
	var at []string
	for _, i := range p.reads {
		if i < 0 {
			return nil, nil
		}
		w, wrote := r.watches[i], false
		for k, m := range r.marks.all {
			if known.changed[[2]int{w.mark, first + 2*k}] {
				wrote = true
				if where := m.Pos.String(); !slices.Contains(at, where) {
					at = append(at, where)
				}
			}
		}
		if !wrote || !open[w.mark+1] {
			return nil, nil
		}
		counts = append(counts, w)
	}
	return counts, at
}
