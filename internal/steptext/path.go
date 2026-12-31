package steptext

import (
	"go/token"
	"go/types"
	"maps"
	"slices"
	"strconv"
	"strings"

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
	at token.Position
	// from is where in the path to start, which for a variable is where its
	// call began. typ is the Go type of the value, or nil.
	from int
	typ  types.Type
	// whole is the object the line shows, where it shows all of one.
	whole string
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
	s.follow(s.on.part(key), do)
}

// part follows a part of a value.
func (f followed) part(key string) followed {
	return followed{from: f.from, first: part(f.first, key), after: func(in ran) (*node, bool) {
		value, touched := f.after(in)
		return part(value, key), touched
	}}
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
	return followed{typ: slot.Type, from: max(0, s.entered(actor, slot)), first: old, after: func(in ran) (*node, bool) {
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

// entered gives the last instruction of the step that entered the call a slot is
// of, or -1.
func (s *step) entered(actor string, slot extract.Slot) int {
	for i := len(s.path) - 1; i >= 0 && slot.Start > 0; i-- {
		if s.path[i].actor == actor && s.path[i].pc == slot.Start {
			return i
		}
	}
	return -1
}

// last gives the instruction that changed a value last, or -1, and the value
// after the step.
func (s *step) last(f followed) (at int, value *node) {
	at, value = -1, f.first
	for i := f.from; i < len(s.path); i++ {
		if now, touched := f.after(s.path[i]); touched && !same(value, now) {
			at, value = i, now
		}
	}
	return at, value
}

// makers finds the instructions that gave a value and each part of it that a
// line shows what it is after the step. A line shows the elements of a slice as
// a part of it, and one instruction may have set the slice and others those.
func (s *step) makers(f followed, t types.Type, depth int, found map[int]bool) {
	at, value := s.last(f)
	before := len(found)
	if value != nil && depth < 5 && t != nil && !generic(t) && !special(t) {
		switch u := t.Underlying().(type) {
		case *types.Slice:
			if at >= 0 {
				found[at] = true
			}
			a, ok := value.fields("a", "o", "n")
			if !ok {
				return
			}
			id, _ := tla.Unquote(a[0].text)
			from, _ := strconv.Atoi(a[1].text)
			size, _ := strconv.Atoi(a[2].text)
			elements := s.ofObject(id).part(`"e"`)
			for i := range size {
				s.makers(elements.part(strconv.Itoa(from+i+1)), u.Elem(), depth+1, found)
			}
			return
		case *types.Struct:
			for field := range u.Fields() {
				if _, ok := value.at(field.Name()); ok {
					s.makers(f.part(strconv.Quote(field.Name())), field.Type(), depth+1, found)
				}
			}
		case *types.Array:
			for i := range value.items {
				s.makers(f.part(strconv.Itoa(i+1)), u.Elem(), depth+1, found)
			}
		case *types.Map:
			// The object of a map. A value of the type only names one.
			keys, _, _ := value.asMap()
			for _, key := range keys {
				s.makers(f.part(key), u.Elem(), depth+1, found)
			}
		case *types.Interface:
			if held, ok := value.nth(1); ok {
				name, _ := tla.Unquote(held.text)
				if of := s.p.BoxedType(name); of != nil {
					s.makers(f.part("1"), nil, depth+1, found)
					s.makers(f.part("2"), of, depth+1, found)
				}
			}
		}
	}
	if at >= 0 && len(found) == before {
		found[at] = true
	}
}

// ofWhole finds them for an object a step made, which is all in one line.
func (s *step) ofWhole(id string, found map[int]bool) {
	f, o := s.ofObject(id), s.Reader.object(id)
	made, _ := s.last(followed{first: f.first, after: func(in ran) (*node, bool) {
		_, there := in.heap.at(id)
		return &node{text: strconv.FormatBool(there)}, there
	}})
	if made >= 0 {
		found[made] = true
	}
	switch o.Kind {
	case extract.StructObject, extract.MapObject:
		s.makers(f, o.Type, 0, found)
	case extract.CellObject:
		delete(found, made)
		s.makers(f.part(`"v"`), o.Type, 0, found)
	case extract.ArrayObject:
		s.makers(f.part(`"e"`), types.NewArray(o.Type, 0), 0, found)
	}
}

// where names the lines of Go that gave the value of a line, the last one last.
// The step starts at the place of its header, which needs no second mention, and
// neither does a place that the line has in a name.
func (s *step) where(line string) string {
	if s.on == nil {
		return ""
	}
	places := []token.Position{s.on.at}
	if s.on.after != nil {
		found := map[int]bool{}
		if s.on.whole != "" {
			s.ofWhole(s.on.whole, found)
		} else {
			s.makers(*s.on, s.on.typ, 0, found)
		}
		places = nil
		for _, i := range slices.Sorted(maps.Keys(found)) {
			at := s.p.RanAt(s.path[i].actor, s.path[i].pc)
			places = slices.DeleteFunc(places, func(p token.Position) bool { return p.Filename == at.Filename && p.Line == at.Line })
			places = append(places, at)
		}
	}
	places = slices.DeleteFunc(places, func(p token.Position) bool { return !p.IsValid() })
	if len(places) == 0 {
		return ""
	}
	if one := places[0]; len(places) == 1 {
		text := near(one.Filename) + ":" + strconv.Itoa(one.Line)
		if strings.Contains(s.header, one.Filename+":"+strconv.Itoa(one.Line)+":") || names(line, text) {
			return ""
		}
		return "  (" + text + ")"
	}
	var parts []string
	for i, p := range places {
		if i > 1 && i < len(places)-1 && len(places) > 4 {
			if i == 2 {
				parts = append(parts, "...")
			}
			continue
		}
		text := strconv.Itoa(p.Line)
		if i == 0 || p.Filename != places[i-1].Filename || len(parts) > 0 && parts[len(parts)-1] == "..." && p.Filename != places[0].Filename {
			text = near(p.Filename) + ":" + text
		}
		parts = append(parts, text)
	}
	return "  (" + strings.Join(parts, ", ") + ")"
}

// givenAgain says where the step gave a variable the value it had before, which
// no state shows: a read of false, 0 or "". It has to be a value the code uses,
// in this step or a later one. The model also clears a variable when its loop or
// its block ends, and nothing reads that.
func (s *step) givenAgain(actor string, slot extract.Slot, old *node) (at token.Position, ok bool) {
	f := s.variable(actor, slot, old)
	value := old
	begin := f.from
	var given token.Position
	set := false
	for _, in := range s.path[begin:] {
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
	at, _ := s.p.WaitsFor(s.by, from)
	was, _, ok1 := s.awaits(s.was, s.by)
	var is *node
	var name string
	ok2 := false
	if at.Local {
		is, ok2 = s.slotOf(s.is, s.by, at.Slot)
		for _, slot := range s.calls(s.by, from) {
			if slot.Key == at.Slot {
				name = s.by + "'s " + slot.Var
			}
		}
	} else {
		id := s.lockedObject(s.was, s.by)
		is, ok2 = s.is.object(id)
		name = s.names[id]
	}
	for _, field := range at.Fields[:max(0, len(at.Fields)-1)] {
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
	at, _ := r.p.WaitsFor(actor, in.pc(actor))
	if at.Slot == "" {
		return at.Object
	}
	v, ok := r.slotOf(in, actor, at.Slot)
	if !ok {
		return ""
	}
	id, _ := tla.Unquote(v.text)
	return id
}
