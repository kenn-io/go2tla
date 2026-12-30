// Package callbacks holds the fixtures for the functions of the standard
// library that run a function they are given.
package callbacks

import (
	"slices"
	"unicode"
)

type member struct {
	name  string
	admin bool
}

type group struct {
	members []member
	ids     []int
	limit   int
	n       int
	ok      bool
	done    bool
}

func fresh() *group {
	return &group{members: []member{{"a", false}, {"b", true}}, ids: []int{3, 5, 8}, limit: 4}
}

// hasAdmin asks whether any member is an admin: b is.
func (g *group) hasAdmin() {
	g.ok = slices.ContainsFunc(g.members, func(m member) bool { return m.admin })
	g.done = true
}

// hasNamed asks for a member named "c", which there is none of.
func (g *group) hasNamed() {
	g.ok = slices.ContainsFunc(g.members, func(m member) bool { return m.name == "c" })
	g.done = true
}

// firstOver finds the index of the first id over the limit: 5, at 1. The
// function reads a field of the group, which it captures.
func (g *group) firstOver() {
	g.n = slices.IndexFunc(g.ids, func(id int) bool { return id > g.limit })
	g.done = true
}

// noneOver finds no id over a limit of 10.
func (g *group) noneOver() {
	g.limit = 10
	g.n = slices.IndexFunc(g.ids, func(id int) bool { return id > g.limit })
	g.done = true
}

// countRuns counts the elements the function runs on: it stops at the
// first true, so the third id is never seen.
func (g *group) countRuns() {
	runs := 0
	_ = slices.IndexFunc(g.ids, func(id int) bool {
		runs++
		return id == 5
	})
	g.n = runs
	g.done = true
}

// isAdmin is a function of the package given by name.
func isAdmin(m member) bool { return m.admin }

func (g *group) byName() {
	g.ok = slices.ContainsFunc(g.members, isAdmin)
	g.done = true
}

// overLimit is a method value, which carries the group.
func (g *group) overLimit(id int) bool { return id > g.limit }

func (g *group) byMethod() {
	g.n = slices.IndexFunc(g.ids, g.overLimit)
	g.done = true
}

// emptySearch searches a nil slice: the function never runs.
func (g *group) emptySearch() {
	var none []int
	g.n = slices.IndexFunc(none, func(int) bool {
		g.ok = true
		return true
	})
	g.done = true
}

// byLibrary gives a function of another package, which the check does not
// run.
func (g *group) byLibrary() {
	letters := []rune{'a'}
	g.ok = slices.ContainsFunc(letters, unicode.IsUpper)
}

// guarded searches only on the right of &&, where the limit allows it.
func (g *group) guarded() {
	g.ok = g.limit > 0 && slices.ContainsFunc(g.ids, func(id int) bool {
		g.n++
		return id == 8
	})
	g.done = true
}

// skipped never searches: the left of && is false.
func (g *group) skipped() {
	g.limit = 0
	g.ok = g.limit > 0 && slices.ContainsFunc(g.ids, func(id int) bool {
		g.n++
		return id == 8
	})
	g.done = true
}

// changeAhead stores into an element the search has not reached: the
// search reads each element when its turn comes, so it finds the store.
func (g *group) changeAhead() {
	g.n = slices.IndexFunc(g.ids, func(id int) bool {
		g.ids[2] = 99
		return id == 99
	})
	g.done = true
}

// replaced sets the group's slice to nil from the function: the search
// goes on over the slice it was given, with its length.
func (g *group) replaced() {
	g.n = slices.IndexFunc(g.ids, func(id int) bool {
		g.ids = nil
		return id == 8
	})
	g.done = true
}
