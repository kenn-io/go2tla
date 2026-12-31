// Package steptext writes the steps of a scenario's counterexample in the
// words of its Go code: which field, variable, element or channel a step
// changed, and from what to what.
//
// It never leaves a change out and never guesses. A value it cannot show in
// Go is shown as the checker prints it. So are two values that differ and
// would read the same.
package steptext

import (
	"fmt"
	"go/types"
	"maps"
	"slices"
	"strconv"
	"strings"

	"go.kenn.io/go2tla/internal/extract"
	"go.kenn.io/go2tla/internal/tla"
)

// Program says what the parts of a state stand for. An *extract.Program does.
type Program interface {
	Slots(actor string, pc int) []extract.Slot
	Object(id string) (extract.Object, bool)
	BoxedType(tag string) types.Type
	TypeName(tag string) string
	Caller(actor string) bool
	FuncName(name string) string
}

// Reader writes the steps of one counterexample.
type Reader struct {
	p        Program
	readable func(string) string
	names    map[string]string
	slots    map[at][]extract.Slot
}

// at is a caller at a program counter.
type at struct {
	actor string
	pc    int
}

func (r *Reader) calls(actor string, pc int) []extract.Slot {
	slots, ok := r.slots[at{actor, pc}]
	if !ok {
		slots = r.p.Slots(actor, pc)
		r.slots[at{actor, pc}] = slots
	}
	return slots
}

// indent sets off what a step changed from the line of the step itself.
const indent = "\n          "

// New reads a counterexample's states, so that an object has one name through
// all of its steps. readable writes the times and the large integers in the
// checker's text of one value.
func New(p Program, states []map[string]string, readable func(string) string) *Reader {
	r := &Reader{p: p, readable: readable, names: map[string]string{}, slots: map[at][]extract.Slot{}}
	r.name(states)
	return r
}

// Step gives the line of a step, and under it a line for each change.
func (r *Reader) Step(line string, before, after map[string]string) string {
	if before == nil {
		return line
	}
	return strings.Join(append([]string{line}, r.Changes(before, after)...), indent)
}

// Changes lists what differs between two states.
func (r *Reader) Changes(before, after map[string]string) []string {
	s := r.step(before, after)
	for _, name := range slices.Sorted(maps.Keys(after)) {
		old, known := before[name]
		if known && old == after[name] {
			continue
		}
		switch name {
		case "goHeap":
			s.heap()
		case "goLocals":
		case "goPC", "goAlloc", "goRanged", "goStop", "goFatal":
			// Where a caller is follows below, and why a run stopped is the
			// result itself. The others only serve the model.
		case "goWake":
			s.wakes(parse(old), parse(after[name]))
		default:
			s.add(name, nil, parse(old), parse(after[name]))
		}
	}
	s.locals()
	s.arrays()
	return s.lines
}

// Final lists what each object holds in a state.
func (r *Reader) Final(state map[string]string) []string {
	s := r.step(nil, state)
	var lines []string
	for i, id := range s.is.heap.keys {
		if name, _ := tla.Unquote(id); name != clock {
			lines = append(lines, s.whole(name, s.is.heap.items[i]))
		}
	}
	slices.Sort(lines)
	return lines
}

// clock is the entry of the heap that holds what the model knows of the
// machine's clock. It is no object of the program.
const clock = "goClock"

// state is one state of the checker, parsed.
type state struct{ heap, locals, pcs *node }

func (r *Reader) state(text map[string]string) state {
	return state{heap: parse(text["goHeap"]), locals: parse(text["goLocals"]), pcs: parse(text["goPC"])}
}

func (s state) object(id string) (*node, bool) { return s.heap.at(id) }

func (s state) pc(actor string) int {
	n, ok := s.pcs.at(actor)
	if !ok {
		return -1
	}
	pc, err := strconv.Atoi(n.text)
	if err != nil {
		return -1
	}
	return pc
}

// name gives each object the shortest name that no other object of the run
// has: its type or its variable, that with its number, that with the place
// that makes it, or all of its identity.
func (r *Reader) name(states []map[string]string) {
	var ids []string
	met := map[string]bool{}
	for _, text := range states {
		for _, key := range parse(text["goHeap"]).keys {
			if id, ok := tla.Unquote(key); ok && !met[id] {
				met[id] = true
				ids = append(ids, id)
			}
		}
	}
	choices := map[string][]string{}
	count := map[string]int{}
	for _, id := range ids {
		choices[id] = r.choices(id)
		for _, name := range choices[id] {
			count[name]++
		}
	}
	for _, id := range ids {
		r.names[id] = id
		for _, name := range choices[id] {
			if count[name] == 1 {
				r.names[id] = name
				break
			}
		}
	}
	// A field that lives in an object of its own is named after the object
	// it is a field of.
	for _, id := range ids {
		if owner, field, ok := r.owner(id); ok {
			r.names[id] = r.names[owner] + "." + field
		}
	}
}

func (r *Reader) choices(id string) []string {
	o, ok := r.p.Object(id)
	if !ok {
		if name, ok := extract.GlobalName(id); ok {
			return []string{name, id}
		}
		if name, ok := extract.Sentinel(id); ok {
			return []string{name, id}
		}
		return []string{id}
	}
	if o.Number == "" {
		return []string{o.Name, id}
	}
	numbered := o.Name + "#" + o.Number
	_, made, _ := strings.Cut(id, "@")
	if o.Kind == extract.MapObject || o.Kind == extract.ArrayObject || o.Kind == extract.ChanObject {
		return []string{numbered, o.Name + "@" + made, id}
	}
	place, _, _ := strings.Cut(made, "#")
	return []string{o.Name, numbered, o.Name + "@" + place, o.Name + "@" + made, id}
}

// owner finds the object whose field lives in the object id.
func (r *Reader) owner(id string) (owner, field string, ok bool) {
	at := strings.LastIndex(id, "/")
	if at < 0 {
		return "", "", false
	}
	owner = id[:at]
	if _, known := r.names[owner]; !known {
		return "", "", false
	}
	return owner, id[at+1:], true
}

// object says what an object holds, a field's own object included.
func (r *Reader) object(id string) extract.Object {
	if o, ok := r.p.Object(id); ok {
		if o.Kind == extract.StructObject && special(o.Type) {
			o.Kind = extract.CellObject
		}
		return o
	}
	if owner, path, ok := r.owner(id); ok {
		t := r.object(owner).Type
		for _, field := range strings.Split(path, ".") {
			t = fieldType(t, field)
		}
		if t == nil {
			return extract.Object{}
		}
		if structType(t) != nil && !special(t) {
			return extract.Object{Kind: extract.StructObject, Type: t}
		}
		return extract.Object{Kind: extract.CellObject, Type: t}
	}
	return extract.Object{}
}

// step gathers the changes of one step.
type step struct {
	*Reader
	was, is state
	lines   []string
	// shown holds the elements of arrays that the lines so far show as they
	// are after the step, and left those they show as they were before it.
	shown, left map[cellOf]bool
	// fresh lists the arrays the step made, and written the elements of
	// others it changed.
	fresh   []string
	written []element
	// seen keeps the references of a state, by its text.
	seen map[string]map[string][]reference
}

// cellOf is one element of an array of the heap.
type cellOf struct {
	array string
	index int
}

type element struct {
	array string
	index int
	typ   types.Type
	// was is nil for an element the array did not have.
	was, is *node
}

func (r *Reader) step(before, after map[string]string) *step {
	return &step{Reader: r, was: r.state(before), is: r.state(after), shown: map[cellOf]bool{}, left: map[cellOf]bool{}}
}

func (s *step) say(format string, args ...any) {
	s.lines = append(s.lines, fmt.Sprintf(format, args...))
}

// add compares two values part by part, and says each that differs.
func (s *step) add(path string, t types.Type, was, is *node) {
	if same(was, is) {
		return
	}
	if st := structType(t); st != nil && !special(t) && len(was.keys) > 0 && len(was.keys) == len(is.keys) {
		if s.addFields(path, st, was, is) {
			return
		}
	}
	if a := arrayType(t); a != nil && was.kind == tuple && is.kind == tuple && len(was.items) == len(is.items) {
		for i := range is.items {
			s.add(fmt.Sprintf("%s[%d]", path, i), a.Elem(), was.items[i], is.items[i])
		}
		return
	}
	moved := s.moved(t, was, is)
	before, after := s.pair(t, was, is, moved != "")
	s.say("%s: %s -> %s%s", path, before, after, moved)
}

// addFields says which fields differ, in the order the struct has them. It
// says nothing where the value has a field the struct does not.
func (s *step) addFields(path string, st *types.Struct, was, is *node) bool {
	type pair struct {
		f       *types.Var
		was, is *node
	}
	var pairs []pair
	for f := range st.Fields() {
		a, ok1 := was.at(f.Name())
		b, ok2 := is.at(f.Name())
		if ok1 && ok2 {
			pairs = append(pairs, pair{f, a, b})
		}
	}
	if len(pairs) != len(is.keys) {
		return false
	}
	for _, p := range pairs {
		s.add(path+"."+p.f.Name(), p.f.Type(), p.was, p.is)
	}
	return true
}

// pair writes two values that differ, so that the text differs too, unless
// what follows them says how they differ.
func (s *step) pair(t types.Type, was, is *node, said bool) (string, string) {
	_, plain := under[*types.Slice](t)
	old, now := s.before(), s.after()
	// What a slice itself is part of, moved says.
	old.plain, now.plain = plain, plain
	// The elements count as shown only where this text is the one used.
	old.shown, now.shown = map[cellOf]bool{}, map[cellOf]bool{}
	before, after := old.value(was, t), now.value(is, t)
	if before != after || said {
		maps.Copy(s.left, old.shown)
		maps.Copy(s.shown, now.shown)
		return before, after
	}
	if before, after = s.readable(was.text), s.readable(is.text); before != after {
		return before, after
	}
	return was.text, is.text
}

// moved says which array a slice is now a part of, where that changed and the
// array is not one the step made for it alone.
func (s *step) moved(t types.Type, was, is *node) string {
	if _, ok := under[*types.Slice](t); !ok {
		return ""
	}
	a, ok1 := was.fields("a", "o", "n")
	b, ok2 := is.fields("a", "o", "n")
	switch {
	case !ok1 || !ok2 || b[0].text == `""` || a[0].text == b[0].text && a[1].text == b[1].text:
		return ""
	case a[0].text == `""`:
		return s.after().of(b[0], b[1], b[2])
	}
	return " (" + s.part(a[0], a[1]) + " -> " + s.part(b[0], b[1]) + ")"
}

// part names the part of an array that a slice starts at.
func (r *Reader) part(array, from *node) string {
	if from.text == "0" {
		return r.reference(array)
	}
	return r.reference(array) + " from element " + from.text
}

// before and after write values of the state on either side of the step.
func (s *step) before() *writer {
	return &writer{Reader: s.Reader, heap: s.was, shown: s.left}
}

func (s *step) after() *writer {
	return &writer{Reader: s.Reader, heap: s.is, shown: s.shown, own: s.owned}
}

// owned reports an array the step made that one slice alone has, all of it.
// Which array a slice has matters once another has it too, or once the array
// has a line of its own.
func (s *step) owned(array, size string) bool {
	n, ok := s.is.object(array)
	if _, old := s.was.object(array); old || !ok || len(s.places(s.is)[array]) != 1 {
		return false
	}
	parts, ok := n.fields("e", "c")
	return ok && size == strconv.Itoa(len(parts[0].items)) && capacity(parts) == ""
}

func (r *Reader) reference(id *node) string {
	if name, ok := tla.Unquote(id.text); ok && r.names[name] != "" {
		return r.names[name]
	}
	return id.text
}

// heap says what the step made and what it changed in the objects there are.
func (s *step) heap() {
	for i, key := range s.is.heap.keys {
		id, ok := tla.Unquote(key)
		if !ok || id == clock {
			continue
		}
		is := s.is.heap.items[i]
		was, old := s.was.object(id)
		o := s.object(id)
		switch {
		case old && same(was, is):
		case !old && o.Kind == extract.ArrayObject:
			s.fresh = append(s.fresh, id)
		case !old:
			s.say("new %s", s.whole(id, is))
		default:
			s.change(id, o, was, is)
		}
	}
	for _, key := range s.was.heap.keys {
		if _, ok := s.is.heap.entry(key); !ok {
			s.say("%s is gone", s.reference(&node{text: key}))
		}
	}
}

// change says what differs in one object.
func (s *step) change(id string, o extract.Object, was, is *node) {
	name := s.names[id]
	switch o.Kind {
	case extract.StructObject:
		s.add(name, o.Type, was, is)
		return
	case extract.CellObject:
		a, b := cell(was), cell(is)
		if a != nil && b != nil {
			s.add(name, o.Type, a, b)
			return
		}
		if arrayType(o.Type) != nil {
			a, ok1 := was.fields("e", "c")
			b, ok2 := is.fields("e", "c")
			if ok1 && ok2 && same(a[1], b[1]) {
				s.add(name, o.Type, a[0], b[0])
				return
			}
		}
	case extract.MapObject:
		if s.changeMap(id, o.Type, was, is) {
			return
		}
	case extract.ChanObject:
		if s.changeChan(id, o.Type, was, is) {
			return
		}
	case extract.ArrayObject:
		a, ok1 := was.fields("e", "c")
		b, ok2 := is.fields("e", "c")
		if ok1 && ok2 && a[0].kind == tuple && b[0].kind == tuple && len(a[0].items) <= len(b[0].items) && same(a[1], b[1]) {
			for i, item := range b[0].items {
				var old *node
				if i < len(a[0].items) {
					old = a[0].items[i]
				}
				if !same(old, item) {
					s.written = append(s.written, element{id, i, o.Type, old, item})
				}
			}
			return
		}
	default:
		// An object of the model's own keeps its fields apart, and a package
		// variable's cell holds one value.
		if a, b := cell(was), cell(is); a != nil && b != nil {
			s.add(name, nil, a, b)
			return
		}
		if len(was.keys) > 0 && was.kind == is.kind && slices.Equal(slices.Sorted(slices.Values(was.keys)), slices.Sorted(slices.Values(is.keys))) {
			for i, key := range is.keys {
				field, ok := tla.Unquote(key)
				if !ok {
					field = key
				}
				before, _ := was.entry(key)
				s.add(name+"."+field, nil, before, is.items[i])
			}
			return
		}
	}
	s.add(name, nil, was, is)
}

// cell gives the one value of an object that holds one.
func cell(n *node) *node {
	if v, ok := n.fields("v"); ok {
		return v[0]
	}
	return nil
}

func (s *step) changeMap(id string, t types.Type, was, is *node) bool {
	m, ok := under[*types.Map](t)
	if !ok {
		return false
	}
	oldKeys, old, ok1 := was.asMap()
	keys, items, ok2 := is.asMap()
	if !ok1 || !ok2 {
		return false
	}
	name := s.held(id)
	at := func(key string) string {
		return name + "[" + s.after().value(parse(key), m.Key()) + "]"
	}
	for i, key := range keys {
		if j := slices.Index(oldKeys, key); j >= 0 {
			s.add(at(key), m.Elem(), old[j], items[i])
		} else {
			s.say("%s = %s", at(key), s.after().value(items[i], m.Elem()))
		}
	}
	for j, key := range oldKeys {
		if !slices.Contains(keys, key) {
			s.say("%s deleted, was %s", at(key), s.before().value(old[j], m.Elem()))
		}
	}
	return true
}

func (s *step) changeChan(id string, t types.Type, was, is *node) bool {
	c, ok := under[*types.Chan](t)
	a, ok1 := was.fields("buf", "cap", "closed", "rq", "sq")
	b, ok2 := is.fields("buf", "cap", "closed", "rq", "sq")
	if !ok || !ok1 || !ok2 {
		return false
	}
	name := s.held(id)
	list := types.NewSlice(c.Elem())
	for i, part := range []string{"buffer", "capacity", "closed", "receivers waiting", "senders waiting"} {
		if same(a[i], b[i]) {
			continue
		}
		before := s.before().queue(part, a[i], list)
		after := s.after().queue(part, b[i], list)
		if before == after {
			before, after = a[i].text, b[i].text
		}
		s.say("%s %s: %s -> %s", name, part, before, after)
	}
	return true
}

// wakes says what a channel operation left for a caller that waits, in the
// checker's text: which case went ahead, and with what.
func (s *step) wakes(was, is *node) {
	for i, key := range is.keys {
		old, ok := was.entry(key)
		if !ok {
			old = &node{text: "<<>>"}
		}
		if actor, ok := tla.Unquote(key); ok && !same(old, is.items[i]) {
			s.say("%s woken with: %s -> %s", actor, s.readable(old.text), s.readable(is.items[i].text))
		}
	}
}

// find reads a slot in a caller's locals.
func find(locals *node, slot extract.Slot) (*node, bool) {
	if slot.Index == 0 {
		return locals.at(slot.Key)
	}
	// Each call's sequence starts with the call it is of.
	frame, ok := locals.nth(slot.Depth)
	if !ok || len(frame.items) == 0 || frame.items[0].text != strconv.Quote(strconv.Itoa(slot.Frame)+"."+slot.Func) {
		return nil, false
	}
	return frame.nth(slot.Index)
}

// locals says what changed in the calls each caller is in. The variables of a
// call that has returned are gone, and a caller that has returned is in none.
func (s *step) locals() {
	for _, key := range s.is.pcs.keys {
		actor, ok := tla.Unquote(key)
		if !ok {
			continue
		}
		from, to := s.was.pc(actor), s.is.pc(actor)
		if to == 0 && from != 0 {
			s.say("%s returns", actor)
		}
		is, _ := s.is.locals.at(actor)
		was, _ := s.was.locals.at(actor)
		if to < 1 || is == nil {
			continue
		}
		// A caller at 1 has not begun. A goroutine at 1 has what the go
		// statement gave it.
		live := map[int]bool{}
		if from > 1 || from == 1 && !s.p.Caller(actor) {
			for _, slot := range s.calls(actor, from) {
				live[slot.Frame] = true
			}
		}
		if to == 1 && s.p.Caller(actor) {
			continue
		}
		slots := s.calls(actor, to)
		for i, slot := range slots {
			if !live[slot.Frame] && (i == 0 || slots[i-1].Frame != slot.Frame) {
				s.enter(actor, is, slots[i:])
			}
			now, ok := find(is, slot)
			if !ok {
				s.say("%s's locals: %s -> %s", actor, text(was), s.readable(is.text))
				break
			}
			old := s.earlier(slot, live[slot.Frame], was)
			_, certain := s.passed(slot, now)
			switch {
			case !live[slot.Frame] && slot.Given && slot.Var != "":
				// The line of the call has the value, or the name alone. Then
				// what the parameter holds now has a line of its own.
				if !certain && !slot.Place {
					s.say("%s's %s is %s", actor, slot.Var, s.slotValue(slot, now, s.after()))
				}
				continue
			case slot.Part != "" && certain && s.arms(slot, slots, live[slot.Frame], was, is):
				continue
			}
			s.local(actor, slot, old, now, func() string { return s.kept(slot, slots, is) })
		}
	}
}

// earlier gives what a slot held before the step. A call that is new started
// with zero values.
func (s *step) earlier(slot extract.Slot, live bool, was *node) *node {
	if live || slot.Index == 0 {
		if n, ok := find(was, slot); ok {
			return n
		}
	}
	return parse(slot.Zero)
}

func text(n *node) string {
	if n == nil {
		return "nothing"
	}
	return n.text
}

// passed gives the value a call was given, where that is certain. The state is
// the one after the step, so a parameter the function assigns may hold a later
// value, and a slice may have later elements.
func (s *step) passed(slot extract.Slot, v *node) (string, bool) {
	if slot.Given && !slot.Passed {
		return "", false
	}
	w := s.after()
	w.shown, w.contents = map[cellOf]bool{}, new(bool)
	value := s.slotValue(slot, v, w)
	return value, !*w.contents
}

// enter says which call a caller is now in, with what it was given.
func (s *step) enter(actor string, locals *node, slots []extract.Slot) {
	var given []string
	for _, slot := range slots {
		if slot.Frame != slots[0].Frame {
			break
		}
		if !slot.Given || slot.Var == "" {
			continue
		}
		v, ok := find(locals, slot)
		if !ok {
			continue
		}
		name := slot.Name
		if value, ok := s.passed(slot, v); ok {
			name += ": " + value
		}
		given = append(given, name)
	}
	s.say("%s enters %s(%s)", actor, slots[0].Func, strings.Join(given, ", "))
}

func (s *step) slotValue(slot extract.Slot, v *node, w *writer) string {
	t := slot.Type
	if slot.Shared {
		// The variable lives in an object, whose changes are its own.
		if id, ok := tla.Unquote(v.text); ok && s.names[id] != "" {
			return s.names[id]
		}
		t = nil
	}
	return w.value(v, t)
}

// kept lists the values a deferred call keeps from its defer statement.
func (s *step) kept(armed extract.Slot, slots []extract.Slot, locals *node) string {
	var parts []string
	for _, slot := range slots {
		if slot.Part == "" || slot.Armed != armed.Key {
			continue
		}
		if v, ok := find(locals, slot); ok {
			part := slot.Part
			if value, ok := s.passed(slot, v); ok {
				part += " = " + value
			}
			parts = append(parts, part)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return " with " + strings.Join(parts, ", ")
}

// arms reports whether the step ran the defer statement that keeps slot, whose
// line then has what it keeps.
func (s *step) arms(slot extract.Slot, slots []extract.Slot, live bool, was, is *node) bool {
	i := slices.IndexFunc(slots, func(other extract.Slot) bool { return other.Key == slot.Armed })
	if i < 0 {
		return false
	}
	now, ok := find(is, slots[i])
	return ok && now.text == "TRUE" && s.earlier(slots[i], live, was).text != "TRUE"
}

func (s *step) local(actor string, slot extract.Slot, was, is *node, kept func() string) {
	if same(was, is) {
		return
	}
	switch {
	case slot.Defers != "" && slot.Part == "":
		if is.text == "TRUE" {
			s.say("%s defers %s%s", actor, slot.Defers, kept())
		} else {
			s.say("%s has run the deferred %s", actor, slot.Defers)
		}
	case slot.Shared:
		before, after := s.slotValue(slot, was, s.before()), s.slotValue(slot, is, s.after())
		if before == `""` {
			s.say("%s's %s is %s", actor, slot.Var, after)
			return
		}
		s.say("%s's %s: %s -> %s", actor, slot.Var, before, after)
	case slot.Var != "":
		s.add(actor+"'s "+slot.Var, slot.Type, was, is)
	case slot.Part != "":
		s.add(actor+" keeps for a deferred call "+slot.Part, slot.Type, was, is)
	case slot.Live:
		// The model's own slot: the value of an expression whose statement a
		// synchronization point cuts in two, or a result on its way.
		if slot.Type == nil && was.text == `""` {
			s.say("%s holds %s = %s", actor, slot.Key, s.after().value(is, nil))
			return
		}
		s.add(actor+" holds "+slot.Key, slot.Type, was, is)
	}
}

// arrays says what changed in arrays, last: a slice that is itself shown shows
// its elements.
func (s *step) arrays() {
	for _, id := range s.fresh {
		is, _ := s.is.object(id)
		parts, ok := is.fields("e", "c")
		all := ok && parts[0].kind == tuple
		if all {
			for i := range parts[0].items {
				all = all && s.shown[cellOf{id, i}]
			}
			all = all && capacity(parts) == ""
		}
		if !all {
			s.say("new %s", s.whole(id, is))
		}
	}
	for _, e := range s.written {
		if at := (cellOf{e.array, e.index}); s.shown[at] && (s.left[at] || e.was == nil) {
			// The line of a slice shows what the element was and is.
			continue
		}
		path := s.holder(e.array, e.index, s.is)
		if path == "" || path != s.holder(e.array, e.index, s.was) {
			path = fmt.Sprintf("%s[%d]", s.names[e.array], e.index)
		}
		if e.was == nil {
			s.say("%s = %s", path, s.after().value(e.is, e.typ))
			continue
		}
		s.add(path, e.typ, e.was, e.is)
	}
}

// capacity says how long an array is where its elements do not, given its
// elements and its capacity. The model holds the elements a slice has had so
// far, and -1 for a capacity Go does not fix.
func capacity(parts []*node) string {
	if c := parts[1].text; c != "-1" && c != strconv.Itoa(len(parts[0].items)) {
		return " with capacity " + c
	}
	return ""
}

// whole writes an object with everything it holds.
func (s *step) whole(id string, n *node) string {
	o := s.object(id)
	name := s.names[id]
	w := s.after()
	switch o.Kind {
	case extract.StructObject:
		return name + " " + w.value(n, o.Type)
	case extract.CellObject:
		if v := cell(n); v != nil {
			return name + " = " + w.value(v, o.Type)
		}
		if parts, ok := n.fields("e", "c"); ok && arrayType(o.Type) != nil {
			return name + " = " + w.value(parts[0], o.Type) + capacity(parts)
		}
	case extract.MapObject:
		if m, ok := under[*types.Map](o.Type); ok {
			if keys, items, ok := n.asMap(); ok {
				parts := make([]string, len(keys))
				for i, key := range keys {
					parts[i] = w.value(parse(key), m.Key()) + ": " + w.value(items[i], m.Elem())
				}
				return name + " {" + strings.Join(parts, ", ") + "}"
			}
		}
	case extract.ArrayObject:
		if parts, ok := n.fields("e", "c"); ok && parts[0].kind == tuple {
			return name + " " + w.list(parts[0].items, o.Type) + capacity(parts)
		}
	case extract.ChanObject:
		if c, ok := under[*types.Chan](o.Type); ok {
			if f, ok := n.fields("buf", "cap", "closed", "rq", "sq"); ok {
				list := types.NewSlice(c.Elem())
				var parts []string
				for i, part := range []string{"buffer", "capacity", "closed", "receivers waiting", "senders waiting"} {
					if text := w.queue(part, f[i], list); text != "[]" && text != "false" || i == 0 {
						parts = append(parts, part+": "+text)
					}
				}
				return name + " {" + strings.Join(parts, ", ") + "}"
			}
		}
	case extract.ErrorObject:
		if text, ok := w.failure(n); ok {
			return name + " " + text
		}
	default:
		if v := cell(n); v != nil {
			return name + " = " + w.value(v, nil)
		}
	}
	return name + " " + s.readable(n.text)
}
