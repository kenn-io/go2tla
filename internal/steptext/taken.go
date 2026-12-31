package steptext

import "go.kenn.io/go2tla/internal/extract"

// handsOver reports that a value a slot of the model's own has after a step goes
// on, as it is, to a variable of the caller or to an object. The path says so:
// the instruction that reads the slot leaves the same value there, or in another
// slot of the model, which is then followed on. A value that is only used, as in
// a sum, goes nowhere, and neither does one that no step of the trace reads.
func (r *Reader) handsOver(step int, actor string, slot extract.Slot, value *node) bool {
	for i := step + 1; i < len(r.states); i++ {
		heap := map[string]*node{}
		for j, in := range r.paths[i] {
			before := func(id string) *node {
				if n, ok := heap[id]; ok {
					return n
				}
				n, _ := r.states[i-1].heap.entry(id)
				return n
			}
			if in.actor != actor {
				r.keep(heap, in)
				continue
			}
			reads, sets := r.p.Uses(actor, in.pc, slot.Key)
			if !reads {
				if sets {
					return false
				}
				r.keep(heap, in)
				continue
			}
			for k, id := range in.heap.keys {
				if gained(before(id), in.heap.items[k], value) {
					return true
				}
			}
			next := r.states[i].pc(actor)
			if j+1 < len(r.paths[i]) && r.paths[i][j+1].actor == actor {
				next = r.paths[i][j+1].pc
			}
			on, found := extract.Slot{}, false
			for _, to := range r.calls(actor, next) {
				for _, told := range in.locals {
					if v, ok := told.of(to); ok && v != nil && to.Key != slot.Key && same(v, value) {
						if to.Var != "" && !to.Shared {
							return true
						}
						if to.Returns || to.From != "" {
							on, found = to, true
						}
					}
				}
			}
			if !found {
				return false
			}
			slot = on
			r.keep(heap, in)
		}
	}
	return false
}

// keep notes what an instruction left in the objects it changed.
func (r *Reader) keep(heap map[string]*node, in ran) {
	for k, id := range in.heap.keys {
		heap[id] = in.heap.items[k]
	}
}

// gained reports a value, or a part of one, that is another than it was and is
// the one given.
func gained(was, is, value *node) bool {
	if was != nil && same(was, is) {
		return false
	}
	if same(is, value) {
		return true
	}
	for i, item := range is.items {
		var old *node
		if was != nil && was.kind == is.kind {
			if is.kind == tuple {
				old, _ = was.nth(i + 1)
			} else {
				old, _ = was.entry(is.keys[i])
			}
		}
		if gained(old, item, value) {
			return true
		}
	}
	return false
}
