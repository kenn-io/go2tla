package steptext

import (
	"fmt"
	"slices"
	"strconv"

	"go.kenn.io/go2tla/internal/extract"
	"go.kenn.io/go2tla/internal/tla"
)

// A map, a channel and the array of a slice have no name in Go. The text names
// one by the field or the variable that holds it, as in c.items["a"].

// reference is a place that holds a map, a channel or a slice. from and size
// are the slice's part of the array.
type reference struct {
	path       string
	from, size int
	// local is set for a variable, which a field is named before, and dead for one
	// that no code reads any more.
	local, dead bool
	// pending is set for a value that no variable has yet: a result the code has
	// not used, or what a channel gave a caller that has not gone on.
	pending bool
}

// references lists the places in a state that hold an object, each with its path.
func (r *Reader) references(in state) map[string][]reference {
	found := map[string][]reference{}
	dead, pending := false, false
	var walk func(path string, local bool, n *node)
	walk = func(path string, local bool, n *node) {
		if f, ok := n.fields("a", "o", "n"); ok {
			from, err1 := strconv.Atoi(f[1].text)
			size, err2 := strconv.Atoi(f[2].text)
			if id, ok := tla.Unquote(f[0].text); ok && err1 == nil && err2 == nil && r.names[id] != "" {
				found[id] = append(found[id], reference{path, from, size, local, dead, pending})
			}
			return
		}
		if id, ok := tla.Unquote(n.text); ok {
			if _, ok := r.names[id]; ok {
				found[id] = append(found[id], reference{path: path, local: local, dead: dead, pending: pending})
			}
			return
		}
		if n.kind == tuple && len(n.items) > 0 {
			if _, ok := tla.Unquote(n.items[0].text); ok {
				// An interface or a function value, whose parts Go does not
				// index. What it holds is held in a place of no name.
				path = ""
			}
		}
		for i, item := range n.items {
			switch {
			case n.kind == tuple && path == "":
				walk("", local, item)
			case n.kind == tuple:
				walk(fmt.Sprintf("%s[%d]", path, i), local, item)
			default:
				if field, ok := tla.Unquote(n.keys[i]); ok {
					walk(path+"."+field, local, item)
				} else {
					walk(path+"["+n.keys[i]+"]", local, item)
				}
			}
		}
	}
	for i, key := range in.heap.keys {
		id, ok := tla.Unquote(key)
		if !ok || id == clock {
			continue
		}
		n := in.heap.items[i]
		switch r.object(id).Kind {
		case extract.StructObject:
			walk(r.names[id], false, n)
		case extract.CellObject:
			if v := cell(n); v != nil {
				walk(r.names[id], false, v)
			}
		default:
			// A path through a map or an array would need a name for it
			// first. What it holds counts as held in a place of no name.
			walk("", false, n)
		}
	}
	for _, key := range in.pcs.keys {
		actor, _ := tla.Unquote(key)
		locals, ok := in.locals.at(actor)
		if !ok {
			continue
		}
		for _, slot := range r.calls(actor, in.pc(actor)) {
			v, ok := find(locals, slot)
			dead = !slot.Live
			switch {
			case !ok || slot.Shared:
			case slot.Var != "":
				walk(actor+"'s "+slot.Var, true, v)
			case slot.Part != "":
				// A deferred call keeps it.
				walk("", true, v)
			case slot.Live:
				pending = true
				walk("", true, v)
				pending = false
			}
		}
	}
	dead, pending = false, true
	if in.wake != nil {
		for _, one := range in.wake.items {
			if value, ok := one.nth(2); ok {
				walk("", true, value)
			}
		}
	}
	return found
}

func (s *step) places(in state) map[string][]reference {
	key := in.heap.text + in.locals.text
	if found, ok := s.seen[key]; ok {
		return found
	}
	if s.seen == nil {
		s.seen = map[string]map[string][]reference{}
	}
	s.seen[key] = s.references(in)
	return s.seen[key]
}

// named leaves out the pending ones, which have no part in how an object is
// called.
func named(places []reference) []reference {
	return slices.DeleteFunc(slices.Clone(places), func(p reference) bool { return p.pending })
}

// choose picks the place an object is named by: one that has a path, a field
// before a variable, and the first by name, so the choice does not change.
func choose(places []reference) (reference, bool) {
	places = slices.DeleteFunc(slices.Clone(places), func(p reference) bool { return p.path == "" || p.path[0] == '.' || p.path[0] == '[' })
	if len(places) == 0 {
		return reference{}, false
	}
	return slices.MinFunc(places, func(a, b reference) int {
		if a.local != b.local {
			if a.local {
				return 1
			}
			return -1
		}
		if a.path < b.path {
			return -1
		}
		return 1
	}), true
}

// held names a map or a channel by the place that held it before the step and
// holds it after. Where others hold it too, its own name stands beside.
func (s *step) held(id string) string {
	was, is := named(s.places(s.was)[id]), named(s.places(s.is)[id])
	both := slices.DeleteFunc(slices.Clone(is), func(p reference) bool {
		return !slices.ContainsFunc(was, func(q reference) bool { q.dead = p.dead; return p == q })
	})
	p, ok := choose(both)
	if !ok {
		return s.names[id]
	}
	if len(is) > 1 {
		return p.path + " (" + s.names[id] + ")"
	}
	return p.path
}

// holder names an element of an array by a slice that has it in a state, or
// gives "" where no slice with a name does.
func (s *step) holder(array string, index int, in state) string {
	all := named(s.places(in)[array])
	p, ok := choose(slices.DeleteFunc(slices.Clone(all), func(p reference) bool { return index < p.from || index >= p.from+p.size }))
	if !ok {
		return ""
	}
	path := fmt.Sprintf("%s[%d]", p.path, index-p.from)
	if len(all) > 1 {
		path += " (" + s.names[array] + ")"
	}
	return path
}

// holders counts the places that hold a slice of an array after the step, that
// some code may read, and that can reach an element: a slice can be made longer
// again, up to the end of its array.
func (s *step) holders(cell cellOf) (n int) {
	for _, p := range s.places(s.is)[cell.array] {
		if !p.dead && cell.index >= p.from {
			n++
		}
	}
	return n
}
