package collections

import (
	"maps"
	"slices"
	"unicode"
)

// pruner holds what DeleteFunc is given, and what the rules read.
type pruner struct {
	first string
	ids   []int
	limit int
	ages  map[string]int
	ok    bool
	done  bool
}

func newPruner() *pruner {
	return &pruner{ids: []int{1, 2, 3, 4, 5}, limit: 2, ages: map[string]int{"a": 1, "b": 2, "c": 3}}
}

// dropEven deletes the even ids: the odd ones move to the front of the
// same array, in order, and the elements past them become 0.
func (p *pruner) dropEven() {
	out := slices.DeleteFunc(p.ids, func(n int) bool { return n%2 == 0 })
	p.ok = len(out) == 3 && out[0] == 1 && out[1] == 3 && out[2] == 5 &&
		p.ids[0] == 1 && p.ids[1] == 3 && p.ids[2] == 5 && p.ids[3] == 0 && p.ids[4] == 0
	p.done = true
}

// dropEvenControl expects the elements past the kept ones to stay.
func (p *pruner) dropEvenControl() {
	out := slices.DeleteFunc(p.ids, func(n int) bool { return n%2 == 0 })
	p.ok = len(out) == 3 && p.ids[3] == 4
	p.done = true
}

// dropAbove deletes the ids above a limit the function reads from the
// pruner, and keeps the slice when nothing is deleted.
func (p *pruner) dropAbove() {
	out := slices.DeleteFunc(p.ids, func(n int) bool { return n > p.limit })
	none := slices.DeleteFunc(out, func(n int) bool { return n > 10 })
	before := len(out) == 2 && out[1] == 2 && len(none) == 2 && p.ids[2] == 0
	// Deleting every element sets the shared array's elements to 0.
	all := slices.DeleteFunc(none, func(int) bool { return true })
	p.ok = before && len(all) == 0 && p.ids[0] == 0 && out[1] == 0
	p.done = true
}

// dropNil deletes from a nil slice, which gives nil.
func (p *pruner) dropNil() {
	var none []int
	out := slices.DeleteFunc(none, func(int) bool { return true })
	p.ok = out == nil
	p.done = true
}

// dropOld deletes the entries of a map whose age is 2 or more.
func (p *pruner) dropOld() {
	maps.DeleteFunc(p.ages, func(_ string, age int) bool { return age >= p.limit })
	var none map[string]int
	maps.DeleteFunc(none, func(string, int) bool { return true })
	p.ok = len(p.ages) == 1 && p.ages["a"] == 1
	p.done = true
}

// dropOldControl expects the entry of age 2 to stay.
func (p *pruner) dropOldControl() {
	maps.DeleteFunc(p.ages, func(_ string, age int) bool { return age >= p.limit })
	p.ok = len(p.ages) == 2
	p.done = true
}

// dropSpaces deletes with a function of another package, which the check
// does not run.
func (p *pruner) dropSpaces() {
	runes := []rune{'a', ' '}
	runes = slices.DeleteFunc(runes, unicode.IsSpace)
	p.ok = len(runes) == 1
	p.done = true
}

// rewrite writes the first id through the pruner while DeleteFunc runs,
// and keeps it: Go never writes an element of the prefix it keeps, so the
// write stays.
func (p *pruner) rewrite() {
	_ = slices.DeleteFunc(p.ids, func(n int) bool {
		if n == 1 {
			p.ids[0] = 9
		}
		return n == 4
	})
	p.ok = p.ids[0] == 9 && p.ids[3] == 5
	p.done = true
}

// rewriteControl expects the first id as it was.
func (p *pruner) rewriteControl() {
	_ = slices.DeleteFunc(p.ids, func(n int) bool {
		if n == 1 {
			p.ids[0] = 9
		}
		return n == 4
	})
	p.ok = p.ids[0] == 1
	p.done = true
}

// visitFirst records which key DeleteFunc gives the function first, in
// any order Go takes.
func (p *pruner) visitFirst() {
	maps.DeleteFunc(p.ages, func(name string, _ int) bool {
		if p.first == "" {
			p.first = name
		}
		return false
	})
	p.done = true
}

// dropOldExplicit names the map type, as an explicit instance.
func (p *pruner) dropOldExplicit() {
	maps.DeleteFunc[map[string]int](p.ages, func(_ string, age int) bool { return age >= p.limit })
	p.ok = len(p.ages) == 1 && p.ages["a"] == 1
	p.done = true
}

// grow creates an entry while DeleteFunc ranges over the map, which Go may
// visit or skip.
func (p *pruner) grow() {
	maps.DeleteFunc(p.ages, func(name string, _ int) bool {
		p.ages["z"] = 9
		return false
	})
	p.done = true
}

func (p *pruner) deleteRange() {
	part := p.ids[1:4]
	kept := slices.Delete(part, 0, 1)
	kept[0] = 7
	p.ok = len(kept) == 2 && kept[1] == 4 && p.ids[0] == 1 && p.ids[1] == 7 && p.ids[2] == 4 && p.ids[3] == 0 && p.ids[4] == 5
	p.done = true
}

func (p *pruner) copyRange() {
	part := p.ids[1:4]
	copy(part, part[1:])
	part[2] = 0
	kept := part[:2]
	kept[0] = 7
	p.ok = len(kept) == 2 && kept[1] == 4 && p.ids[0] == 1 && p.ids[1] == 7 && p.ids[2] == 4 && p.ids[3] == 0 && p.ids[4] == 5
	p.done = true
}

func (p *pruner) deleteControl() {
	kept := slices.Delete[[]int](p.ids, 1, 3)
	p.ok = len(kept) == 3 && p.ids[3] == 4
	p.done = true
}

func (p *pruner) deleteEdges() {
	var none []int
	empty := slices.Delete(none, 0, 0)
	same := slices.Delete(p.ids, 2, 2)
	all := slices.Delete[[]int, int](same, 0, len(same))
	p.ok = empty == nil && all != nil && len(all) == 0 && p.ids[0] == 0 && p.ids[4] == 0
	p.done = true
}

func (p *pruner) deletePastLength() { p.ids = slices.Delete(p.ids[:2], 1, 3) }

func (p *pruner) deletePointers() {
	ids := []*pruner{p, nil, p, p}
	kept := slices.Delete(ids, 1, 3)
	p.ok = len(kept) == 2 && kept[1] == p && ids[2] == nil && ids[3] == nil
	p.done = true
}
