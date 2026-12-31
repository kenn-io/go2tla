package steptext

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"go.kenn.io/go2tla/internal/extract"
	"go.kenn.io/go2tla/internal/tla"
)

func (n *node) write() string {
	switch n.kind {
	case leaf:
		return n.text
	case tuple:
		var p []string
		for _, i := range n.items {
			p = append(p, i.write())
		}
		return "<<" + strings.Join(p, ", ") + ">>"
	}
	open, end, arrow, sep := "[", "]", " |-> ", ", "
	if n.kind == function {
		open, end, arrow, sep = "(", ")", " :> ", " @@ "
	}
	var p []string
	for i, item := range n.items {
		key := n.keys[i]
		if n.kind == record {
			key, _ = tla.Unquote(key)
		}
		p = append(p, key+arrow+item.write())
	}
	return open + strings.Join(p, sep) + end
}

// visit calls f for each part of a state that belongs to the program: every
// object, and what the calls hold that callers are in. f gets the part, the
// same part of another state or nil, and the way to replace it.
func (r *Reader) visit(roots, before map[string]*node, other state, f func(path string, was, is *node, put func(*node))) {
	heap := roots["goHeap"]
	for i, key := range heap.keys {
		if key == strconv.Quote(clock) {
			continue
		}
		was, _ := other.heap.entry(key)
		f("goHeap "+key, was, heap.items[i], func(n *node) { heap.items[i] = n })
	}
	wake := roots["goWake"]
	for i, key := range wake.keys {
		was, _ := before["goWake"].entry(key)
		f("goWake "+key, was, wake.items[i], func(n *node) { wake.items[i] = n })
	}
	in := state{locals: roots["goLocals"], pcs: roots["goPC"]}
	for _, key := range in.pcs.keys {
		actor, _ := tla.Unquote(key)
		locals, ok := in.locals.at(actor)
		if !ok || in.pc(actor) == 1 && r.p.Caller(actor) {
			continue
		}
		old, _ := other.locals.at(actor)
		live := map[int]bool{}
		if from := other.pc(actor); from > 1 || from == 1 && !r.p.Caller(actor) {
			for _, slot := range r.calls(actor, from) {
				live[slot.Frame] = true
			}
		}
		for _, slot := range r.calls(actor, in.pc(actor)) {
			if slot.Var == "" && slot.Defers == "" && !slot.Live {
				continue
			}
			holder, i := locals, slices.Index(locals.keys, strconv.Quote(slot.Key))
			if slot.Index > 0 {
				holder, _ = locals.nth(slot.Depth)
				i = slot.Index - 1
			}
			if holder == nil || i < 0 || i >= len(holder.items) {
				continue
			}
			was := parse(slot.Zero)
			if before, ok := find(old, slot); live[slot.Frame] && ok {
				was = before
			}
			f("goLocals "+actor+" "+slot.Key, was, holder.items[i], func(n *node) { holder.items[i] = n })
		}
	}
}

func (r *Reader) roots(text map[string]string) map[string]*node {
	return map[string]*node{"goHeap": parse(text["goHeap"]), "goLocals": parse(text["goLocals"]), "goPC": parse(text["goPC"]), "goWake": parse(text["goWake"])}
}

func (r *Reader) with(text map[string]string, roots map[string]*node) map[string]string {
	out := maps.Clone(text)
	for name, root := range roots {
		if _, ok := text[name]; ok {
			out[name] = root.write()
		}
	}
	return out
}

// Changes is the text of one step of two states: its lines, and the line that
// counts what they leave out.
func (r *Reader) Changes(before, after map[string]string) []string {
	was, is := r.state(before), r.state(after)
	lines, left := r.changes("", "A", nil, was, is, func(actor, value string) bool { return r.takes(was, is, actor)[value] })
	return append(lines, left.text()...)
}

// kept says how the text treats a slot of the model's own, by its path: it may
// count the slot alone, or show the value unless a variable or an object gets
// it in the same step.
func (r *Reader) kept(path string) (slot extract.Slot, counted, shown bool) {
	for _, slot := range r.calls("A", 2) {
		if path == "goLocals A "+slot.Key && slot.Var == "" && slot.Defers == "" {
			return slot, slot.From == "" && !slot.Returns, slot.From != "" || slot.Returns
		}
	}
	return slot, false, false
}

// changed names the objects and the variables a step changed.
func (r *Reader) changed(before, after map[string]string) (paths []string) {
	r.visit(r.roots(after), r.roots(before), r.state(before), func(path string, was, is *node, _ func(*node)) {
		if was != nil && !same(was, is) {
			paths = append(paths, path)
		}
	})
	return paths
}

// without gives the state after a step with one of them as it was before it.
func (r *Reader) without(part string, before, after map[string]string) map[string]string {
	roots := r.roots(after)
	r.visit(roots, r.roots(before), r.state(before), func(path string, was, _ *node, put func(*node)) {
		if path == part && was != nil {
			put(was)
		}
	})
	return r.with(after, roots)
}

// hidden lists the parts of a step that its text does not depend on. For each
// part the step changed, the text has to differ once that part alone is as it
// was. For each value in such a part, it has to differ with another there.
func (r *Reader) hidden(before, after map[string]string, text func(before, after map[string]string) string) (missed []string, tried int) {
	want, roots := text(before, after), r.roots(after)
	r.visit(roots, r.roots(before), r.state(before), func(path string, was, is *node, put func(*node)) {
		if was != nil && same(was, is) {
			return
		}
		top := path
		slot, counted, shown := r.kept(top)
		var walk func(path string, was, is *node, put func(*node))
		walk = func(path string, was, is *node, put func(*node)) {
			if was != nil && same(was, is) || counted && path != top {
				return
			}
			check := func(how string, n *node) {
				put(n)
				tried++
				changed := r.with(after, roots)
				if counted && how != "undone" {
					put(is)
					return
				}
				if shown {
					// Such a value is counted, and has no line, where a
					// variable or an object gets it too.
					state := r.state(changed)
					locals, _ := state.locals.at("A")
					if now, ok := find(locals, slot); ok && r.takes(r.state(before), state, "A")[now.canon()] {
						put(is)
						return
					}
				}
				if text(before, changed) == want {
					missed = append(missed, path+" "+how+" "+is.text+" -> "+n.text)
				}
				put(is)
			}
			if is.kind == leaf {
				if was != nil {
					check("undone", was)
				}
				for _, other := range is.others(roots["goHeap"].keys) {
					if was == nil || !same(other, was) {
						check("set", other)
					}
				}
				return
			}
			// One entry a map gained is gone again, or one it lost is back.
			for i, key := range is.keys {
				if _, had := was.entry(key); was != nil && !had {
					check("without "+key, entries(is, slices.Delete(slices.Clone(is.keys), i, i+1), slices.Delete(slices.Clone(is.items), i, i+1)))
				}
			}
			if was != nil {
				for i, key := range was.keys {
					if _, has := is.entry(key); !has {
						check("with "+key, entries(was, append(slices.Clone(is.keys), key), append(slices.Clone(is.items), was.items[i])))
					}
				}
			}
			aligned := was != nil && was.kind == is.kind && len(was.items) == len(is.items)
			if was != nil {
				check("undone", was)
			}
			for i, item := range is.items {
				key := strconv.Itoa(i)
				var old *node
				if is.kind != tuple {
					key = is.keys[i]
				}
				if aligned {
					if is.kind == tuple {
						old = was.items[i]
					} else {
						old, _ = was.entry(key)
					}
				}
				walk(path+" "+key, old, item, func(n *node) { is.items[i] = n })
			}
		}
		walk(path, was, is, put)
	})
	return missed, tried
}

// entries builds a record or a function in the form of another.
func entries(like *node, keys []string, items []*node) *node {
	if len(keys) == 0 {
		return &node{kind: tuple}
	}
	return &node{kind: like.kind, keys: keys, items: items}
}

// others gives values of the same kind as a leaf's. For the identity of an
// object they include every other object of its kind, equal or not.
func (n *node) others(ids []string) (other []*node) {
	switch {
	case n.text == "TRUE":
		return []*node{{text: "FALSE"}}
	case n.text == "FALSE":
		return []*node{{text: "TRUE"}}
	case digits.MatchString(n.text):
		return []*node{{text: "77"}}
	case strings.HasPrefix(n.text, `"`):
		other = append(other, &node{text: `"zq"`})
		if kind, _, ok := strings.Cut(n.text, "@"); ok {
			for _, id := range ids {
				if id != n.text && strings.HasPrefix(id, kind+"@") {
					other = append(other, &node{text: id})
				}
			}
		}
	}
	return other
}
