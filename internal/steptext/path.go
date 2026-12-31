package steptext

import (
	"go/token"
	"strconv"

	"go.kenn.io/go2tla/internal/extract"
	"go.kenn.io/go2tla/internal/tla"
)

// The states around a step do not say which of its lines made a change. The
// path does: the instructions the step ran, each with what it changed. A line of
// the text follows the value it is about along the path, and names the last
// instruction that changed it. Without a path it names none.

// ran is one instruction of a step.
type ran struct {
	actor  string
	pc     int
	heap   *node
	locals []ranSlot
}

type ranSlot struct {
	extract.RanSlot
	value *node
}

// Path sets the instructions each step ran, by the number of the state after
// it. It comes before the first Step.
func (r *Reader) Path(steps map[int][]extract.Ran) {
	r.paths = map[int][]ran{}
	for n, step := range steps {
		for _, in := range step {
			one := ran{actor: in.Actor, pc: in.PC, heap: parse(in.Heap)}
			for _, slot := range in.Locals {
				one.locals = append(one.locals, ranSlot{slot, parse(slot.Value)})
			}
			r.paths[n] = append(r.paths[n], one)
		}
	}
}

// followed is the value a line is about: where the step had it at first, and
// what it is after an instruction that touched what holds it.
type followed struct {
	// at is set where the place is known without that.
	at    token.Position
	first *node
	after func(in ran) (value *node, touched bool)
}

// follow sets the value the lines do says are about.
func (s *step) follow(f followed, do func()) {
	defer func(before *followed) { s.on = before }(s.on)
	s.on = &f
	do()
}

// into goes on with a part of the value the lines so far are about.
func (s *step) into(key string, do func()) {
	if s.on == nil || s.on.after == nil {
		do()
		return
	}
	whole := *s.on
	s.follow(followed{first: part(whole.first, key), after: func(in ran) (*node, bool) {
		value, touched := whole.after(in)
		return part(value, key), touched
	}}, do)
}

// part gives an entry under a key as TLA+ writes it. A tuple has them from 1.
func part(n *node, key string) *node {
	if n != nil && n.kind == tuple {
		i, _ := strconv.Atoi(key)
		v, _ := n.nth(i)
		return v
	}
	v, _ := n.entry(key)
	return v
}

// ofObject follows what an object of the heap holds.
func (s *step) ofObject(id string) followed {
	first, _ := s.was.object(id)
	return followed{first: first, after: func(in ran) (*node, bool) { return in.heap.at(id) }}
}

// variable follows a slot of a caller. old is what it held before the step, or
// the zero value where the step entered the call.
func (s *step) variable(actor string, slot extract.Slot, old *node) followed {
	zero := parse(slot.Zero)
	return followed{first: old, after: func(in ran) (*node, bool) {
		if in.actor != actor {
			return nil, false
		}
		for _, told := range in.locals {
			if v, ok := told.of(slot); ok {
				if v == nil {
					// The call is not the one the slot is of.
					v = zero
				}
				return v, true
			}
		}
		return nil, false
	}}
}

// lastChange gives the place of the instruction that changed the value last.
func (s *step) lastChange(f followed) token.Position {
	if f.after == nil {
		return f.at
	}
	at, value := token.Position{}, f.first
	for _, in := range s.path {
		if now, touched := f.after(in); touched && !same(value, now) {
			at, value = s.p.RanAt(in.actor, in.pc), now
		}
	}
	return at
}

// givenAgain says where the step gave a variable the value it had before, which
// no state shows: a read of false, 0 or "". It has to be a value the code uses,
// in this step or a later one. The model also clears a variable when its loop or
// its block ends, and nothing reads that.
func (s *step) givenAgain(actor string, slot extract.Slot, old *node) (at token.Position, ok bool) {
	f := s.variable(actor, slot, old)
	value := old
	var given token.Position
	set := false
	for _, in := range s.path {
		if in.actor != actor {
			continue
		}
		reads, sets := s.p.Uses(actor, in.pc, slot.Key)
		if reads && set && same(value, old) {
			at, ok = given, true
		}
		now, touched := f.after(in)
		changed := touched && !same(value, now)
		if changed {
			value = now
		}
		if sets || changed {
			given, set = s.p.RanAt(actor, in.pc), true
		}
	}
	if set && slot.Live && same(value, old) {
		return given, true
	}
	return at, ok
}

// of gives what the instruction left in a slot, or nil where the slot's call is
// not there. ok says that the instruction may have written the slot.
func (t ranSlot) of(slot extract.Slot) (value *node, ok bool) {
	switch {
	case t.Key != "":
		return t.value, slot.Index == 0 && t.Key == slot.Key
	case t.Depth == 0:
		v, _ := find(t.value, slot)
		return v, true
	case t.Depth != slot.Depth || slot.Index == 0:
		return nil, false
	case t.Index == 0:
		v, _ := slotIn(t.value, slot)
		return v, true
	case t.Index != slot.Index || t.Call != callOf(slot):
		return nil, false
	}
	return t.value, true
}

// callOf writes the call a slot is of as the first of its call's sequence does.
func callOf(slot extract.Slot) string {
	return strconv.Quote(strconv.Itoa(slot.Frame) + "." + slot.Func)
}

// slotIn reads a slot in the sequence of its call, which starts with the call it
// is of.
func slotIn(frame *node, slot extract.Slot) (*node, bool) {
	if len(frame.items) == 0 || frame.items[0].text != callOf(slot) {
		return nil, false
	}
	return frame.nth(slot.Index)
}

// takesLock says what became of a sync.RWMutex in the second step of its Lock.
// The caller stood in it already, so the lock itself does not change.
func (s *step) takesLock() {
	from := s.was.pc(s.by)
	if stop, _ := s.p.StopAt(s.by, from); s.by == "" || stop.Part != 2 {
		return
	}
	_, _, fields, _ := s.p.WaitsFor(s.by, from)
	was, _, ok1 := s.awaits(s.was, s.by)
	id := s.lockedObject(s.was, s.by)
	is, ok2 := s.is.object(id)
	name := s.names[id]
	for _, field := range fields[:max(0, len(fields)-1)] {
		is, _ = is.at(field)
		if field != "v" {
			name += "." + field
		}
	}
	if !ok1 || !ok2 || is == nil || !same(was, is) {
		return
	}
	before, ok1 := s.before().rwMutex(was)
	after, ok2 := s.after().rwMutex(is)
	if ok1 && ok2 && before != after {
		s.part = locks
		s.say("%s: %s -> %s", name, before, after)
		s.part = shared
	}
}

// lockedObject gives the object that holds the lock a caller waits for.
func (r *Reader) lockedObject(in state, actor string) string {
	key, id, _, _ := r.p.WaitsFor(actor, in.pc(actor))
	if key == "" {
		return id
	}
	locals, _ := in.locals.at(actor)
	for _, slot := range r.calls(actor, in.pc(actor)) {
		if v, ok := find(locals, slot); ok && slot.Key == key {
			id, _ = tla.Unquote(v.text)
		}
	}
	return id
}
