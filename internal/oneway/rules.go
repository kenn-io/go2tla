package oneway

import "fmt"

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

// untested gives the cause of a rule that a guard kept from its test, or false.
//
// That is a rule in which no condition was read at which it can fail, where a
// guard explains it. After an early return it is enough that the guard always
// returned: a rule often begins with a small check of something else.
//
// What a guard did is read from its own mark. That the parts behind it were
// not read does not show it: a loop over no objects leaves them unread too.
func (r *Rule) untested(unset map[int]bool) (cause, bool) {
	was := func(n int, way bool) bool {
		if way {
			return !unset[r.parts[n].register]
		}
		return !unset[r.parts[n].register+1]
	}
	tested := false
	for n, p := range r.parts {
		tested = tested || p.fails && (was(n, true) || was(n, false))
	}
	for _, g := range r.guards {
		kept := was(g.part, !g.way) && !was(g.part, g.way)
		if g.loop {
			kept = !was(g.part, true) && (g.outer < 0 || was(g.outer, true))
		}
		if !kept || tested && !g.early {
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
			why = at.Text + "  " + why
			return cause{key: why, text: why, rules: []string{fmt.Sprintf("%s (%s) never came to  %s", r.name, at.Pos, r.parts[n].Text)}}, true
		}
	}
	return cause{}, false
}
