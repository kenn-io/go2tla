package steptext

import (
	"slices"
	"strconv"
	"strings"
)

// turn is one caller's view of a step.
type turn struct {
	step  int
	actor string
}

// gets reports a value that a caller's variables or an object get in a step,
// or in a later one of the caller's own. Values are compared as they are
// written, so a value that comes by twice counts as the one.
func (r *Reader) gets(step int, actor, value string) bool {
	for i := step; i < len(r.states); i++ {
		if i > step && r.states[i-1].pc(actor) == r.states[i].pc(actor) {
			continue
		}
		at := turn{i, actor}
		if r.taken[at] == nil {
			r.taken[at] = r.takes(r.states[i-1], r.states[i], actor)
		}
		if r.taken[at][value] {
			return true
		}
	}
	return false
}

// takes lists the values that a step put in an object or in a variable of a
// caller, with every part of them.
func (r *Reader) takes(was, is state, actor string) map[string]bool {
	found := map[string]bool{}
	for i, key := range is.heap.keys {
		old, _ := was.heap.entry(key)
		put(found, old, is.heap.items[i])
	}
	locals, _ := is.locals.at(actor)
	before, _ := was.locals.at(actor)
	for _, slot := range r.calls(actor, is.pc(actor)) {
		if slot.Var == "" || slot.Shared {
			continue
		}
		if now, ok := find(locals, slot); ok {
			old, _ := find(before, slot)
			put(found, old, now)
		}
	}
	return found
}

func put(found map[string]bool, was, is *node) {
	if was != nil && same(was, is) {
		return
	}
	found[is.canon()] = true
	for i, item := range is.items {
		var old *node
		if was != nil && was.kind == is.kind {
			if is.kind == tuple {
				old, _ = was.nth(i + 1)
			} else {
				old, _ = was.entry(is.keys[i])
			}
		}
		put(found, old, item)
	}
}

// canon writes a value so that two equal ones have one text.
func (n *node) canon() string {
	if n.kind == leaf {
		return n.text
	}
	parts := make([]string, len(n.items))
	for i, item := range n.items {
		parts[i] = item.canon()
		if n.kind != tuple {
			parts[i] = n.keys[i] + ":" + parts[i]
		}
	}
	if n.kind != tuple {
		slices.Sort(parts)
	}
	return strconv.Itoa(int(n.kind)) + "(" + strings.Join(parts, ",") + ")"
}
