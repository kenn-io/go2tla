package effects

import (
	"go/token"
	"go/types"
	"maps"
	"path/filepath"
	"slices"
	"strconv"

	"golang.org/x/tools/go/ssa"
)

// The memory a function sees is split into regions: two for each parameter,
// what its own pointers point at and all beyond that, one for package variables
// and everything the analysis cannot name, and one for each place the body
// makes an object or a call gives it one.
//
// A value holds the set of regions it may point into. A region has contents,
// the regions the pointers stored in it may point into. Both only grow, so
// the walk over the body repeats until neither changes. The order of
// statements is not used.
//
// Within a body, contents are told apart by the type they are stored as. Across
// a call they are not: a call links all it keeps, gives back or leaves behind,
// and each may lead to any of the others. What a call cannot be resolved to is
// lost, with all that leads to it, and never taken to do nothing.
type flow struct {
	a  *Analysis
	fn *ssa.Function
	s  *Summary
	// located caches Located for the types stored.
	located map[types.Type]map[Cell]bool
	// params counts the parts of the parameters and then of the free
	// variables, whose regions come first. global is the region after them.
	params, global int
	sites          map[any]int
	points         map[ssa.Value]set
	contents       []content
	// code holds the functions a region may stand for: closures, and
	// functions used as values.
	code map[int]codes
	// boxes holds the type of the value a region stands for, where the body
	// puts one in an interface.
	boxes  map[int]types.Type
	boxing map[boxCall]bool
	// plain holds the regions that stand for an error of a listed package, and
	// changed those among them that something was written to since. calm
	// holds those of an encoder or a decoder over memory, and stirred those among
	// them that something was put in since (see failures.go).
	plain, changed, calm, stirred set
	// generic holds the parts a value of a type parameter in an interface may
	// come from.
	generic set
	// running holds the function values being called, one inside another, and
	// applied what each was called with in this pass, by parameter.
	running map[*code]bool
	applied map[*code][]set
	tuples  map[resultOf]*tupleValue
	// names and typeKeys hold nameOf and keyOf for the types met.
	names, typeKeys map[types.Type]string
	// holds says which types the results of calls may hold.
	holds map[ssa.Value]holding
	// version counts the changes, and stepped holds the count each instruction
	// was last walked at.
	version int
	stepped map[ssa.Instruction]int
	cache   cached
	// work counts the calls applied, which a body may take only so many of.
	work int
	// raw is set where the body makes pointers from unsafe.Pointer, whose
	// types then say nothing about what it writes.
	raw bool
}

// content is what the pointers stored in a region may point into, by the type
// each was stored as.
type content map[string]*stored

type stored struct {
	t types.Type // nil for any
	s set
}

// maxRegions and maxWork bound what is followed in one body, as a generated
// constructor of a client with a field for each endpoint. The work grows with
// the square of the objects.
const (
	maxRegions = 400
	maxWork    = 20_000
	maxNested  = 4
)

func (a *Analysis) analyze(fn *ssa.Function) *Summary {
	params := 2 * (len(fn.Params) + len(fn.FreeVars))
	f := &flow{
		a: a, fn: fn, s: newSummary(fn.Signature.Results().Len()), params: params, global: params, version: 1,
		sites: map[any]int{}, points: map[ssa.Value]set{}, code: map[int]codes{},
		running: map[*code]bool{}, boxes: map[int]types.Type{}, boxing: map[boxCall]bool{}, tuples: map[resultOf]*tupleValue{}, names: map[types.Type]string{}, typeKeys: map[types.Type]string{}, holds: map[ssa.Value]holding{}, stepped: map[ssa.Instruction]int{},
	}
	f.contents = make([]content, params+1)
	for i := range f.contents {
		beyond := i
		if i < params {
			beyond = i | 1
		}
		f.contents[i] = content{"": {s: setOf(beyond)}}
	}
	for i, p := range fn.Params {
		if refers(p.Type()) {
			f.points[p] = setOf(surface(i))
		}
	}
	for i, v := range fn.FreeVars {
		f.points[v] = setOf(surface(len(fn.Params) + i))
	}
	for _, b := range fn.Blocks {
		for _, in := range b.Instrs {
			if c, ok := in.(*ssa.Convert); ok && isUnsafe(c.X.Type()) {
				f.raw = true
			}
		}
	}
	for {
		f.applied = map[*code][]set{}
		version, before := f.version, f.s.size()
		for _, b := range fn.Blocks {
			for _, in := range b.Instrs {
				if len(f.contents) > maxRegions || f.work > maxWork {
					return givenUp(fn, "it is too large to follow")
				}
				// A step that changes something may change what it reads.
				if version := f.version; f.stepped[in] != version {
					f.work++
					lost := len(f.s.unknown)
					f.step(in)
					f.stepped[in] = version
					if len(f.s.unknown) > lost && f.allLost() {
						return f.settled()
					}
				}
			}
		}
		f.s.raw = f.raw
		f.s.leaks = f.reached(setOf(f.global)).made
		if f.version == version && f.s.size() == before {
			return f.s
		}
	}
}

// allLost reports that the body has lost each operand it has, to code that may
// also write what package variables lead to. Nothing after that adds to it.
func (f *flow) allLost() bool {
	if _, any := f.s.GlobalWrites[AnyCell]; !any {
		return false
	}
	some := false
	for i, p := range f.fn.Params {
		if refers(p.Type()) {
			if some = true; !f.isLost(surface(i)) {
				return false
			}
		}
	}
	for i := range f.fn.FreeVars {
		if some = true; !f.isLost(surface(len(f.fn.Params) + i)) {
			return false
		}
	}
	return some
}

// settled is the summary of a body that has lost all it has. Each result may
// be any of it. The rest of the body, and what it calls, need no reading, since
// code that is not known may write any type, and run what it is given.
func (f *flow) settled() *Summary {
	s := newSummary(len(f.s.Results))
	s.unknown, s.global, s.GlobalWrites, s.runs = f.s.unknown, f.s.global, f.s.GlobalWrites, f.s.runs
	s.leaks, s.raw = true, true
	var all set
	for p := range s.unknown {
		all.add(p)
	}
	results := f.fn.Signature.Results()
	for i := range s.Results {
		if refers(results.At(i).Type()) {
			s.Results[i] = Result{is: all, in: all, Global: true, leadsGlobal: true, Fresh: true}
		}
	}
	return s
}

// givenUp is the summary of a body the analysis does not follow, which may do
// anything with all it has.
func givenUp(fn *ssa.Function, what string) *Summary {
	why := Why{What: what}
	s := opaque(fn.Signature, why)
	for i := range fn.FreeVars {
		s.unknown[surface(len(fn.Params)+i)] = why
	}
	s.raw = true
	return s
}

func setOf(is ...int) set {
	var s set
	for _, i := range is {
		s.add(i)
	}
	return s
}

func isUnsafe(t types.Type) bool {
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Kind() == types.UnsafePointer
}

func (f *flow) site(key any) int {
	if i, ok := f.sites[key]; ok {
		return i
	}
	i := len(f.contents)
	f.sites[key] = i
	f.contents = append(f.contents, content{})
	return i
}

// of gives the regions v may point into.
func (f *flow) of(v ssa.Value) set {
	switch v := v.(type) {
	case *ssa.Global:
		return setOf(f.global)
	case *ssa.Function:
		i := f.site(v)
		if f.code[i] == nil {
			f.code[i] = codes{}
		}
		f.code[i].add(f.a.codeOf(v))
		return setOf(i)
	case *ssa.Const, *ssa.Builtin:
		return nil
	}
	return f.points[v]
}

func (f *flow) grow(v ssa.Value, s set) {
	if !refers(v.Type()) {
		return
	}
	have := f.points[v]
	if have.merge(s) {
		f.version++
	}
	f.points[v] = have
}

// cached answers are good until something changes.
type cached struct {
	version int
	reach   map[string]*reached
	held    map[heldKey]set
}

// reached is what some regions lead to: all of it, the parts of parameters in
// it, and whether the global region or an object made here is.
type reached struct {
	all, params  set
	global, made bool
}

type heldKey struct{ regions, as string }

func (f *flow) fresh() *cached {
	if f.cache.version != f.version || f.cache.reach == nil {
		f.cache = cached{f.version, map[string]*reached{}, map[heldKey]set{}}
	}
	return &f.cache
}

// held gives what the regions hold that a load of a value of type t may find,
// or all of it where t is nil. The caller must not change it.
func (f *flow) held(s set, t types.Type) set {
	name := ""
	if t != nil && !f.raw {
		name = f.keyOf(t)
	}
	key := heldKey{s.key(), name}
	c := f.fresh()
	if out, ok := c.held[key]; ok {
		return out
	}
	var out set
	for r := range s.all {
		for _, e := range f.contents[r] {
			if name == "" || f.overlaps(e.t, t) {
				out.merge(e.s)
			}
		}
	}
	c.held[key] = out
	return out
}

// reach gives the regions and all their contents lead to. The caller must not
// change it.
func (f *flow) reach(s set) set { return f.reached(s).all }

func (f *flow) reached(s set) *reached {
	key := s.key()
	c := f.fresh()
	if out, ok := c.reach[key]; ok {
		return out
	}
	out := &reached{}
	todo := slices.Collect(s.all)
	out.all.merge(s)
	for len(todo) > 0 {
		r := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		switch {
		case r < f.params:
			out.params.add(r)
		case r == f.global:
			out.global = true
		default:
			out.made = true
		}
		for _, e := range f.contents[r] {
			for in := range e.s.all {
				if out.all.add(in) {
					todo = append(todo, in)
				}
			}
		}
	}
	c.reach[key] = out
	return out
}

// reason builds an explanation, which only the first of its kind needs.
type reason func() Why

func noReason() Why { return Why{} }

func because(what, at string) reason { return func() Why { return Why{What: what, At: at} } }

func note[K, V comparable](m map[K]map[V]Why, k K, v V, why reason) {
	if _, ok := m[k][v]; !ok {
		put(m, k, v, why())
	}
}

func once[K comparable](m map[K]Why, k K, why reason) {
	if _, ok := m[k]; !ok {
		m[k] = why()
	}
}

// put adds pointers into the regions, stored as type t, to what the regions
// into hold. t is nil where the type is not known.
func (f *flow) put(into, s set, t types.Type, why reason) {
	if s.len() == 0 {
		return
	}
	name := ""
	if t != nil && !f.raw {
		name = f.keyOf(t)
	}
	if name == "" {
		t = nil
	}
	for r := range into.all {
		if f.calm.has(r) && f.stirred.add(r) {
			f.version++
		}
		e := f.contents[r][name]
		if e == nil {
			e = &stored{t: t}
			f.contents[r][name] = e
		}
		if e.s.merge(s) {
			f.version++
		}
		if r > f.global {
			continue
		}
		to := f.reached(s)
		for o := range to.params.all {
			if r == f.global {
				once(f.s.global, o, why)
			} else if !(f.isLost(o) && f.isLost(r)) {
				// An operand can also keep a part of itself in another place.
				note(f.s.kept, o, r, why)
			}
		}
		if r < f.global && !f.isLost(r) {
			if to.global {
				f.s.lends[r] = true
			}
			if to.made {
				f.s.installs[r] = true
			}
		}
	}
}

func (f *flow) asserts(into set, name string) {
	for r := range into.all {
		if r < f.params {
			if f.s.asserts[r] == nil {
				f.s.asserts[r] = map[string]bool{}
			}
			f.s.asserts[r][name] = true
		}
	}
}

// write notes a write to memory of kind c. Code the analysis does not see may
// write any memory it is given, so what it writes itself there adds nothing.
func (f *flow) write(into set, c Cell, why reason) {
	if f.raw {
		c = AnyCell
	}
	for r := range into.all {
		switch {
		case f.plain.has(r):
			f.change(r)
		case r < f.params && f.isLost(r):
		case r < f.params:
			if f.s.writes[r] == nil {
				f.s.writes[r] = map[Cell]Why{}
			}
			noteWrite(f.s.writes[r], c, why)
		case r == f.global:
			noteWrite(f.s.GlobalWrites, c, why)
		}
	}
}

// noteWrite adds a write of kind c, where one that may be of any kind does not
// say so already.
func noteWrite(cells map[Cell]Why, c Cell, why reason) {
	if _, any := cells[AnyCell]; any {
		return
	}
	if c == AnyCell {
		clear(cells)
	}
	once(cells, c, why)
}

func (f *flow) isLost(r int) bool {
	_, ok := f.s.unknown[r]
	return ok
}

// lose records that code the analysis does not see has the regions, and all
// they lead to.
func (f *flow) lose(s set, why reason) {
	if s.len() == 0 {
		return
	}
	to := f.reached(s)
	var given set
	for r := range to.params.all {
		if f.isLost(r) {
			continue
		}
		f.s.unknown[r] = why()
		for h, parts := range f.s.handed {
			if h.on == r {
				given.merge(parts)
				delete(f.s.handed, h)
			}
		}
		// Two lost parts lead to each other, and each may be written.
		delete(f.s.writes, r)
		delete(f.s.lends, r)
		delete(f.s.installs, r)
		maps.DeleteFunc(f.s.kept[r], func(into part, _ Why) bool { return f.isLost(into) })
		for o, by := range f.s.kept {
			if f.isLost(o) {
				delete(by, r)
			}
		}
	}
	f.put(setOf(f.global), to.all, nil, why)
	f.put(to.all, setOf(f.global), nil, why)
	f.lose(given, why)
}

// loseTo records that code the analysis does not see runs with s. It may also
// write whatever package variables lead to.
func (f *flow) loseTo(s set, why reason) {
	f.lose(s, why)
	f.write(f.reach(setOf(f.global)), AnyCell, why)
}

func (f *flow) at(pos token.Pos) string {
	if !pos.IsValid() {
		return ""
	}
	p := f.fn.Prog.Fset.Position(pos)
	return filepath.Base(filepath.Dir(p.Filename)) + "/" + filepath.Base(p.Filename) + ":" + strconv.Itoa(p.Line)
}

// cells names what a store through addr writes.
func (f *flow) cells(addr ssa.Value) map[Cell]bool {
	x, ok := addr.(*ssa.FieldAddr)
	if !ok {
		return f.location(elem(addr.Type()))
	}
	owner, field := fieldAt(x)
	cells := maps.Clone(f.location(field.Type()))
	// A scalar field is no other location: what looks at one through a
	// pointer to it says so (see Memory).
	if !holdsOthers(field.Type()) {
		clear(cells)
	}
	cells[FieldOf(owner, field)] = true
	return cells
}

func holdsOthers(t types.Type) bool {
	switch t.Underlying().(type) {
	case *types.Struct, *types.Array:
		return true
	}
	return false
}

// location names a location of type t, or an element of a slice of it, and
// each one inside it.
func (f *flow) location(t types.Type) map[Cell]bool {
	if t == nil {
		return map[Cell]bool{AnyCell: true}
	}
	cells, ok := f.located[t]
	if !ok {
		cells = Located(t)
		if f.located == nil {
			f.located = map[types.Type]map[Cell]bool{}
		}
		f.located[t] = cells
	}
	return cells
}

// writeAll records a write of each of the cells.
func (f *flow) writeAll(into set, cells map[Cell]bool, why reason) {
	for c := range cells {
		f.write(into, c, why)
	}
}

func (f *flow) step(in ssa.Instruction) {
	switch x := in.(type) {
	case *ssa.Alloc:
		i := f.site(x)
		f.grow(x, setOf(i))
	case *ssa.MakeSlice, *ssa.MakeMap, *ssa.MakeChan:
		f.grow(x.(ssa.Value), setOf(f.site(x)))
	case *ssa.MakeClosure:
		i := f.site(x)
		if f.code[i] == nil {
			f.code[i] = codes{}
		}
		f.code[i].add(f.a.codeOf(x.Fn.(*ssa.Function)))
		for _, b := range x.Bindings {
			f.put(setOf(i), f.of(b), nil, noReason)
		}
		f.grow(x, setOf(i))
	case *ssa.Phi:
		for _, e := range x.Edges {
			f.grow(x, f.of(e))
		}
	case *ssa.UnOp:
		if x.Op == token.ARROW {
			f.receive(x.X, x.Pos())
		}
		if x.Op == token.MUL || x.Op == token.ARROW {
			f.grow(x, f.held(f.of(x.X), x.Type()))
		}
	case *ssa.ChangeType:
		if f.renames(x.X.Type(), x.Type()) {
			f.setRaw()
		}
		f.grow(x, f.of(x.X))
		f.holdsGeneric(x.X)
	case *ssa.ChangeInterface:
		f.grow(x, f.of(x.X))
		f.holdsGeneric(x.X)
	case *ssa.MakeInterface:
		f.grow(x, f.of(x.X))
		f.holdsGeneric(x.X)
		if t := x.X.Type(); refers(t) {
			// The methods of what the interface holds are those of this type,
			// whatever the type of the memory its pointers point at.
			box := f.site(x)
			f.boxes[box] = t
			f.put(setOf(box), f.of(x.X), nil, noReason)
			f.grow(x, setOf(box))
		}
	case *ssa.TypeAssert:
		f.grow(x, f.of(x.X))
		if !types.IsInterface(x.AssertedType) {
			f.asserts(f.of(x.X), HolderName(x.AssertedType))
		}
	case *ssa.SliceToArrayPointer:
		f.grow(x, f.of(x.X))
	case *ssa.Convert:
		f.convert(x, x.X, x.Pos())
	case *ssa.MultiConvert:
		f.convert(x, x.X, x.Pos())
	case *ssa.Slice:
		f.grow(x, f.of(x.X))
	case *ssa.FieldAddr:
		f.grow(x, f.of(x.X))
	case *ssa.IndexAddr:
		f.grow(x, f.of(x.X))
	case *ssa.Field:
		f.grow(x, f.of(x.X))
	case *ssa.Index:
		f.grow(x, f.of(x.X))
	case *ssa.Extract:
		if c, ok := x.Tuple.(*ssa.Call); ok {
			f.grow(x, f.points[resultOf{c, x.Index}.value(f)])
		} else {
			f.grow(x, f.of(x.Tuple))
		}
	case *ssa.Lookup:
		f.grow(x, f.held(f.of(x.X), x.Type()))
	case *ssa.Range:
		if have := f.points[x]; have.merge(f.of(x.X)) {
			f.points[x] = have
			f.version++
		}
	case *ssa.Next:
		if !x.IsString {
			f.grow(x, f.held(f.of(x.Iter), x.Type()))
		}
	case *ssa.Select:
		for _, st := range x.States {
			if st.Dir == types.SendOnly {
				f.send(st.Chan, st.Send, st.Pos)
			} else {
				f.receive(st.Chan, st.Pos)
				f.grow(x, f.held(f.of(st.Chan), elem(st.Chan.Type())))
			}
		}
	case *ssa.Send:
		f.send(x.Chan, x.X, x.Pos())
	case *ssa.Store:
		f.store(x)
	case *ssa.MapUpdate:
		into, at := f.of(x.Map), f.at(x.Pos())
		f.writeAll(into, f.location(x.Map.Type()), because("it writes an entry of a map", at))
		f.put(into, f.of(x.Key), x.Key.Type(), because("it keeps it in a map", at))
		f.put(into, f.of(x.Value), x.Value.Type(), because("it keeps it in a map", at))
	case *ssa.Return:
		for i, r := range x.Results {
			// What this body leaves elsewhere, or gives back twice, a caller can
			// change there.
			var shared set
			for o := range f.global + 1 {
				shared.add(o)
			}
			for j, other := range x.Results {
				if i != j {
					shared.merge(f.of(other))
				}
			}
			f.result(&f.s.Results[i], r, f.reach(shared))
		}
	case *ssa.Panic:
		f.put(setOf(f.global), f.of(x.X), nil, because("it panics with it", f.at(x.Pos())))
	case *ssa.Call:
		f.call(x, &x.Call, x.Pos())
	case *ssa.Defer:
		f.call(x, &x.Call, x.Pos())
	case *ssa.Go:
		var given set
		for _, op := range x.Call.Operands(nil) {
			given.merge(f.of(*op))
		}
		f.put(setOf(f.global), given, nil, because("it gives it to a goroutine", f.at(x.Pos())))
		f.call(x, &x.Call, x.Pos())
	}
}

// holdsGeneric notes a value of a type parameter that is converted, as to an
// interface.
func (f *flow) holdsGeneric(v ssa.Value) {
	if parametric(v.Type()) && f.generic.merge(f.of(v)) {
		f.version++
	}
}

func (f *flow) setRaw() {
	if !f.raw {
		f.raw = true
		f.version++
	}
}

// renames reports a conversion of a pointer that gives the memory another name,
// as one to an instance of a generic struct does.
func (f *flow) renames(from, to types.Type) bool {
	a, ok := from.Underlying().(*types.Pointer)
	b, both := to.Underlying().(*types.Pointer)
	if !ok || !both {
		return false
	}
	an, _ := locationName(a.Elem())
	bn, _ := locationName(b.Elem())
	return an != bn
}

func (f *flow) store(x *ssa.Store) {
	into := f.of(x.Addr)
	f.writeAll(into, f.cells(x.Addr), func() Why { return Why{What: "it writes " + describe(x.Addr), At: f.at(x.Pos())} })
	keeps := func() Why { return Why{What: "it keeps it in " + describe(x.Addr), At: f.at(x.Pos())} }
	load, ok := x.Val.(*ssa.UnOp)
	if !ok || load.Op != token.MUL || f.raw {
		f.put(into, f.of(x.Val), x.Val.Type(), keeps)
		return
	}
	if _, ok := load.Type().Underlying().(*types.Struct); !ok {
		f.put(into, f.of(x.Val), x.Val.Type(), keeps)
		return
	}
	// A struct copied whole: what is stored as a type stays so.
	for r := range f.of(load.X).all {
		for _, e := range f.contents[r] {
			if f.overlaps(e.t, load.Type()) {
				f.put(into, slices.Clone(e.s), e.t, keeps)
			}
		}
	}
}

func (f *flow) convert(x, from ssa.Value, pos token.Pos) {
	if !refers(from.Type()) {
		// A number made into a pointer may point anywhere. A string made
		// into a slice is new memory.
		if isUnsafe(x.Type()) {
			var all set
			for i := range f.params + 1 {
				all.add(i)
			}
			f.grow(x, all)
			return
		}
		f.grow(x, setOf(f.site(x)))
		return
	}
	if isUnsafe(from.Type()) && !refers(x.Type()) {
		// Nothing follows an address that is a number.
		f.lose(f.of(from), because("it makes its address a number", f.at(pos)))
		return
	}
	f.grow(x, f.of(from))
}

func (f *flow) receive(ch ssa.Value, pos token.Pos) {
	f.writeAll(f.of(ch), f.location(ch.Type()), because("it receives from a channel", f.at(pos)))
}

func (f *flow) send(ch, v ssa.Value, pos token.Pos) {
	into := f.of(ch)
	f.writeAll(into, f.location(ch.Type()), because("it sends on a channel", f.at(pos)))
	f.put(into, f.of(v), v.Type(), because("it sends it on a channel", f.at(pos)))
}

// result adds what v is to what a result may be. shared holds the regions a caller
// can reach in another way.
func (f *flow) result(r *Result, v ssa.Value, shared set) {
	if !refers(v.Type()) {
		return
	}
	s := f.of(v)
	for o := range s.all {
		switch {
		case o < f.params:
			r.is.add(o)
		case o == f.global:
			r.Global = true
		case f.isPlain(o) && !shared.has(o):
			r.plain = true
		default:
			r.Fresh = true
		}
	}
	for o := range f.reach(s).all {
		switch {
		case o < f.params:
			r.in.add(o)
		case o == f.global:
			r.leadsGlobal = true
		}
	}
	if types.IsInterface(v.Type()) {
		r.holds.merge(f.dynamic(v))
	}
}

// resultOf keys the regions of one result of a call with several.
type resultOf struct {
	call  *ssa.Call
	index int
}

// tupleValue stands for one result of a call in the map of values.
type tupleValue struct {
	*ssa.Call
	t types.Type
}

func (v *tupleValue) Type() types.Type { return v.t }

func (r resultOf) value(f *flow) ssa.Value {
	if v := f.tuples[r]; v != nil {
		return v
	}
	v := &tupleValue{r.call, r.call.Call.Signature().Results().At(r.index).Type()}
	f.tuples[r] = v
	return v
}

func describe(addr ssa.Value) string {
	switch x := addr.(type) {
	case *ssa.FieldAddr:
		owner, field := fieldAt(x)
		name := types.TypeString(owner, func(p *types.Package) string { return p.Name() })
		return "the field " + field.Name() + " of a " + name
	case *ssa.IndexAddr:
		return "an element"
	case *ssa.Global:
		return "the variable " + x.Name()
	}
	return "through a pointer"
}

// fieldAt gives the field an address is of, and the type of its struct.
func fieldAt(x *ssa.FieldAddr) (types.Type, *types.Var) {
	owner := elem(x.X.Type())
	return owner, owner.Underlying().(*types.Struct).Field(x.Field)
}

// overlaps reports whether memory stored as one type may be loaded as the
// other: they are one type, or a value of one holds a value of the other. Go
// loads memory only as the type it was stored as, without unsafe.
func (f *flow) overlaps(a, b types.Type) bool {
	an, bn := f.nameOf(a), f.nameOf(b)
	if an == "" || bn == "" || an == bn {
		return true
	}
	key := [2]string{f.keyOf(a), f.keyOf(b)}
	known, ok := f.a.overlapping[key]
	if !ok {
		known = holds(a, bn) || holds(b, an)
		f.a.overlapping[key] = known
	}
	return known
}

// keyOf is nameOf for a map that remembers something of the type. The name of a
// location leaves out the arguments of a generic struct, whose instances lead to
// different memory, and does not tell apart two types of one name.
func (f *flow) keyOf(t types.Type) string {
	if f.nameOf(t) == "" {
		return ""
	}
	key, ok := f.typeKeys[t]
	if !ok {
		key = typeKey(t)
		f.typeKeys[t] = key
	}
	return key
}

// nameOf names a type memory is stored as, or gives "" where it may be any.
func (f *flow) nameOf(t types.Type) string {
	if t == nil {
		return ""
	}
	name, ok := f.names[t]
	if !ok {
		if !parametric(t) {
			name, _ = locationName(t)
		}
		f.names[t] = name
	}
	return name
}

// elem gives the element of a slice, a pointer or a channel, or nil for a type
// parameter with several.
func elem(t types.Type) types.Type {
	u := t.Underlying()
	if tp, ok := types.Unalias(t).(*types.TypeParam); ok {
		core := coreType(tp)
		if core == nil {
			return nil
		}
		u = core
	}
	switch u := u.(type) {
	case *types.Slice:
		return u.Elem()
	case *types.Pointer:
		return u.Elem()
	case *types.Chan:
		return u.Elem()
	}
	return nil
}

// coreType gives the one underlying type every type of the constraint has.
func coreType(tp *types.TypeParam) types.Type {
	i, _ := tp.Constraint().Underlying().(*types.Interface)
	return coreOf(i)
}

func coreOf(i *types.Interface) types.Type {
	if i == nil {
		return nil
	}
	for e := range i.EmbeddedTypes() {
		if u, ok := types.Unalias(e).(*types.Union); ok {
			if u.Len() != 1 {
				continue
			}
			e = u.Term(0).Type()
		}
		core := e.Underlying()
		if in, ok := core.(*types.Interface); ok {
			core = coreOf(in)
		}
		if core != nil {
			return core
		}
	}
	return nil
}

// parametric reports a type whose name depends on a type parameter.
func parametric(t types.Type) bool {
	found := false
	seen := map[types.Type]bool{}
	var walk func(t types.Type)
	walk = func(t types.Type) {
		if found || seen[t] {
			return
		}
		seen[t] = true
		switch t := types.Unalias(t).(type) {
		case *types.TypeParam:
			found = true
		case *types.Named:
			for a := range t.TypeArgs().Types() {
				walk(a)
			}
			if t.TypeArgs().Len() == 0 && t.TypeParams().Len() > 0 {
				found = true
			}
		case *types.Pointer:
			walk(t.Elem())
		case *types.Slice:
			walk(t.Elem())
		case *types.Array:
			walk(t.Elem())
		case *types.Chan:
			walk(t.Elem())
		case *types.Map:
			walk(t.Key())
			walk(t.Elem())
		case *types.Struct:
			for f := range t.Fields() {
				walk(f.Type())
			}
		case *types.Signature:
			walk(t.Params())
			walk(t.Results())
		case *types.Tuple:
			for v := range t.Variables() {
				walk(v.Type())
			}
		}
	}
	walk(t)
	return found
}
