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
}

// part is a condition of a rule that Go evaluates on its own.
type part struct {
	Condition
	register int // of its first way
	fails    bool
}

type guard struct {
	Condition
	way   string
	parts []int
	next  []int
	early bool
	loop  bool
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

// Part adds a condition of the rule and returns its number. They are added in
// the order of the source.
func (r *Rule) Part(c Condition) int {
	r.parts = append(r.parts, part{Condition: c, register: r.marks.next(mark{Condition: c, rule: true})})
	return len(r.parts) - 1
}

// Fails notes that one answer of a condition makes the rule return false.
func (r *Rule) Fails(n int) { r.parts[n].fails = true }

// Of is Marks.Of for a condition of the rule.
func (r *Rule) Of(n int, cond string) string { return record(r.parts[n].register, cond) }

// Guard adds a condition, made of parts, that keeps the rule from the parts in
// next for as long as it is never way. early is set for one that returns true,
// after which nothing of the rule is read.
func (r *Rule) Guard(c Condition, way bool, parts, next []int, early bool) {
	r.guards = append(r.guards, guard{Condition: c, way: fmt.Sprint(way), parts: parts, next: next, early: early})
}

// Loop adds a search over objects, c, that is the first thing the rule does.
// With no object the parts in next are never read.
func (r *Rule) Loop(c Condition, next []int) {
	r.guards = append(r.guards, guard{Condition: c, next: next, loop: true})
}

// untested gives the line for a rule that was never put to the test, or "".
//
// That is a rule in which no condition was read at which it can fail, where a
// guard explains it. After an early return it is enough that none behind it was
// read: a rule often begins with a small check of something else.
func (r *Rule) untested(unset map[int]bool) string {
	read := func(n int) bool { return !unset[r.parts[n].register] || !unset[r.parts[n].register+1] }
	anyRead := func(parts []int, fails bool) bool {
		for _, n := range parts {
			if read(n) && (!fails || r.parts[n].fails) {
				return true
			}
		}
		return false
	}
	all := make([]int, len(r.parts))
	for n := range all {
		all[n] = n
	}
	for _, g := range r.guards {
		if !g.early && anyRead(all, true) || anyRead(g.next, false) || !g.loop && !anyRead(g.parts, false) {
			continue
		}
		for _, n := range g.next {
			if !r.parts[n].fails {
				continue
			}
			why := "is never " + g.way
			if g.loop {
				why = "is always empty"
			}
			return fmt.Sprintf("%s  %s  %s  %s, so the rule never came to  %s", r.name, g.Pos, g.Text, why, r.parts[n].Text)
		}
	}
	return ""
}
