// Package steptext writes the steps of a scenario's counterexample in the
// words of its Go code: which field, variable, element or channel a step
// changed, and from what to what.
//
// It never leaves a change of the program out and never guesses. A value it
// cannot show in Go is shown as the checker prints it. So are two values that
// differ and would read the same. A value of the model's own that the program
// gets too, or that only serves an expression, is counted and not shown.
package steptext

import (
	"fmt"
	"go/token"
	"go/types"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"go.kenn.io/go2tla/internal/extract"
	"go.kenn.io/go2tla/internal/tla"
)

// Program says what the parts of a state stand for. An *extract.Program does.
type Program interface {
	Slots(actor string, pc int) []extract.Slot
	Object(id string) (extract.Object, bool)
	BoxedType(name string) types.Type
	Caller(actor string) bool
	FuncName(name string) string
	StopAt(actor string, pc int) (extract.Stop, bool)
	RanAt(actor string, pc int) token.Position
	Uses(actor string, pc int, key string) (reads, sets bool)
	MayRun(actor string, from, to int) []int
	WaitsFor(actor string, pc int) (extract.LockPlace, bool)
	Variable(name string) string
}

// Reader writes the steps of one counterexample.
type Reader struct {
	p        Program
	readable func(string) string
	names    map[string]string
	slots    map[at][]extract.Slot
	states   []state
	parsed   parsed
	// paths has the ways through each step, where the checker told them.
	paths map[int]ways
	// ran names the caller whose step led to each state, where it is one.
	ran  []string
	left leftOut
}

// leftOut counts the values of the model's own that the steps do not show.
type leftOut struct {
	// working only serves an expression or a loop.
	working int
	// untraced counts the steps whose instructions the checker did not tell.
	untraced int
	// why says what kept the check from following them, where it knows.
	why string
	// unprinted is set where nobody asked for the lines yet.
	unprinted bool
}

// The parts of the model's own objects, as the checker writes their names.
var valueKey, elementsKey = strconv.Quote(extract.CellValue), strconv.Quote(extract.ArrayElements)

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
	r := &Reader{p: p, readable: readable, names: map[string]string{}, slots: map[at][]extract.Slot{}, parsed: parsed{}}
	for _, text := range states {
		r.states = append(r.states, r.state(text))
	}
	r.name(r.states)
	return r
}

// Ran sets the caller whose step led to each state, or "" for a step that is
// no one caller's. It comes before the first Step.
func (r *Reader) Ran(actors []string) { r.ran = actors }

// Unprinted has the text say that the lines of Go are in the printed one.
func (r *Reader) Unprinted() { r.left.unprinted = true }

// Followed reports that the text has the way through every step.
func (r *Reader) Followed() bool { return r.left.untraced == 0 }

// Text gives each step under its line, and then the final state.
func (r *Reader) Text(lines []string) (steps, final []string) {
	for i, line := range lines {
		steps = append(steps, r.Step(i, line))
	}
	return steps, r.Final()
}

// Step gives the line of the nth step, and under it a line for each change. A
// long line goes on in the next, set in further.
func (r *Reader) Step(n int, line string) string {
	if n == 0 {
		return line
	}
	lines, left := r.changes(line, r.by(n), r.paths[n], r.states[n-1], r.states[n])
	r.left.working += left.working
	if len(r.paths[n].one) == 0 && (r.by(n) != "" || r.starts(n)) {
		r.left.untraced++
	}
	for _, change := range lines {
		line += indent + wrap(change, indent[1:])
	}
	return line
}

// by names the caller that took the nth step, or "".
func (r *Reader) by(n int) string {
	if n < len(r.ran) {
		return r.ran[n]
	}
	return ""
}

// starts reports the step in which the callers run up to their first
// synchronization point, which is no one caller's.
func (r *Reader) starts(n int) bool {
	for _, key := range r.states[n].pcs.keys {
		if actor, _ := tla.Unquote(key); r.states[n-1].pc(actor) == 1 && r.states[n].pc(actor) != 1 {
			return true
		}
	}
	return false
}

// moved reports that a caller ran in the step between two states. One that
// goes around a loop can end where it began.
func moved(actor, by string, was, is state) bool {
	return actor == by || was.pc(actor) != is.pc(actor)
}

// changes lists what differs between two states. header is the step's own line
// and by the caller that took it, with the ways it may have gone.
func (r *Reader) changes(header, by string, ways ways, was, is state) ([]string, leftOut) {
	s := r.step(was, is)
	s.header, s.by, s.ways = header, by, ways
	s.heap()
	s.takesLock()
	s.wakes()
	s.locals()
	s.shorten()
	s.arrays()
	for _, name := range slices.Sorted(maps.Keys(is.rest)) {
		if old, ok := was.rest[name]; ok {
			s.add(name, nil, parse(old), parse(is.rest[name]))
		}
	}
	// The checker has the objects of a state in the order of their text.
	slices.SortFunc(s.parts[made], byNumber)
	return together(slices.Concat(s.parts[:]...)), s.left
}

// The parts of a step's text, in the order a reader needs them: what other
// callers can see comes before a caller's own variables.
const (
	shared = iota
	locks
	made
	own
	parts
)

// Final lists what each object that a step made or changed holds in the last
// state, and then what this and the steps leave out.
func (r *Reader) Final() []string {
	if len(r.states) == 0 {
		// A rule can fail before the checker has a state to print.
		return nil
	}
	last := r.states[len(r.states)-1]
	s := r.step(state{}, last)
	s.final = true
	var lines []string
	still, held := 0, r.errorsHeld(last)
	for i, id := range last.heap.keys {
		switch name, _ := tla.Unquote(id); {
		case name == clock:
		case !r.touched(id) && !held[id]:
			still++
		case r.zeroField(name, last.heap.items[i]):
		default:
			lines = append(lines, s.whole(name, last.heap.items[i]))
		}
	}
	slices.SortFunc(lines, byNumber)
	lines = together(lines)
	for i, line := range lines {
		lines[i] = wrap(line, "      ")
	}
	if still > 0 {
		lines = append(lines, fmt.Sprintf("(objects that no step changed, not shown: %d)", still))
	}
	return append(lines, r.left.text()...)
}

// errorsHeld finds the errors that the objects a step changed hold, and those
// that they wrap. Nothing changes an error, and its text says what went wrong.
func (r *Reader) errorsHeld(last state) map[string]bool {
	held := map[string]bool{}
	var walk func(n *node)
	walk = func(n *node) {
		for _, item := range n.items {
			walk(item)
		}
		id, ok := tla.Unquote(n.text)
		if n.kind != leaf || !ok || held[n.text] || r.object(id).Kind != extract.ErrorObject {
			return
		}
		if of, ok := last.object(id); ok {
			held[n.text] = true
			walk(of)
		}
	}
	for i, key := range last.heap.keys {
		if key != strconv.Quote(clock) && r.touched(key) {
			walk(last.heap.items[i])
		}
	}
	return held
}

// Holder says who has the lock that a caller waits for in the last state, as
// the end of a sentence about the wait, or "" where it waits for no lock or
// the state does not say.
func (r *Reader) Holder(actor string) string {
	if len(r.states) == 0 {
		return ""
	}
	last := r.states[len(r.states)-1]
	lock, held, ok := r.awaits(last, actor)
	if !ok {
		return ""
	}
	holder, ok := tla.Unquote(held.text)
	if !ok {
		// It waits for the readers, whom the state only counts.
		return ""
	}
	pc := last.pc(holder)
	first, _, asks := r.awaits(last, holder)
	switch stop, _ := r.p.StopAt(holder, pc); {
	case holder == "":
		return ""
	case stop.Part == 2 && asks && first == lock && holder != actor:
		return ", which " + holder + " has asked for"
	case holder == extract.SetupOwner:
		// A caller may have that name too, and the state does not tell the two
		// apart.
		return ", held by " + holder
	case holder == actor:
		return ", which " + actor + " itself holds"
	case pc == 0:
		return ", held by " + holder + ", which has returned"
	}
	return ", held by " + holder
}

// awaits finds the lock that a caller waits for in a state, and the part of it
// that has to change first: the name of who has it, or the count of readers.
// For a mutex the two are one.
func (r *Reader) awaits(in state, actor string) (lock, part *node, ok bool) {
	at, ok := r.p.WaitsFor(actor, in.pc(actor))
	if !ok {
		return nil, nil, false
	}
	if at.Local {
		part, ok = r.slotOf(in, actor, at.Slot)
	} else {
		part, ok = in.object(r.lockedObject(in, actor))
	}
	lock = part
	for _, field := range at.Fields {
		if ok {
			lock = part
			part, ok = part.at(field)
		}
	}
	if !ok {
		return nil, nil, false
	}
	if _, rw := lock.fields("w", "r"); !rw {
		lock = part
	}
	return lock, part, true
}

// slotOf reads the slot of a caller that has a key.
func (r *Reader) slotOf(in state, actor, key string) (*node, bool) {
	locals, _ := in.locals.at(actor)
	for _, slot := range r.calls(actor, in.pc(actor)) {
		if slot.Key == key {
			return find(locals, slot)
		}
	}
	return nil, false
}

// touched reports an object that a step made or changed. Where there is no
// step, the state the callers start in is all there is to show.
func (r *Reader) touched(key string) bool {
	if len(r.states) == 1 {
		return true
	}
	was, ok := r.states[0].heap.entry(key)
	if !ok {
		return true
	}
	for _, in := range r.states[1:] {
		if is, _ := in.heap.entry(key); !same(was, is) {
			return true
		}
	}
	return false
}

// text says what is left out, or nothing.
func (l leftOut) text() []string {
	var lines []string
	if l.working > 0 {
		lines = append(lines, fmt.Sprintf("(the steps leave out %d values the check keeps for itself, for an expression or a loop)", l.working))
	}
	switch {
	case l.unprinted && l.untraced > 0:
		lines = append(lines, `(these steps leave out what takes another run of the checker: the Go line of each change, reads of false, 0 and "", and calls entered again. The text of Error has them)`)
	case l.untraced > 0:
		why := ""
		if l.why != "" {
			why = " (" + l.why + ")"
		}
		lines = append(lines, fmt.Sprintf(`(the check could not follow %d of the steps line by line%s: their changes name no line, their reads of false, 0 and "" are missing, and a second call of a function is not told from the first)`, l.untraced, why))
	}
	return lines
}

// clock is the entry of the heap that holds what the model knows of the
// machine's clock. It is no object of the program.
const clock = "goClock"

// state is one state of the checker, parsed.
type state struct {
	heap, locals, pcs, wake *node
	// rest holds the variables the model does not have.
	rest map[string]string
}

func (r *Reader) state(text map[string]string) state {
	s := state{heap: r.parsed.parse(text["goHeap"]), locals: r.parsed.parse(text["goLocals"]), pcs: r.parsed.parse(text["goPC"]), wake: r.parsed.parse(text["goWake"]), rest: maps.Clone(text)}
	for _, name := range []string{
		"goHeap", "goLocals", "goPC", "goWake",
		// goRoot never changes. Why a run stopped is the result itself, and
		// the others only serve the model.
		"goRoot", "goAlloc", "goRanged", "goStop", "goFatal",
	} {
		delete(s.rest, name)
	}
	return s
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
func (r *Reader) name(states []state) {
	var ids []string
	met := map[string]bool{}
	for _, in := range states {
		for _, key := range in.heap.keys {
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
	// parts holds the lines, and part is where say puts one.
	parts [parts][]string
	part  int
	left  leftOut
	// header is the step's own line, and by the caller that took the step,
	// where it is one.
	header, by string
	// ways are those the step may have gone, and on is the value that the lines
	// do says are about, which finds the instruction that changed it.
	ways ways
	on   *followed
	// object is set while the fields compared are an object's own.
	object bool
	// shown holds the elements of arrays that the lines so far show as they
	// are after the step, and past those they show as they were before it.
	// opened holds those of the line that is written now, and shown counts the
	// lines that show one.
	shown        map[cellOf]int
	past, opened map[cellOf]bool
	// alive counts those of the lines that are about a place some code may still
	// read, and dead is set while they are about a variable that no code does.
	alive map[cellOf]int
	dead  bool
	// final is set for the last state, which has no step before it.
	final bool
	// mayRun has the instructions a caller may have run where no way is known.
	mayRun map[string][]int
	// fresh lists the arrays the step made, and written the elements of
	// others it changed.
	fresh   []string
	written []element
	// returned has the lines about a value that a caller is about to return.
	returned []returned
	// variables has those of the calls the callers are in.
	variables []variable
	// unsure is set while the lines are about a call that may be another one than
	// before the step.
	unsure bool
	// seen keeps the references of a state, by its text.
	seen map[string]map[string][]reference
}

type returned struct {
	line        int
	actor, text string
	slot        extract.Slot
	value       *node
}

type variable struct {
	actor string
	slot  extract.Slot
	value *node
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

func (r *Reader) step(was, is state) *step {
	return &step{Reader: r, was: was, is: is, shown: map[cellOf]int{}, alive: map[cellOf]int{}, past: map[cellOf]bool{}, opened: map[cellOf]bool{}, mayRun: map[string][]int{}}
}

func (s *step) say(format string, args ...any) {
	line := fmt.Sprintf(format, args...)
	places, known := s.givers()
	s.parts[s.part] = append(s.parts[s.part], line+s.where(line, places, known))
	for cell := range s.opened {
		// An element that another line of Go gave keeps a line of its own.
		if at, ok := s.gave(cell); ok && (!at.IsValid() || known && slices.ContainsFunc(places, func(p token.Position) bool { return sameLine(p, at) })) {
			s.shown[cell]++
			if !s.dead {
				s.alive[cell]++
			}
		}
	}
	clear(s.opened)
}

// sayOf is say for a line that shows a value of a Go type.
func (s *step) sayOf(t types.Type, format string, args ...any) {
	if s.on != nil {
		on := *s.on
		on.typ = t
		s.follow(on, func() { s.say(format, args...) })
		return
	}
	s.say(format, args...)
}

// names reports a line that has a place in it already.
func names(line, place string) bool {
	for i := 0; ; {
		at := strings.Index(line[i:], place)
		if at < 0 {
			return false
		}
		before, after := line[:i+at], line[i+at+len(place):]
		// store.go:1 is in neither mem_store.go:1 nor store.go:11.
		if !strings.ContainsFunc(before[max(0, len(before)-1):], partOfPlace) && !strings.ContainsFunc(after[:min(1, len(after))], unicode.IsDigit) {
			return true
		}
		i += at + 1
	}
}

func partOfPlace(r rune) bool {
	return r == '/' || r == '.' || r == '_' || r == '-' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

// near shortens the path of a file outside the package, as one of a library
// is, to its directory and its name. The line of the step has all of it.
func near(file string) string {
	if !filepath.IsAbs(file) {
		return file
	}
	return filepath.Base(filepath.Dir(file)) + "/" + filepath.Base(file)
}

// add compares two values part by part, and says each that differs.
func (s *step) add(path string, t types.Type, was, is *node) {
	if same(was, is) {
		return
	}
	if name := typeName(t); s.part == shared && (name == "sync.Mutex" || name == "sync.RWMutex") {
		// The step's own line says what became of the lock.
		s.part = locks
		defer func() { s.part = shared }()
	}
	// A value that was zero, or becomes so, is one line and not one for each
	// field, and so is an array of which more than two numbers differ.
	// The fields of an object are mostly written one by one, each at a place of
	// its own.
	many, most := differences(was, is), 1
	if s.object {
		most = 6
	}
	whole := many > most && (zero(was, t) || zero(is, t)) && !locked(t, was, is)
	if st := structType(t); !whole && st != nil && !special(t) && len(was.keys) > 0 && len(was.keys) == len(is.keys) {
		if s.addFields(path, st, was, is) {
			return
		}
	}
	if a := arrayType(t); !whole && a != nil && (many < 3 || !number(a.Elem())) && was.kind == tuple && is.kind == tuple && len(was.items) == len(is.items) {
		for i := range is.items {
			s.into(strconv.Itoa(i+1), func() { s.add(fmt.Sprintf("%s[%d]", path, i), a.Elem(), was.items[i], is.items[i]) })
		}
		return
	}
	moved := s.moved(t, was, is)
	before, after := s.pair(t, was, is, moved != "")
	s.sayOf(t, "%s: %s -> %s%s", path, before, after, moved)
}

// locked reports a struct with a lock that changed, which has a line of its own.
func locked(t types.Type, was, is *node) bool {
	st := structType(t)
	if st == nil {
		return false
	}
	if special(t) {
		return strings.HasSuffix(typeName(t), "Mutex") && !same(was, is)
	}
	for f := range st.Fields() {
		a, ok1 := was.at(f.Name())
		b, ok2 := is.at(f.Name())
		if ok1 && ok2 && locked(f.Type(), a, b) {
			return true
		}
	}
	return false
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
	s.object = false
	for _, p := range pairs {
		s.into(strconv.Quote(p.f.Name()), func() { s.add(path+"."+p.f.Name(), p.f.Type(), p.was, p.is) })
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
	if id, _, _, ok := sliceOf(is); ok && plain && s.writtenAfter(id) {
		// The text after names the array.
		before, said = s.before().value(was, t), true
	}
	if before != after || said {
		maps.Copy(s.past, old.shown)
		maps.Copy(s.opened, now.shown)
		return before, after
	}
	return s.rawPair(was.text, is.text)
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
	}
	if id, _ := tla.Unquote(b[0].text); s.writtenAfter(id) {
		return ""
	}
	switch {
	case a[0].text == `""`:
		return s.after().of(b[0], b[1], b[2])
	}
	return " (" + s.startsAt(a[0], a[1]) + " -> " + s.startsAt(b[0], b[1]) + ")"
}

// startsAt names the part of an array that a slice starts at.
func (r *Reader) startsAt(array, from *node) string {
	if from.text == "0" {
		return r.reference(array)
	}
	return r.reference(array) + " from element " + from.text
}

// before and after write values of the state on either side of the step.
func (s *step) before() *writer {
	return &writer{Reader: s.Reader, heap: s.was, shown: s.past}
}

func (s *step) after() *writer {
	return &writer{Reader: s.Reader, heap: s.is, shown: s.opened, own: s.owned, later: s.writtenAfter}
}

// owned reports an array the step made that one slice alone has, all of it.
// Which array a slice has matters once another has it too, or once the array
// has a line of its own.
func (s *step) owned(array, size string) bool {
	n, ok := s.is.object(array)
	if _, old := s.was.object(array); old || !ok || len(s.places(s.is)[array]) != 1 {
		return false
	}
	parts, ok := n.fields(extract.ArrayElements, extract.ArrayLength)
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
		o := s.Reader.object(id)
		switch {
		case old && same(was, is):
		case !old && o.Kind == extract.ArrayObject:
			s.fresh = append(s.fresh, id)
		case !old && s.zeroField(id, is):
			// Left out as in the text of a struct.
		case !old:
			s.part = made
			s.makes(id, is)
			s.part = shared
		default:
			s.follow(s.ofObject(id), func() { s.change(id, o, was, is) })
		}
	}
	for _, key := range s.was.heap.keys {
		if _, ok := s.is.heap.entry(key); !ok {
			s.say("%s is gone", s.reference(&node{text: key}))
		}
	}
}

// zeroField reports a field that lives in an object of its own, as one whose
// address the code takes does, and that holds its zero value.
func (r *Reader) zeroField(id string, n *node) bool {
	if _, _, ok := r.owner(id); !ok {
		return false
	}
	o := r.object(id)
	if v := cell(n); o.Kind == extract.CellObject && v != nil {
		return zero(v, o.Type)
	}
	return o.Kind == extract.StructObject && zero(n, o.Type)
}

// makes says that the step made an object.
func (s *step) makes(id string, is *node) {
	f := s.ofObject(id)
	f.whole = id
	s.follow(f, func() { s.say("new %s", s.whole(id, is)) })
}

// change says what differs in one object.
func (s *step) change(id string, o extract.Object, was, is *node) {
	name := s.names[id]
	if o.Kind != extract.StructObject {
		before, ok1 := s.before().once(was, o.Type)
		after, ok2 := s.after().once(is, o.Type)
		if ok1 && ok2 && before != after {
			s.say("%s: %s -> %s", name, before, after)
			return
		}
	}
	switch o.Kind {
	case extract.StructObject:
		s.object = true
		s.add(name, o.Type, was, is)
		s.object = false
		return
	case extract.CellObject:
		a, b := cell(was), cell(is)
		if a != nil && b != nil {
			s.into(valueKey, func() { s.add(name, o.Type, a, b) })
			return
		}
		if arrayType(o.Type) != nil {
			a, ok1 := was.fields(extract.ArrayElements, extract.ArrayLength)
			b, ok2 := is.fields(extract.ArrayElements, extract.ArrayLength)
			if ok1 && ok2 && same(a[1], b[1]) {
				s.into(elementsKey, func() { s.add(name, o.Type, a[0], b[0]) })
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
		a, ok1 := was.fields(extract.ArrayElements, extract.ArrayLength)
		b, ok2 := is.fields(extract.ArrayElements, extract.ArrayLength)
		if ok1 && ok2 && a[0].kind == tuple && b[0].kind == tuple && len(a[0].items) <= len(b[0].items) {
			if !same(a[1], b[1]) {
				s.say("%s capacity: %s -> %s", name, a[1].text, b[1].text)
			}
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
			s.into(valueKey, func() { s.add(name, nil, a, b) })
			return
		}
		if len(was.keys) > 0 && was.kind == is.kind && slices.Equal(slices.Sorted(slices.Values(was.keys)), slices.Sorted(slices.Values(is.keys))) {
			for i, key := range is.keys {
				field, ok := tla.Unquote(key)
				if !ok {
					field = key
				}
				before, _ := was.entry(key)
				s.into(key, func() { s.add(name+"."+field, nil, before, is.items[i]) })
			}
			return
		}
	}
	s.add(name, nil, was, is)
}

// cell gives the one value of an object that holds one.
func cell(n *node) *node {
	if v, ok := n.fields(extract.CellValue); ok {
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
		s.into(key, func() {
			if j := slices.Index(oldKeys, key); j >= 0 {
				s.add(at(key), m.Elem(), old[j], items[i])
			} else {
				s.sayOf(m.Elem(), "%s = %s", at(key), s.after().value(items[i], m.Elem()))
			}
		})
	}
	for j, key := range oldKeys {
		if !slices.Contains(keys, key) {
			s.into(key, func() { s.say("%s deleted, was %s", at(key), s.before().value(old[j], m.Elem())) })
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
	keys := []string{"buf", "cap", "closed", "rq", "sq"}
	for i, part := range []string{"buffer", "capacity", "closed", "receivers waiting", "senders waiting"} {
		if same(a[i], b[i]) {
			continue
		}
		s.into(strconv.Quote(keys[i]), func() {
			before := s.before().queue(part, a[i], list)
			after := s.after().queue(part, b[i], list)
			if before == after {
				before, after = a[i].text, b[i].text
			}
			s.say("%s %s: %s -> %s", name, part, before, after)
		})
	}
	return true
}

// wakes says for whom a channel operation ended a wait. The model keeps the case
// that went ahead, the value, whether the channel gave it, and whether it is open.
func (s *step) wakes() {
	s.part = own
	if s.is.wake == nil {
		return
	}
	for i, key := range s.is.wake.keys {
		is := s.is.wake.items[i]
		old, ok := s.was.wake.entry(key)
		if !ok {
			old = &node{text: "<<>>", kind: tuple}
		}
		actor, ok := tla.Unquote(key)
		if !ok || same(old, is) {
			continue
		}
		if is.text == "<<>>" {
			s.say("%s goes on from its wait", actor)
			continue
		}
		s.say("%s", s.woken(actor, is))
	}
}

// woken says what a channel operation did for a caller that waits. Whether the
// caller waits to send or to receive, the queues of the channels have, until the
// step that wakes it.
func (s *step) woken(actor string, n *node) string {
	if len(n.items) != 4 {
		return actor + " is woken with " + s.raw(n.text, 0)
	}
	var sends, receives bool
	var elem types.Type
	for i, key := range s.was.heap.keys {
		id, _ := tla.Unquote(key)
		o := s.Reader.object(id)
		if o.Kind == extract.StructObject {
			// Only a channel has the queues. One that stands for the Done of a
			// context of another package has no type.
			continue
		}
		for _, queue := range []string{"rq", "sq"} {
			waiting, _ := s.was.heap.items[i].at(queue)
			if waiting == nil {
				continue
			}
			for _, one := range waiting.items {
				who, ok1 := one.at("g")
				at, ok2 := one.at("c")
				if !ok1 || !ok2 || who.text != strconv.Quote(actor) {
					continue
				}
				if at.text == n.items[0].text {
					if c, ok := under[*types.Chan](o.Type); ok {
						elem = c.Elem()
					}
					sends, receives = sends || queue == "sq", receives || queue == "rq"
				}
			}
		}
	}
	value := s.after().value(n.items[1], elem)
	gave, open := n.items[2].text == "TRUE", n.items[3].text == "FALSE"
	text := ""
	switch {
	case sends && receives:
	case sends && gave && open:
		text = "its send of " + value + " went through"
	case sends && !gave && !open:
		text = "the channel it sends on was closed"
	case receives && gave && open:
		text = "it receives " + value
	case receives && !gave && open:
		text = "the channel it receives from was closed"
	}
	if text == "" {
		return fmt.Sprintf("%s is woken with case %s: %s, given %v, open %v", actor, n.items[0].text, value, gave, open)
	}
	if stop, _ := s.p.StopAt(actor, s.was.pc(actor)); stop.Cases > 1 {
		text += ", case " + n.items[0].text + " of its select"
	}
	return actor + "'s wait is over: " + text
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
	s.part = own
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
		// A call the step entered is another one than any that stood there
		// before, as in the next turn of a loop.
		alive := func(slot extract.Slot) bool {
			entered, known := s.entered(actor, slot)
			return live[slot.Frame] && !(entered && known)
		}
		if to == 1 && s.p.Caller(actor) {
			continue
		}
		slots := s.calls(actor, to)
		for i, slot := range slots {
			// A variable that is done with tells nothing of who still has the array.
			s.dead = !slot.Live
			if live[slot.Frame] && !alive(slot) && (i == 0 || slots[i-1].Frame != slot.Frame) {
				s.follow(followed{at: slot.At}, func() { s.say("%s returns from %s", actor, slot.Func) })
			}
			if !alive(slot) && (i == 0 || slots[i-1].Frame != slot.Frame) {
				s.follow(followed{at: slot.At}, func() { s.enter(actor, is, slots[i:]) })
			}
			now, ok := find(is, slot)
			if !ok {
				s.say("%s's locals: %s -> %s", actor, text(was), s.raw(is.text, 0))
				break
			}
			if slot.Var != "" && !slot.Shared {
				s.variables = append(s.variables, variable{actor, slot, now})
			}
			old := s.earlier(slot, alive(slot), was)
			given := s.variable(actor, slot, old)
			_, certain := s.passed(slot, now)
			switch {
			case !alive(slot) && slot.Given && slot.Var != "":
				// The line of the call has the value, or the name alone. Then
				// what the parameter holds now has a line of its own.
				if !certain && !slot.Place {
					// Where nothing changed it, it has what the call gave it.
					given.at = slot.At
					s.follow(given, func() { s.sayOf(slot.Type, "%s's %s is %s", actor, slot.Var, s.slotValue(slot, now, s.after())) })
				}
				continue
			case slot.Part != "" && certain && s.arms(slot, slots, alive(slot), was, is):
				continue
			case slot.Part != "" && cleared(slot, slots, is, now):
				continue
			case same(old, now) && slot.Var == "" && (slot.Returns || slot.From != "") && !slot.Beside && !noNews(slot.Type, now):
				if at, ok := s.givenAgain(actor, slot, old); ok && slot.Live {
					s.follow(at, func() { s.keeps(actor, slot, now) })
				}
				continue
			case same(old, now) && slot.Var != "" && !slot.Shared && !slot.Beside && !noNews(slot.Type, now):
				// Nothing shows that the step gave it the value it had, as a second
				// look that finds the same.
				if at, ok := s.givenAgain(actor, slot, old); ok {
					s.follow(at, func() { s.say("%s's %s is %s", actor, slot.Var, s.slotValue(slot, now, s.after())) })
				}
				continue
			}
			// Where nobody knows whether the call is still the one that stood there
			// before the step, a value from then may be of another variable.
			s.unsure = false
			if _, known := s.entered(actor, slot); !known && live[slot.Frame] {
				s.unsure = true
			}
			s.follow(given, func() { s.local(actor, slot, old, now, func() string { return s.kept(slot, slots, is) }) })
		}
		s.dead = false
	}
}

// noNews reports a zero that a reader takes for granted: a nil error, or a lock
// that nobody has yet.
func noNews(t types.Type, n *node) bool {
	return t != nil && (types.Identical(t, types.Universe.Lookup("error").Type()) && zero(n, t) || strings.HasPrefix(typeName(t), "sync."))
}

// earlier gives what a slot held before the step. A call that is new started
// with zero values.
func (s *step) earlier(slot extract.Slot, live bool, was *node) *node {
	if live || slot.Index == 0 && len(s.ways.one) == 0 {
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
	if slot.Given && !slot.Passed || slot.Place {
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
			// What a slot keeps for the call may have no value to give, as the
			// address of a field.
			if value, ok := s.passed(slot, v); ok {
				parts = append(parts, slot.Part+" = "+value)
			}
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
	armed, ok := armedBy(slot, slots)
	if !ok {
		return false
	}
	now, ok := find(is, armed)
	return ok && now.text == "TRUE" && s.earlier(armed, live, was).text != "TRUE"
}

// cleared reports a slot that keeps nothing for a deferred call: its defer
// statement has not run, and it has its zero, as when the function is entered.
func cleared(slot extract.Slot, slots []extract.Slot, is, now *node) bool {
	armed, ok := armedBy(slot, slots)
	if !ok || !same(now, parse(slot.Zero)) {
		return false
	}
	state, ok := find(is, armed)
	return ok && state.text != "TRUE"
}

// armedBy finds the slot that says whether the defer statement of slot has run.
func armedBy(slot extract.Slot, slots []extract.Slot) (extract.Slot, bool) {
	i := slices.IndexFunc(slots, func(other extract.Slot) bool { return other.Key == slot.Armed })
	if i < 0 {
		return extract.Slot{}, false
	}
	return slots[i], true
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
		if before == `""` || s.unsure {
			s.say("%s's %s is %s", actor, slot.Var, after)
			return
		}
		s.say("%s's %s: %s -> %s", actor, slot.Var, before, after)
	case slot.Var != "" && s.unsure:
		s.sayOf(slot.Type, "%s's %s is %s", actor, slot.Var, s.after().value(is, slot.Type))
	case slot.Var != "":
		s.add(actor+"'s "+slot.Var, slot.Type, was, is)
	case slot.Part != "" && s.unsure:
		s.sayOf(slot.Type, "%s keeps for a deferred call %s: %s", actor, slot.Part, s.after().value(is, slot.Type))
	case slot.Part != "":
		s.add(actor+" keeps for a deferred call "+slot.Part, slot.Type, was, is)
	case slot.Live:
		s.keeps(actor, slot, is)
	}
}

// keeps handles a slot of the model's own, which has no name in the code. What
// a function is about to return, and a result that no code has used when the step
// ends, are shown: what the code read may stand nowhere else. The others are
// counted.
func (s *step) keeps(actor string, slot extract.Slot, is *node) {
	switch {
	case !slot.Returns && slot.From == "":
		s.left.working++
	case slot.Returns:
		value := s.after().value(is, slot.Type)
		s.say("%s is about to return %s from %s", actor, value, slot.Func)
		s.returned = append(s.returned, returned{len(s.parts[s.part]) - 1, actor, value, slot, is})
	default:
		used, known := s.used(actor, slot)
		switch {
		case !known:
			s.say("%s has the result of %s: %s", actor, slot.From, s.after().value(is, slot.Type))
		case used:
			s.left.working++
		default:
			s.say("%s has the result of %s, not used yet: %s", actor, slot.From, s.after().value(is, slot.Type))
		}
	}
}

// shorten names the variable that a return statement gave back, in place of a long
// value, where a line of the step shows the value for the variable. The statement
// has to have read it, and it to have that value still: a copy of a slice reads the
// same and has an array of its own.
func (s *step) shorten() {
	for _, r := range s.returned {
		if len(r.text) <= 40 {
			continue
		}
		for _, v := range s.variables {
			of := v.actor + "'s " + v.slot.Var
			if v.actor != r.actor || !same(v.value, r.value) || v.slot.Type == nil || r.slot.Type == nil || !types.Identical(v.slot.Type, r.slot.Type) ||
				!slices.ContainsFunc(s.parts[own], func(line string) bool { return strings.HasPrefix(line, of) && strings.Contains(line, r.text) }) || !s.gaveBack(r, v) {
				continue
			}
			s.parts[own][r.line] = strings.Replace(s.parts[own][r.line], r.text, "what "+of+" is", 1)
			break
		}
	}
}

// gaveBack reports that the instruction which gave the result its value read the
// variable, whichever way the step went.
func (s *step) gaveBack(r returned, v variable) bool {
	read, known := s.agreed(func(read bool, in ran) bool {
		if in.actor != r.actor {
			return read
		}
		if _, sets := s.p.Uses(in.actor, in.pc, r.slot.Key); sets {
			read, _ = s.p.Uses(in.actor, in.pc, v.slot.Key)
		}
		return read
	})
	return read && known
}

// arrays says what changed in arrays, last: a slice that is itself shown shows
// its elements.
func (s *step) arrays() {
	s.part = made
	for _, id := range s.fresh {
		is, _ := s.is.object(id)
		parts, ok := is.fields(extract.ArrayElements, extract.ArrayLength)
		all := ok && parts[0].kind == tuple
		if all {
			for i := range parts[0].items {
				all = all && s.shown[cellOf{id, i}] > 0
			}
			all = all && capacity(parts) == ""
		}
		if !all {
			s.makes(id, is)
		}
	}
	s.part = shared
	for _, e := range s.written {
		if at := (cellOf{e.array, e.index}); s.shown[at] > 0 && s.alive[at] >= s.holders(at) && (s.past[at] || e.was == nil) {
			// The line of a slice shows what the element was and is, and nobody
			// else has it without a line of its own.
			continue
		}
		path := s.holder(e.array, e.index, s.is)
		if path == "" || path != s.holder(e.array, e.index, s.was) {
			path = fmt.Sprintf("%s[%d]", s.names[e.array], e.index)
		}
		s.follow(s.ofObject(e.array), func() {
			s.into(elementsKey, func() {
				s.into(strconv.Itoa(e.index+1), func() {
					if e.was == nil {
						s.sayOf(e.typ, "%s = %s", path, s.after().value(e.is, e.typ))
						return
					}
					s.add(path, e.typ, e.was, e.is)
				})
			})
		})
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
	o := s.Reader.object(id)
	name := s.names[id]
	w := s.after()
	switch o.Kind {
	case extract.StructObject:
		return name + " " + w.value(n, o.Type)
	case extract.CellObject:
		if v := cell(n); v != nil {
			return name + " = " + w.value(v, o.Type)
		}
		if parts, ok := n.fields(extract.ArrayElements, extract.ArrayLength); ok && arrayType(o.Type) != nil {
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
		if parts, ok := n.fields(extract.ArrayElements, extract.ArrayLength); ok && parts[0].kind == tuple {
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
	if text, ok := w.once(n, o.Type); ok {
		return name + ": " + text
	}
	return name + " " + s.raw(n.text, 0)
}
