package steptext

import (
	"fmt"
	"go/token"
	"go/types"
	"slices"
	"strconv"
	"strings"

	"go.kenn.io/go2tla/internal/extract"
	"go.kenn.io/go2tla/internal/tla"
)

// The states around a step do not say which of its lines made a change. The
// ways through it do: the instructions the step may have run, each with what it
// changed. A line of the text follows the value it is about along each way, and
// names the last instruction that changed it. Where two ways that end alike do not
// agree on that, nobody can say which it was, and the line says so. Without a way
// it names none.

// ran is one instruction of a step, from one point of it to another.
type ran struct {
	from, to int
	actor    string
	pc       int
	heap     *node
	locals   []ranSlot
}

// ways are those through a step. from has the instructions that go on from each
// point, and one has those of one way, in order. alone says that there is no other.
type ways struct {
	from  map[int][]ran
	one   []ran
	alone bool
}

type ranSlot struct {
	extract.RanSlot
	value *node
}

// Paths sets the instructions on the ways through each step, by the number of the
// state after it. It comes before the first Step.
// why says what kept the check from finding them all, or is "".
func (r *Reader) Paths(steps map[int][]extract.Ran, why string) {
	r.left.why = why
	r.paths = map[int]ways{}
	for n, step := range steps {
		all := ways{from: map[int][]ran{}}
		for _, in := range step {
			one := ran{from: in.From, to: in.To, actor: in.Actor, pc: in.PC, heap: r.parsed.parse(in.Heap)}
			for _, slot := range in.Locals {
				one.locals = append(one.locals, ranSlot{slot, r.parsed.parse(slot.Value)})
			}
			all.from[in.From] = append(all.from[in.From], one)
		}
		all.one = all.shortest()
		all.alone = len(all.one) == len(step)
		r.paths[n] = all
	}
}

func (w ways) shortest() []ran {
	came := map[int]ran{}
	for next := []int{extract.WayStart}; len(next) > 0; next = next[1:] {
		for _, in := range w.from[next[0]] {
			if _, ok := came[in.to]; !ok && in.to != extract.WayStart {
				came[in.to] = in
				next = append(next, in.to)
			}
		}
	}
	var one []ran
	for in, ok := came[extract.WayEnd]; ok; in, ok = came[in.from] {
		one = append(one, in)
	}
	slices.Reverse(one)
	return one
}

// along goes every way through the step. state is what it knows at a point, next
// works out what it knows after an instruction, and key tells two states apart. It
// gives those the ways end with, or ok false where there are too many.
func along[T any](s *step, start T, key func(T) string, next func(T, ran) T) (ends []T, ok bool) {
	type met struct {
		point int
		state T
	}
	if s.ways.alone {
		for _, in := range s.ways.one {
			start = next(start, in)
		}
		return []T{start}, true
	}
	const most = 20000
	seen := map[int]map[string]bool{}
	list := []met{{extract.WayStart, start}}
	for i := 0; i < len(list); i++ {
		if i == most {
			return nil, false
		}
		at := list[i]
		if at.point == extract.WayEnd {
			ends = append(ends, at.state)
			continue
		}
		for _, in := range s.ways.from[at.point] {
			state := next(at.state, in)
			if seen[in.to] == nil {
				seen[in.to] = map[string]bool{}
			}
			if k := key(state); !seen[in.to][k] {
				seen[in.to][k] = true
				list = append(list, met{in.to, state})
			}
		}
	}
	return ends, true
}

// followed is the value a line is about: where the step had it at first, and
// what it is after an instruction that touched what holds it.
type followed struct {
	// at is the place where no instruction changed the value. unclear says that
	// nobody can say where it is.
	at      token.Position
	unclear bool
	// actor and start are set for a variable whose call may begin in the step:
	// the caller and the instruction that enters the call. typ is the Go type of
	// the value, or nil.
	actor string
	start int
	typ   types.Type
	// whole is the object the line shows, where it shows all of one.
	whole string
	first *node
	after func(in ran) (value *node, touched bool)
	// again reports an instruction that gives the value once more, also where it
	// is the one it was. It is set for a parameter: nothing but an assignment in
	// the code gives one a value after the call did.
	again func(in ran) bool
}

func (f followed) given(in ran) bool { return f.again != nil && f.again(in) }

// begins reports the instruction that enters the call a variable is of, which is
// another one than any before it.
func (f followed) begins(in ran) bool {
	return f.start > 0 && in.pc == f.start && in.actor == f.actor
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
	return followed{actor: f.actor, start: f.start, again: f.again, first: part(f.first, key), after: func(in ran) (*node, bool) {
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
	key := strconv.Quote(id)
	return followed{first: first, after: func(in ran) (*node, bool) { return in.heap.entry(key) }}
}

// variable follows a slot of a caller. old is what it held before the step, or
// the zero value where the step entered the call.
func (s *step) variable(actor string, slot extract.Slot, old *node) followed {
	zero := parse(slot.Zero)
	var again func(in ran) bool
	if slot.Given {
		again = func(in ran) bool {
			_, sets := s.p.Uses(actor, in.pc, slot.Key)
			return sets && in.actor == actor && in.pc != slot.Start
		}
	}
	return followed{typ: slot.Type, again: again, actor: actor, start: slot.Start, first: old, after: func(in ran) (*node, bool) {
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

// entered reports that the step entered the call a slot is of, whichever way it
// went. known is false where some ways did and others did not, or where the way is
// not known and may have.
func (s *step) entered(actor string, slot extract.Slot) (entered, known bool) {
	if slot.Start < 1 {
		return false, true
	}
	if len(s.ways.one) == 0 {
		may, ok := s.mayRun[actor]
		if !ok {
			may = s.p.MayRun(actor, s.was.pc(actor), s.is.pc(actor))
			s.mayRun[actor] = may
		}
		return false, !slices.Contains(may, slot.Start)
	}
	call := followed{actor: actor, start: slot.Start}
	return s.agreed(func(entered bool, in ran) bool { return entered || call.begins(in) })
}

// agreed goes every way with one question. known is false where the answer
// depends on the way.
func (s *step) agreed(next func(bool, ran) bool) (answer, known bool) {
	ends, ok := along(s, false, strconv.FormatBool, next)
	return ok && len(ends) > 0 && ends[0], ok && len(ends) == 1
}

// used reports that the step read what it gave a slot.
func (s *step) used(actor string, slot extract.Slot) (used, known bool) {
	f := s.variable(actor, slot, nil)
	type held struct {
		value *node
		used  bool
	}
	ends, ok := along(s, held{}, func(k held) string { return strconv.FormatBool(k.used) }, func(k held, in ran) held {
		if in.actor != actor {
			return k
		}
		reads, sets := s.p.Uses(actor, in.pc, slot.Key)
		k.used = k.used || reads
		if value, touched := f.after(in); sets || touched && !same(k.value, value) {
			return held{value: value}
		}
		return k
	})
	return ok && len(ends) > 0 && ends[0].used, ok && len(ends) == 1
}

// writtenAfter reports that the step may have written to an array after it gave
// the value the lines are about. What the array holds after the step is then not
// what it held there.
func (s *step) writtenAfter(id string) bool {
	if s.final {
		return false
	}
	was, _ := s.was.object(id)
	is, _ := s.is.object(id)
	if len(s.ways.one) == 0 {
		return !same(was, is)
	}
	touched, key := false, strconv.Quote(id)
	for _, runs := range s.ways.from {
		touched = touched || slices.ContainsFunc(runs, func(in ran) bool { _, ok := in.heap.entry(key); return ok })
	}
	if !touched {
		return false
	}
	type known struct {
		value, array *node
		// at is where the value was given last.
		at      token.Position
		written bool
	}
	start := known{array: was}
	if s.on != nil {
		start.value = s.on.first
	}
	ends, ok := along(s, start, func(k known) string { return fmt.Sprint(k.at, k.written) }, func(k known, in ran) known {
		at := s.p.RanAt(in.actor, in.pc)
		if s.on != nil && s.on.after != nil {
			value, touched := s.on.after(in)
			if s.on.begins(in) {
				k = known{value: s.on.first, array: k.array, at: at}
			}
			if touched && !same(k.value, value) || s.on.given(in) {
				k = known{value: value, array: k.array, at: at}
			}
		}
		// One line of Go may give the elements after the slice.
		if array, ok := in.heap.entry(key); ok && !same(k.array, array) {
			k.array, k.written = array, k.written || !k.at.IsValid() || !sameLine(k.at, at)
		}
		return k
	})
	return !ok || slices.ContainsFunc(ends, func(k known) bool { return k.written })
}

// gave finds the line that gave an element of an array its value. It is not
// valid where the step did not.
func (s *step) gave(cell cellOf) (at token.Position, ok bool) {
	f := s.ofObject(cell.array).part(`"e"`).part(strconv.Itoa(cell.index + 1))
	places, ok := s.makers(&shown{followed: f})
	if !ok || len(places) == 0 {
		return token.Position{}, ok
	}
	return places[len(places)-1], true
}

// ending gives a value after the step. All ways end with one.
func (s *step) ending(f followed) *node {
	value := f.first
	for _, in := range s.ways.one {
		if f.begins(in) {
			value = f.first
		}
		if now, touched := f.after(in); touched {
			value = now
		}
	}
	return value
}

// shown is a value that a line shows, or a part of one. The line names what gave
// a value only where nothing gave a part of it, unless always is set.
type shown struct {
	followed
	always bool
	parts  []*shown
}

// shows finds the parts of a value that a line shows what they are after the
// step. The elements of a slice are none of them: they are in an array, which has
// lines of its own.
func (s *step) shows(f followed, t types.Type) *shown {
	all := &shown{followed: f}
	value := s.ending(f)
	if value == nil || t == nil || generic(t) || special(t) {
		return all
	}
	add := func(f followed, t types.Type) { all.parts = append(all.parts, s.shows(f, t)) }
	switch u := t.Underlying().(type) {
	case *types.Struct:
		for field := range u.Fields() {
			if _, ok := value.at(field.Name()); ok {
				add(f.part(strconv.Quote(field.Name())), field.Type())
			}
		}
	case *types.Array:
		for i := range value.items {
			add(f.part(strconv.Itoa(i+1)), u.Elem())
		}
	case *types.Map:
		// The object of a map. A value of the type only names one. A key that the
		// step deleted again is a part too: without that line the map would have it.
		keys, _, _ := value.asMap()
		for _, runs := range s.ways.from {
			for _, in := range runs {
				if had, touched := f.after(in); touched && had != nil {
					once, _, _ := had.asMap()
					keys = append(keys, once...)
				}
			}
		}
		slices.Sort(keys)
		for _, key := range slices.Compact(keys) {
			add(f.part(key), u.Elem())
		}
	case *types.Interface:
		if held, ok := value.nth(1); ok {
			name, _ := tla.Unquote(held.text)
			if of := s.p.BoxedType(name); of != nil {
				add(f.part("1"), nil)
				add(f.part("2"), of)
			}
		}
	}
	return all
}

// ofWhole is shows for an object a step made, which is all in one line.
func (s *step) ofWhole(id string) *shown {
	f, o := s.ofObject(id), s.Reader.object(id)
	key := strconv.Quote(id)
	all := &shown{always: true, followed: followed{after: func(in ran) (*node, bool) {
		_, there := in.heap.entry(key)
		return &node{text: strconv.FormatBool(there)}, there
	}}}
	switch o.Kind {
	case extract.StructObject, extract.MapObject:
		all.parts = []*shown{s.shows(f, o.Type)}
	case extract.CellObject:
		// One that holds neither is of a kind the model has a form of its own for,
		// as what sync.OnceFunc makes.
		for _, field := range []string{"v", "e"} {
			if value := s.ending(f); value != nil {
				if _, ok := value.at(field); ok {
					return s.shows(f.part(strconv.Quote(field)), o.Type)
				}
			}
		}
	case extract.ArrayObject:
		all.parts = []*shown{s.shows(f.part(`"e"`), types.NewArray(o.Type, 0))}
	}
	return all
}

// makers are the lines that gave some values, the last one last, each with the
// values it gave.
type makers []maker

type maker struct {
	at token.Position
	of []int
}

// give notes that a line gave values, and drops what gave them before. at is nil
// where a new call has them as they are at first.
func (m makers) give(at *token.Position, values []int) makers {
	var all makers
	add := func(one maker) {
		if last := len(all) - 1; last >= 0 && sameLine(all[last].at, one.at) {
			one.of = slices.Sorted(slices.Values(slices.Concat(all[last].of, one.of)))
			all = all[:last]
		}
		all = append(all, one)
	}
	for _, one := range m {
		if left := slices.DeleteFunc(slices.Clone(one.of), func(i int) bool { return slices.Contains(values, i) }); len(left) > 0 {
			add(maker{one.at, left})
		}
	}
	if at != nil {
		add(maker{*at, values})
	}
	return all
}

func (m makers) key() string {
	var b strings.Builder
	for _, one := range m {
		fmt.Fprintln(&b, one.at.Filename, one.at.Line, one.of)
	}
	return b.String()
}

func sameLine(a, b token.Position) bool { return a.Filename == b.Filename && a.Line == b.Line }

// makers finds the lines that gave a value and each part of it that a line of the
// text shows, the last one last. ok is false where the ways do not agree on them.
func (s *step) makers(of *shown) (places []token.Position, ok bool) {
	// The values, a whole before its parts.
	var values []*shown
	index := map[*shown]int{}
	var list func(of *shown)
	list = func(of *shown) {
		index[of] = len(values)
		values = append(values, of)
		for _, p := range of.parts {
			list(p)
		}
	}
	list(of)
	type known struct {
		makers
		values []*node
	}
	start := known{values: make([]*node, len(values))}
	for i, v := range values {
		start.values[i] = v.first
	}
	ends, ok := along(s, start, func(k known) string { return k.key() }, func(k known, in ran) known {
		var begun, given []int
		now := slices.Clone(k.values)
		for i, v := range values {
			if v.begins(in) {
				begun = append(begun, i)
				now[i] = v.first
			}
			value, touched := v.after(in)
			if touched && !same(now[i], value) || v.given(in) {
				given = append(given, i)
			}
			if touched {
				now[i] = value
			}
		}
		if len(begun) > 0 {
			k.makers = k.give(nil, begun)
		}
		if len(given) > 0 {
			at := s.p.RanAt(in.actor, in.pc)
			k.makers = k.give(&at, given)
		}
		return known{k.makers, now}
	})
	if !ok {
		return nil, false
	}
	for n, end := range ends {
		gave := map[int]bool{}
		for _, one := range end.makers {
			for _, i := range one.of {
				gave[i] = true
			}
		}
		counts := map[int]bool{}
		var count func(of *shown) bool
		count = func(of *shown) bool {
			part := false
			for _, p := range of.parts {
				part = count(p) || part
			}
			if i := index[of]; gave[i] && (of.always || !part) {
				counts[i], part = true, true
			}
			return part
		}
		count(of)
		var found []token.Position
		for _, one := range end.makers {
			if one.at.IsValid() && slices.ContainsFunc(one.of, func(i int) bool { return counts[i] }) {
				found = slices.DeleteFunc(found, func(p token.Position) bool { return sameLine(p, one.at) })
				found = append(found, one.at)
			}
		}
		if n > 0 && !slices.EqualFunc(places, found, sameLine) {
			return nil, false
		}
		places = found
	}
	return places, true
}

// notKnown stands where two ways through a step end alike and do not agree on
// the line.
const notKnown = "  (line not known)"

// givers finds the lines of Go that gave the value of a line, the last one last.
func (s *step) givers() (places []token.Position, known bool) {
	if s.on == nil {
		return nil, true
	}
	known = !s.on.unclear
	if s.on.after != nil {
		of := (*shown)(nil)
		if s.on.whole != "" {
			of = s.ofWhole(s.on.whole)
		} else {
			of = s.shows(*s.on, s.on.typ)
		}
		places, known = s.makers(of)
	}
	if s.on.whole != "" && known && len(places) == 0 && len(s.ways.one) > 0 {
		// Something made the object. Without a place the text would say that it
		// was the line of the step.
		known = false
	}
	if len(places) == 0 && s.on.at.IsValid() && (s.on.after == nil || len(s.ways.one) > 0) {
		places = []token.Position{s.on.at}
	}
	return places, known
}

// where names them. The step starts at the place of its header, which needs no
// second mention, and neither does a place that the line has in a name.
func (s *step) where(line string, places []token.Position, known bool) string {
	if !known {
		return notKnown
	}
	if len(places) == 0 {
		return ""
	}
	if one := places[0]; len(places) == 1 {
		text := near(one.Filename) + ":" + strconv.Itoa(one.Line)
		if names(s.header, one.Filename+":"+strconv.Itoa(one.Line)) || names(line, text) {
			return ""
		}
		return "  (" + text + ")"
	}
	return "  (" + listed(places) + ")"
}

// listed writes some lines, with the file where it is not that of the line before.
func listed(places []token.Position) string {
	var parts []string
	file := ""
	for i, p := range places {
		if i > 1 && i < len(places)-1 && len(places) > 4 {
			if i == 2 {
				parts = append(parts, "...")
			}
			continue
		}
		text := strconv.Itoa(p.Line)
		if p.Filename != file {
			file = p.Filename
			text = near(file) + ":" + text
		}
		parts = append(parts, text)
	}
	return strings.Join(parts, ", ")
}

// givenAgain says where the step gave a variable the value it had before, which
// no state shows: a read of false, 0 or "". It has to be a value the code uses,
// in this step or a later one. The model also clears a variable when its loop or
// its block ends, and nothing reads that. The place is what the line of the text
// is about.
func (s *step) givenAgain(actor string, slot extract.Slot, old *node) (at followed, ok bool) {
	f := s.variable(actor, slot, old)
	type known struct {
		value *node
		// given is where the value was set last, and read one that was read.
		set, used   bool
		given, read token.Position
	}
	ends, whole := along(s, known{value: old}, func(k known) string { return fmt.Sprint(k.set, k.used, k.given, k.read) }, func(k known, in ran) known {
		if f.begins(in) {
			k = known{value: old}
		}
		if in.actor != actor {
			return k
		}
		reads, sets := s.p.Uses(actor, in.pc, slot.Key)
		if reads && k.set && same(k.value, old) {
			k.read, k.used = k.given, true
		}
		now, touched := f.after(in)
		changed := touched && !same(k.value, now)
		if changed {
			k.value = now
		}
		if sets || changed {
			k.given, k.set = s.p.RanAt(actor, in.pc), true
		}
		return k
	})
	if !whole {
		return followed{}, false
	}
	for i, k := range ends {
		if k.set && slot.Live && same(k.value, old) {
			k.read, k.used = k.given, true
		}
		if !k.used {
			return followed{}, false
		}
		if i > 0 && !sameLine(at.at, k.read) {
			at.unclear = true
		}
		at.at = k.read
	}
	return at, len(ends) > 0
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
	// An object that holds one value has it in a field of the model's own.
	wrapped := !at.Local && s.Reader.object(s.lockedObject(s.was, s.by)).Kind != extract.StructObject
	for i, field := range at.Fields[:max(0, len(at.Fields)-1)] {
		is, _ = is.at(field)
		if i > 0 || !wrapped || field != "v" {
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

// sliceOf reads a slice: its array, and where in it the slice is.
func sliceOf(n *node) (array string, from, size int, ok bool) {
	f, ok := n.fields("a", "o", "n")
	if !ok {
		return "", 0, 0, false
	}
	array, ok = tla.Unquote(f[0].text)
	from, err1 := strconv.Atoi(f[1].text)
	size, err2 := strconv.Atoi(f[2].text)
	return array, from, size, ok && array != "" && err1 == nil && err2 == nil
}
