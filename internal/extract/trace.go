package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strings"

	"go.kenn.io/go2tla/internal/tla"
)

// This file says what the parts of a state stand for in the Go code, for
// internal/steptext, which writes a counterexample's steps.

// A Slot holds one value of a call that a caller is in the middle of.
type Slot struct {
	// Var is the Go variable the slot holds, with its function or its
	// position where the caller's code has another of that name. It is ""
	// for a slot the model keeps for itself, which Key names. Name is the
	// variable's name alone.
	Var, Name, Key string
	// Frame tells the calls of the caller's code apart, and Func is the
	// function called.
	Frame int
	Func  string
	// Given is set for a receiver and a parameter. Passed is set for one whose
	// slot still holds what the call passed: the function assigns it nowhere,
	// and it does not live in an object of its own. Place is set for one that
	// is another name for a place, as in helper(&d.n), whose slot is empty.
	Given, Passed, Place bool
	// Shared is set for a variable that lives in an object of its own. The
	// slot then holds that object and not the value.
	Shared bool
	// Type is the Go type of the value, or nil.
	Type types.Type
	// Zero is the value the slot has before the call, as the checker prints it.
	Zero string
	// Returns is set for the slot of a result with no name, which the function
	// fills at its return, before its deferred calls run. From is the call, as
	// written, whose result the slot holds until the code uses it.
	Returns bool
	From    string
	// Defers is the deferred call a slot belongs to: the slot that is TRUE
	// once the defer statement has run, or one that keeps a Part of the call.
	// Armed is the key of the first of the two.
	Defers, Part, Armed string

	// Live is set where code the caller has not run yet may read the value the
	// slot has now, before it writes another. Beside is set for a variable of
	// code that is not under check: a library's, or a test's own.
	Live, Beside bool
	// At is the position of the call.
	At token.Position

	// Depth and Index say where the slot is in locals kept as one sequence
	// for each call, both counted from 1. Index is 0 where they are one map.
	Depth, Index int
}

// A trace asks the same of a routine at many program counters, and a large
// routine has thousands of instructions. What holds for all of them is worked
// out once, for the first counterexample.
type traced struct {
	nested bool
	steps  []traceStep
	// live holds, for each instruction, the slots that some way on reads
	// before it writes them, as bits by the numbers in keys.
	live []bits
	keys map[string]int
	// slots holds the slots of each frame, without what depends on where the
	// caller is.
	slots map[*frame][]Slot
	// ran keeps the instructions a step can have run, by its two ends.
	ran map[[2]int][]int
}

// traceStep is what one instruction does, as its text says.
type traceStep struct {
	next []int
	// reads lists the slots it reads. sets lists those it gives a new value
	// whichever way it goes on, and writes all it writes, in whole or in part.
	reads, sets, writes []string
	// heap lists the fields it writes in objects. MapWrite stands for the
	// entries of a map, and "" for a whole object or what the text does not say.
	heap []string
}

type bits []uint64

func (b bits) has(i int) bool { return b[i/64]&(1<<(i%64)) != 0 }
func (b bits) set(i int)      { b[i/64] |= 1 << (i % 64) }

func (p *Program) traced(r *routine) *traced {
	if r.trace != nil {
		return r.trace
	}
	if !r.planned {
		r.nested = buildLocalLayout(r).nested
	}
	t := &traced{nested: r.nested, keys: map[string]int{}, slots: map[*frame][]Slot{}, ran: map[[2]int][]int{}}
	for _, in := range r.instrs {
		step := readStep(in)
		if step.next == nil {
			// An instruction whose way on is not known may go anywhere.
			for i := range r.instrs {
				step.next = append(step.next, i+1)
			}
		}
		t.steps = append(t.steps, step)
	}
	labels := r.variableNames()
	for _, f := range r.frames {
		t.slots[f] = p.frameSlots(r, f, t.nested, labels)
		for _, k := range f.keys {
			t.keys[k.key] = len(t.keys)
		}
	}
	t.flow()
	r.trace = t
	return t
}

// flow finds the live slots, from each instruction back to those that lead to
// it, until nothing changes.
func (t *traced) flow() {
	size := len(t.keys)/64 + 1
	all := make([]uint64, size*len(t.steps))
	before := make([][]int, len(t.steps))
	var work []int
	queued := make([]bool, len(t.steps))
	for i, step := range t.steps {
		t.live = append(t.live, all[i*size:(i+1)*size])
		for _, to := range step.next {
			if to > 0 && to <= len(t.steps) {
				before[to-1] = append(before[to-1], i)
			}
		}
		work, queued[i] = append(work, i), true
	}
	sum := make(bits, size)
	for len(work) > 0 {
		i := work[len(work)-1]
		work, queued[i] = work[:len(work)-1], false
		clear(sum)
		for _, to := range t.steps[i].next {
			if to > 0 && to <= len(t.steps) {
				for w, word := range t.live[to-1] {
					sum[w] |= word
				}
			}
		}
		for _, key := range t.steps[i].sets {
			if k, ok := t.keys[key]; ok {
				sum[k/64] &^= 1 << (k % 64)
			}
		}
		for _, key := range t.steps[i].reads {
			if k, ok := t.keys[key]; ok {
				sum.set(k)
			}
		}
		if slices.Equal(sum, t.live[i]) {
			continue
		}
		copy(t.live[i], sum)
		for _, from := range before[i] {
			if !queued[from] {
				work, queued[from] = append(work, from), true
			}
		}
	}
}

// readStep reads what an instruction does from its text. next is nil where the
// text does not say where it goes on.
func readStep(in *instr) traceStep {
	var s traceStep
	if next, ok := tla.AppendSuccessors(nil, in.body); ok {
		s.next = append([]int{}, next...)
	}
	add := func(to *[]string, key string) {
		if !slices.Contains(*to, key) {
			*to = append(*to, key)
		}
	}
	for _, text := range []string{in.guard, in.body} {
		for i := 0; i < len(text); i++ {
			switch {
			case text[i] == '"':
				i = tla.SkipString(text, i)
			case strings.HasPrefix(text[i:], `s.l["`):
				if key, _, ok := flatIndexAt(text, i+len("s.l")); ok {
					add(&s.reads, key)
				}
			case strings.HasPrefix(text[i:], `!.l["`):
				if key, _, ok := flatIndexAt(text, i+len("!.l")); ok {
					add(&s.writes, key)
				}
			case strings.HasPrefix(text[i:], "!.h["):
				end := tla.Closing(text, i+len("!.h"))
				if end < 0 {
					add(&s.heap, "")
					continue
				}
				field := fieldAt(text[end+1:])
				if value, ok := strings.CutPrefix(text[end+1:], " = "); ok && keepsEntries(tla.ClauseValue(value)) {
					field = MapWrite
				}
				add(&s.heap, field)
			case strings.HasPrefix(text[i:], "!.h = (new :> "), strings.HasPrefix(text[i:], "!.h = LET made == "):
				// It makes an object and changes none.
			case strings.HasPrefix(text[i:], "!.h = "):
				switch value := tla.ClauseValue(text[i+len("!.h = "):]); {
				case strings.HasPrefix(value, "GoUnwait("), strings.HasPrefix(value, "[GoUnwait("):
					// It takes callers off the queues of channels, which the
					// step's own line is about.
				case keepsEntries(value):
					add(&s.heap, MapWrite)
				default:
					add(&s.heap, "")
				}
			}
		}
	}
	first := true
	for state, ok := range tla.States(in.body) {
		var sets []string
		for update, valid := range tla.Updates(state.Writes) {
			if key, next, isKey := flatIndexAt(update.Target, len("!.l")); ok && valid && strings.HasPrefix(update.Target, "!.l[") && isKey && next == len(update.Target) {
				sets = append(sets, key)
			}
		}
		if first {
			s.sets, first = sets, false
			continue
		}
		s.sets = slices.DeleteFunc(s.sets, func(key string) bool { return !slices.Contains(sets, key) })
	}
	return s
}

// MapWrite stands for an entry of a map among the fields of objects.
const MapWrite = "[]"

// keepsEntries reports a new value for a map, which is made of the old one.
func keepsEntries(value string) bool {
	return strings.Contains(value, "@@ @") || strings.Contains(value, `\in DOMAIN @`)
}

// fieldAt reads the field that a write names right after the object, or "".
func fieldAt(text string) string {
	if key, _, ok := flatIndexAt(text, 0); ok {
		return key
	}
	if rest, ok := strings.CutPrefix(text, "."); ok {
		n := 0
		for n < len(rest) && tla.IdentChar(rest[n]) {
			n++
		}
		return rest[:n]
	}
	return ""
}

// between lists the instructions a caller can have run in one step, from the
// synchronization point at one program counter up to the next one. to is 0
// where the caller returned.
func (r *routine) between(from, to int) []int {
	if ran, ok := r.trace.ran[[2]int{from, to}]; ok {
		return ran
	}
	steps := r.trace.steps
	// Which instructions the step can come to without passing another point.
	reached := map[int]bool{}
	before := map[int][]int{}
	next := []int{from}
	for len(next) > 0 {
		at := next[len(next)-1]
		next = next[:len(next)-1]
		if at < 1 || at > len(steps) || reached[at] || at != from && r.instrs[at-1].stop != nil {
			continue
		}
		reached[at] = true
		for _, on := range steps[at-1].next {
			before[on] = append(before[on], at)
			next = append(next, on)
		}
	}
	// And which of those lead to where it ended.
	var ran []int
	seen := map[int]bool{}
	next = append(next[:0], before[to]...)
	for len(next) > 0 {
		at := next[len(next)-1]
		next = next[:len(next)-1]
		if seen[at] {
			continue
		}
		seen[at] = true
		ran = append(ran, at)
		if at != from {
			next = append(next, before[at]...)
		}
	}
	slices.Sort(ran)
	r.trace.ran[[2]int{from, to}] = ran
	return ran
}

// Assigned lists the places in the code at which a step can have given a slot
// its value. certain is set where every way through the step gives it one.
func (p *Program) Assigned(actor string, from, to int, key string) (places []token.Position, certain bool) {
	places = p.places(actor, from, to, func(s traceStep) bool { return slices.Contains(s.writes, key) })
	return places, len(places) > 0 && p.always(actor, from, to, key)
}

// always reports that no way through a step gets around the instructions that
// give a slot a new value.
func (p *Program) always(actor string, from, to int, key string) bool {
	for _, r := range p.routines {
		if !slices.Contains(r.runners(), actor) || from < 1 || from > len(r.instrs) {
			continue
		}
		steps, ran := p.traced(r).steps, r.between(from, to)
		seen := map[int]bool{}
		for next := []int{from}; len(next) > 0; {
			at := next[len(next)-1]
			next = next[:len(next)-1]
			if _, in := slices.BinarySearch(ran, at); !in || seen[at] || slices.Contains(steps[at-1].sets, key) {
				continue
			}
			seen[at] = true
			if slices.Contains(steps[at-1].next, to) {
				return false
			}
			next = append(next, steps[at-1].next...)
		}
		return true
	}
	return false
}

// Wrote lists the places at which a step can have written a field of an object,
// or, for MapWrite, an entry of a map.
func (p *Program) Wrote(actor string, from, to int, field string) []token.Position {
	return p.places(actor, from, to, func(s traceStep) bool {
		return slices.Contains(s.heap, field) || slices.Contains(s.heap, "")
	})
}

func (p *Program) places(actor string, from, to int, does func(traceStep) bool) []token.Position {
	for _, r := range p.routines {
		if !slices.Contains(r.runners(), actor) || from < 1 || from > len(r.instrs) {
			continue
		}
		t := p.traced(r)
		var found []token.Position
		for _, at := range r.between(from, to) {
			if !does(t.steps[at-1]) {
				continue
			}
			in := r.instrs[at-1]
			if pos := underCheck(in.pos, in.frame); !slices.ContainsFunc(found, func(other token.Position) bool { return other.Filename == pos.Filename && other.Line == pos.Line }) {
				found = append(found, pos)
			}
		}
		return found
	}
	return nil
}

// underCheck gives the place in the code under check for one in a test: a
// write in a test's fake belongs to the call the code makes of it. A place that
// only tests lead to stays.
func underCheck(pos token.Position, f *frame) token.Position {
	at := pos
	for ; f != nil; f = f.parent {
		if !strings.HasSuffix(at.Filename, "_test.go") {
			return at
		}
		if f.at.IsValid() {
			at = f.at
		}
	}
	if strings.HasSuffix(at.Filename, "_test.go") {
		return pos
	}
	return at
}

// CalledAt gives the place in the code under check that leads to a
// synchronization point in a test file, as a lock in a fake.
func (p *Program) CalledAt(actor string, pc int) (token.Position, bool) {
	in := p.instruction(actor, pc)
	if in == nil {
		return token.Position{}, false
	}
	at := underCheck(in.pos, in.frame)
	return at, at != in.pos
}

// Slots lists what the calls hold that a caller is in at a program counter,
// the outermost call first. A caller that has returned, or that has not
// started, is in none.
func (p *Program) Slots(actor string, pc int) []Slot {
	for _, r := range p.routines {
		if !slices.Contains(r.runners(), actor) || pc < 1 || pc > len(r.instrs) {
			continue
		}
		t := p.traced(r)
		var frames []*frame
		for f := r.activeFrame(pc); f != nil; f = f.parent {
			frames = append(frames, f)
		}
		live := t.live[pc-1]
		var slots []Slot
		for _, f := range slices.Backward(frames) {
			for _, s := range t.slots[f] {
				s.Live = live.has(t.keys[s.Key])
				slots = append(slots, s)
			}
		}
		return slots
	}
	return nil
}

func (p *Program) frameSlots(r *routine, f *frame, nested bool, labels map[*types.Var]string) []Slot {
	vars := map[string]*types.Var{}
	for v, key := range f.vars {
		if key != "" && v.Name() != "" && v.Name() != "_" {
			vars[key] = v
		}
	}
	var slots []Slot
	for i, k := range f.keys {
		s := Slot{Key: k.key, Frame: f.id, Func: f.name, Type: k.typ, Zero: evaluated(k.zero), From: k.from, Returns: slices.Contains(f.results, k.key), At: f.at, Depth: f.depth}
		if nested {
			s.Index = i + firstSlot
		}
		if v := vars[k.key]; v != nil {
			s.Beside = v.Pkg() != p.home || f.followed || f.inTest
			s.Var, s.Name, s.Given, s.Shared = labels[v], v.Name(), isParameter(f.node, v.Pos()), p.shared[v]
			_, s.Place = f.aliases[v]
			s.Passed = s.Given && !s.Shared && !s.Place && !r.assigns(f, k.key)
		}
		for _, d := range f.deferrals {
			for e, key := range d.copies {
				if key == k.key {
					s.Part = types.ExprString(e)
				}
			}
			if d.armed == k.key || s.Part != "" && s.Armed == "" {
				s.Defers, s.Armed = types.ExprString(d.call), d.armed
			}
		}
		slots = append(slots, s)
	}
	return slots
}

// setResults records the slots of a call's results, and the call for a trace.
func (l *lowerer) setResults(call *ast.CallExpr, slots ...string) {
	l.statementValues.setResults(call, slots...)
	for i := range l.f.keys {
		if slices.Contains(slots, l.f.keys[i].key) {
			l.f.keys[i].from = callText(call)
		}
	}
}

// callText writes a call without its arguments, which have lines of their own.
func callText(call *ast.CallExpr) string {
	if len(call.Args) == 0 {
		return types.ExprString(call.Fun) + "()"
	}
	return types.ExprString(call.Fun) + "(...)"
}

// evaluated writes a zero value as the checker prints it. The lowering has a
// name for one value in them, that of a time.Time.
func evaluated(zero string) string {
	return strings.ReplaceAll(zero, timeZero, `[at |-> <<0, 0, 0>>, by |-> <<"", 0, "wall">>]`)
}

// variableNames gives each variable of a routine the shortest name no other
// has, which is the same through a whole run.
func (r *routine) variableNames() map[*types.Var]string {
	type where struct {
		v    *types.Var
		f    *frame
		name string
	}
	var all []where
	named := map[string]map[*types.Var]bool{}
	add := func(name string, v *types.Var) {
		if named[name] == nil {
			named[name] = map[*types.Var]bool{}
		}
		named[name][v] = true
	}
	for _, f := range r.frames {
		for v := range f.vars {
			all = append(all, where{v, f, v.Name() + " in " + f.name})
			add(v.Name(), v)
			add(v.Name()+" in "+f.name, v)
		}
	}
	labels := map[*types.Var]string{}
	for _, w := range all {
		switch {
		case len(named[w.v.Name()]) == 1:
			labels[w.v] = w.v.Name()
		case len(named[w.name]) == 1:
			labels[w.v] = w.name
		default:
			// Two variables of one name in one function. The slot's key
			// numbers them in the order they are declared.
			labels[w.v] = w.name
			if _, n, ok := strings.Cut(w.f.vars[w.v], "#"); ok {
				labels[w.v] = w.v.Name() + "#" + n + " in " + w.f.name
			}
		}
	}
	return labels
}

// isParameter reports the position of a function's receiver or parameter, and
// not that of a named result.
func isParameter(fn ast.Node, pos token.Pos) bool {
	within := func(list *ast.FieldList) bool { return list != nil && list.Pos() <= pos && pos < list.End() }
	switch fn := fn.(type) {
	case *ast.FuncDecl:
		return within(fn.Recv) || within(fn.Type.Params)
	case *ast.FuncLit:
		return within(fn.Type.Params)
	}
	return false
}

// assigns reports a slot of a call that an instruction after the one that
// starts the call writes.
func (r *routine) assigns(f *frame, key string) bool {
	last := f.endPC
	if last < 1 || last > len(r.instrs) {
		last = len(r.instrs)
	}
	for _, in := range r.instrs[min(max(f.startPC, 1), last):last] {
		if strings.Contains(in.body, write(key)) {
			return true
		}
	}
	return false
}

// ObjectKind says how an object of the heap holds its value.
type ObjectKind int

const (
	// OtherObject is one with fields only the model knows.
	OtherObject ObjectKind = iota
	// StructObject has a field for each of the struct's.
	StructObject
	// MapObject is a function from the map's keys.
	MapObject
	// ArrayObject is the array behind a slice.
	ArrayObject
	// ChanObject is a channel.
	ChanObject
	// ErrorObject is an error of the errors package or of fmt.Errorf.
	ErrorObject
	// CellObject holds one value: a variable of its own, or what new made.
	CellObject
)

// An Object is what the Go code knows of an object of the heap.
type Object struct {
	Kind ObjectKind
	// Name is the type, or the variable, without a number.
	Name string
	// Number tells apart what one place made, and names the caller that did.
	Number string
	// Pos is the place that makes it.
	Pos token.Position
	// Type is the type of what the object holds. For an array it is the type
	// of an element, and for a map or a channel its own.
	Type types.Type
}

// Object looks an object up by its identity.
func (p *Program) Object(id string) (Object, bool) {
	if p.objects == nil {
		p.objects = map[string]*sitePool{}
		for _, s := range p.sites {
			for _, pool := range s.pools {
				for _, quoted := range pool.objects() {
					if name, ok := tla.Unquote(quoted); ok {
						p.objects[name] = pool
					}
				}
			}
		}
	}
	pool := p.objects[id]
	if pool == nil {
		return p.globalObject(id)
	}
	o := Object{Name: strings.ReplaceAll(pool.typ, p.homePrefix(), ""), Type: pool.of, Pos: pool.pos}
	_, o.Number, _ = strings.Cut(id, "#")
	short := func(t types.Type) string {
		return types.TypeString(t, func(pkg *types.Package) string {
			if pkg == p.home {
				return ""
			}
			return pkg.Name()
		})
	}
	switch {
	case pool.typ == mapSite && o.Type != nil:
		o.Kind, o.Name = MapObject, short(o.Type)
	case pool.typ == arraySite && o.Type != nil:
		o.Kind, o.Name = ArrayObject, "[]"+short(o.Type)
	case pool.typ == chanSite && o.Type != nil:
		o.Kind, o.Name = ChanObject, short(o.Type)
	case pool.typ == errorSite || pool.typ == wrapSite || pool.typ == joinSite:
		o.Kind, o.Name = ErrorObject, "error"
	case o.Type == nil:
	case strings.HasPrefix(pool.typ, varSite):
		o.Kind, o.Name = CellObject, short(o.Type)
		if pool.variable != "" && pool.variable != severalVariables {
			o.Name = "variable " + pool.variable
		}
		if _, ok := o.Type.Underlying().(*types.Struct); ok && !waitGroupType(o.Type) {
			o.Kind = StructObject
		}
	default:
		if _, ok := o.Type.Underlying().(*types.Struct); ok {
			o.Kind, o.Name = StructObject, short(o.Type)
		} else {
			o.Kind = CellObject
		}
	}
	return o, true
}

// globalObject looks up an object made before Setup for a package variable.
func (p *Program) globalObject(id string) (Object, bool) {
	if p.home == nil {
		return Object{}, false
	}
	if name, ok := Sentinel(id); ok {
		return p.table(name)
	}
	name, ok := GlobalName(id)
	if _, made := p.globals[quote(id)]; !ok || !made {
		return Object{}, false
	}
	name, isMap := strings.CutSuffix(name, " map")
	v, ok := p.home.Scope().Lookup(name).(*types.Var)
	if !ok {
		return Object{}, false
	}
	o := Object{Kind: CellObject, Name: name, Type: v.Type()}
	if _, ok := v.Type().Underlying().(*types.Struct); ok && !waitGroupType(v.Type()) {
		o.Kind = StructObject
	}
	if isMap {
		o.Kind, o.Name = MapObject, name+"'s map"
	}
	return o, true
}

// table looks up a value that a package's variable holds and nothing changes.
// A map has its keys, and an error has a text. A variable of another package
// is named with its import path.
func (p *Program) table(name string) (Object, bool) {
	pkg, short := p.home, name
	if dot := strings.LastIndex(name, "."); dot >= 0 {
		pkg, short = imported(p.home, name[:dot], map[*types.Package]bool{}), name[dot+1:]
	}
	if pkg == nil {
		return Object{}, false
	}
	v, ok := pkg.Scope().Lookup(short).(*types.Var)
	if !ok {
		return Object{}, false
	}
	o := Object{Name: pkg.Name() + "." + short, Type: v.Type()}
	if pkg == p.home {
		o.Name = name
	}
	switch v.Type().Underlying().(type) {
	case *types.Map:
		o.Kind = MapObject
	case *types.Interface:
		o.Kind = ErrorObject
	}
	return o, true
}

// Variable names a package's variable as code outside the package does.
func (p *Program) Variable(name string) string {
	if dot := strings.LastIndex(name, "."); dot >= 0 && p.home != nil {
		if pkg := imported(p.home, name[:dot], map[*types.Package]bool{}); pkg != nil {
			return pkg.Name() + name[dot:]
		}
	}
	return name
}

// WaitsFor says where the lock is that a caller waits for at a synchronization
// point: the slot, or the object itself, that the state keeps it by, and the
// way from there to the field that names who has the lock, or that counts the
// readers a writer waits for. The guard of a Lock has it, as
// s.h[s.l["1.s"]]["mu"] = "".
func (p *Program) WaitsFor(actor string, pc int) (slot, object string, fields []string, ok bool) {
	in := p.instruction(actor, pc)
	if in == nil {
		return "", "", nil, false
	}
	place, rest, ok := tla.Cut(in.guard, " = ")
	if !ok || rest != `""` && rest != "0" || !strings.HasPrefix(place, "s.h[") {
		return "", "", nil, false
	}
	of, next := indexAt(place, len("s.h"))
	if inner, isSlot := strings.CutPrefix(of, "s.l"); isSlot {
		var end int
		if slot, end, ok = flatIndexAt(inner, 0); !ok || end != len(inner) {
			return "", "", nil, false
		}
	} else if object, ok = tla.Unquote(of); !ok {
		return "", "", nil, false
	}
	for text := place[next:]; text != ""; {
		if key, end, isKey := flatIndexAt(text, 0); isKey {
			fields, text = append(fields, key), text[end:]
			continue
		}
		field := fieldAt(text)
		if field == "" {
			return "", "", nil, false
		}
		fields, text = append(fields, field), text[1+len(field):]
	}
	return slot, object, fields, true
}

// imported finds a package that another one imports, itself or through others.
func imported(from *types.Package, path string, seen map[*types.Package]bool) *types.Package {
	seen[from] = true
	for _, pkg := range from.Imports() {
		if pkg.Path() == path {
			return pkg
		}
		if !seen[pkg] {
			if found := imported(pkg, path, seen); found != nil {
				return found
			}
		}
	}
	return nil
}

// homePrefix is what the names of the scenario's package start with where
// they stand with their import path.
func (p *Program) homePrefix() string {
	if p.home == nil {
		return "\x00"
	}
	return p.home.Path() + "."
}

// FuncName gives the name of a function value without the path of the
// scenario's own package.
func (p *Program) FuncName(name string) string {
	return strings.ReplaceAll(name, p.homePrefix(), "")
}

// Sentinel gives the package variable that holds a value made once, as an
// error or a table, from the value's identity.
func Sentinel(id string) (string, bool) {
	name, ok := strings.CutPrefix(id, globalSite+" ")
	return name, ok && !strings.HasPrefix(name, "&")
}

// BoxedType gives the type an interface value names, or nil for a name that
// two types share or that stands for no type of the code.
func (p *Program) BoxedType(name string) types.Type {
	var found types.Type
	for _, b := range p.boxes {
		if b.name != name || b.library {
			continue
		}
		if found != nil && !types.Identical(found, b.typ) {
			return nil
		}
		found = b.typ
	}
	return found
}

// Caller reports a caller of the scenario, which a goroutine is not.
func (p *Program) Caller(actor string) bool { return slices.Contains(p.actors, actor) }

// GlobalName gives the package variable an object made before Setup holds.
func GlobalName(id string) (string, bool) { return strings.CutPrefix(id, globalSite+" &") }

// TextRune gives the rune of Go that one of a text in the model stands for.
func TextRune(r rune) rune {
	if r == nulRune {
		return 0
	}
	return r
}
