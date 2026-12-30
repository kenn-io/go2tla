// Package effects reads library source for what a call can change. It gives
// each function a summary: what memory it writes that its receiver and
// arguments lead to, where it keeps them, and which of their methods it runs.
//
// The summary of a function comes from its SSA form and the summaries of the
// functions it calls. Packages are read one at a time, only when a call needs
// one. Go's imports have no cycles, so recursion settles within a package.
//
// It is coarse on purpose. Within a body, objects are told apart. Across a call
// all that the call links may lead to each other, and what cannot be resolved
// is lost: it counts as written, never as left alone.
package effects

import (
	"cmp"
	"encoding/binary"
	"go/types"
	"maps"
	"math/bits"
	"slices"
	"strconv"
	"strings"
)

// Cell is a kind of memory a function writes: a field of a struct, or a
// location of a type, as an element of a []byte or what an *int points to.
// Two accesses touch the same memory only where their cells may be the same.
type Cell struct {
	// Owner is the struct type a field is written in, and Field its name.
	Owner, Field string
	// Type is the type of the location written, where it is no field.
	Type string
}

// locationName names the type of a location by what the type is made of, since
// Go converts a pointer to one struct type into one to another with the same
// fields. An instance of a generic struct goes by the name of the generic one.
// A type that depends on a type parameter in another way has no name.
func locationName(t types.Type) (string, bool) {
	if p, ok := types.Unalias(t).(*types.TypeParam); ok {
		// The type parameter of a generic function by its place. A call says
		// which type it stands for (see instantiate).
		return "$" + strconv.Itoa(p.Index()), true
	}
	if genericStruct(t) {
		obj := types.Unalias(t).(*types.Named).Obj()
		return qualify(obj.Pkg()) + "." + obj.Name(), true
	}
	if c, ok := t.Underlying().(*types.Chan); ok {
		// Go converts a channel to one end of it.
		return typeString(types.NewChan(types.SendRecv, c.Elem())), !parametric(t)
	}
	return typeString(t.Underlying()), !parametric(t)
}

func genericStruct(t types.Type) bool {
	n, ok := types.Unalias(t).(*types.Named)
	if !ok || n.TypeParams().Len() == 0 {
		return false
	}
	_, ok = n.Underlying().(*types.Struct)
	return ok
}

// Unnamed reports a location the types say nothing about, or one of a type
// parameter.
func (c Cell) Unnamed() bool { return c == AnyCell || strings.HasPrefix(c.Type, "$") }

// instantiate names the locations a write to c changes in a call with the type
// arguments, which is any where they do not say.
func (c Cell) instantiate(args []types.Type) map[Cell]bool {
	if !strings.HasPrefix(c.Type, "$") {
		return map[Cell]bool{c: true}
	}
	if i, err := strconv.Atoi(c.Type[1:]); err == nil && i < len(args) {
		return Located(args[i])
	}
	return map[Cell]bool{AnyCell: true}
}

// Instantiate gives the summary of a generic function for a call with the type
// arguments.
func (s *Summary) Instantiate(args []types.Type) *Summary {
	out := *s
	out.writes = make(map[part]map[Cell]Why, len(s.writes))
	for p, cells := range s.writes {
		out.writes[p] = make(map[Cell]Why, len(cells))
		for c, w := range cells {
			for c := range c.instantiate(args) {
				out.writes[p][c] = w
			}
		}
	}
	out.GlobalWrites = make(map[Cell]Why, len(s.GlobalWrites))
	for c, w := range s.GlobalWrites {
		for c := range c.instantiate(args) {
			out.GlobalWrites[c] = w
		}
	}
	return &out
}

// at names a location of type t.
func at(t types.Type) Cell {
	if name, ok := locationName(t); ok {
		return Cell{Type: name}
	}
	return AnyCell
}

// AnyCell is a write the types say nothing about, as one through an
// unsafe.Pointer or of a type parameter.
var AnyCell = Cell{Type: "?"}

// Why says where an effect is and what does it, for a message.
type Why struct {
	// Path lists the functions called from the one summarized to the one
	// with the effect.
	Path []string
	What string
	At   string
}

func (w Why) String() string {
	s := w.What
	// A function that calls itself is one step of the way.
	if way := slices.Compact(slices.Clone(w.Path)); len(way) > 0 {
		if len(way) > 5 {
			way = append(way[:2:2], append([]string{"..."}, way[len(way)-2:]...)...)
		}
		last := len(way) - 1
		path := strings.Join(way[:last], ", ")
		if last > 0 {
			path += " and "
		}
		s = "through " + path + way[last] + ", " + s
	}
	if w.At != "" {
		s += " at " + w.At
	}
	return s
}

// Run is a method or function a call runs on what it is given.
type Run struct {
	// Method is the name of the interface method, or "" for a call of a
	// function value.
	Method string
	// Interface is the full name of the method, as (io.Reader).Read.
	Interface string
	// pkg is the package of a method that is not exported.
	pkg string
	// takes names what the method takes and gives, where that is known. A
	// method of the same name that does not match is another one.
	takes string
	// Nested is set where the value may be in a field or an element, by its
	// own type: a printer or an encoder finds it by reflection, and a generic
	// function by a type parameter. Any other call is on a value some code put
	// in an interface.
	Nested bool
	// settled is set for a method an object of a listed type calls on what it
	// wraps. The function that makes the object is listed too, and counts the
	// call there, where the type of what is wrapped is still known.
	settled bool
}

// signature names what a method takes and gives, or gives "" where that depends
// on a type parameter.
func signature(m *types.Func) string {
	sig := m.Signature()
	bare := types.NewSignatureType(nil, nil, nil, sig.Params(), sig.Results(), sig.Variadic())
	if parametric(bare) {
		return ""
	}
	return typeString(bare)
}

// A part is some of the memory a call is given. Operand o, counting the
// receiver first, has two: 2*o is what its own pointers point at, and 2*o+1
// all beyond that.
type part = int

func surface(o int) part { return 2 * o }
func deeper(o int) part  { return 2*o + 1 }

// hand is a parameter of a method the call runs on the value at a part.
type hand struct {
	on          part
	method, pkg string
	param       int
}

// Summary says what a call of a function can do with what it is given.
type Summary struct {
	// writes holds the kinds of memory written in each part.
	writes map[part]map[Cell]Why
	// unknown holds the parts the analysis lost sight of, as one passed to a
	// function with no Go source.
	unknown map[part]Why
	// passed holds the parts given to a function or method another operand
	// has, and handed those given to each method.
	passed map[part]Why
	handed map[hand]set
	// runs holds the methods and functions run on each part.
	runs map[part]map[Run]Why
	// opened holds the parts with a method or a function that was given an object
	// the call made, and may have put there what it leads to.
	opened map[part]bool
	// asserts holds the types the call asks an interface in a part for.
	asserts map[part]map[string]bool
	// kept holds, for each part, the other parts that keep it.
	kept map[part]map[part]Why
	// installs holds the parts the call leaves an object of its own in, and
	// lends those it leaves in what a package variable leads to.
	installs, lends map[part]bool
	// global holds the parts a package variable, or a goroutine, keeps.
	global map[part]Why
	// Results holds what each result may lead to.
	Results []Result
	// GlobalWrites holds the memory written that package variables lead to.
	GlobalWrites map[Cell]Why
	// leaks is set where a package variable leads to an object the call made,
	// and raw where it may give or leave a pointer whose type is not that of
	// the memory it points to.
	leaks, raw bool
	// wraps is set for a listed function that makes an object over an operand.
	wraps bool
}

func newSummary(results int) *Summary {
	return &Summary{
		writes: map[int]map[Cell]Why{}, unknown: map[int]Why{}, passed: map[int]Why{}, handed: map[hand]set{}, runs: map[int]map[Run]Why{},
		kept: map[int]map[int]Why{}, asserts: map[int]map[string]bool{}, opened: map[int]bool{}, installs: map[int]bool{}, lends: map[int]bool{},
		global: map[int]Why{}, GlobalWrites: map[Cell]Why{}, Results: make([]Result, results),
	}
}

func either(m map[part]Why, o int) (Why, bool) {
	if w, ok := m[surface(o)]; ok {
		return w, true
	}
	w, ok := m[deeper(o)]
	return w, ok
}

// Writes gives the kinds of memory the call writes that operand o leads to.
func (s *Summary) Writes(o int) map[Cell]Why {
	all := maps.Clone(s.writes[surface(o)])
	if all == nil {
		return s.writes[deeper(o)]
	}
	for c, w := range s.writes[deeper(o)] {
		if _, ok := all[c]; !ok {
			all[c] = w
		}
	}
	return all
}

// Unknown says why the analysis cannot tell what happens to operand o.
func (s *Summary) Unknown(o int) (Why, bool) { return either(s.unknown, o) }

// Passed says where the call gives operand o to a function or a method that
// another operand has.
func (s *Summary) Passed(o int) (Why, bool) { return either(s.passed, o) }

// Global says where a package variable or a goroutine keeps operand o, itself
// or only what lies beyond it.
func (s *Summary) Global(o int) (w Why, itself, ok bool) {
	_, itself = s.global[surface(o)]
	w, ok = either(s.global, o)
	return w, itself, ok
}

// Runs gives the methods and functions the call runs on operand o, and on
// what it leads to.
func (s *Summary) Runs(o int) (itself, inside map[Run]Why) {
	return s.runs[surface(o)], s.runs[deeper(o)]
}

// Asserts reports whether the call asks an interface operand o leads to for
// the type called name.
func (s *Summary) Asserts(o int, name string) bool {
	return s.asserts[surface(o)][name] || s.asserts[deeper(o)][name]
}

// Opens reports whether the call may take what operand o leads to out of an
// interface, by a method that puts it in an object the call made.
func (s *Summary) Opens(o int) bool { return s.opened[surface(o)] || s.opened[deeper(o)] }

// Hand is a method the call runs on operand On, given another operand as its
// parameter Param.
type Hand struct {
	On     int
	Itself bool // the method is one of the operand, not of what it leads to
	Run    Run
	Param  int
}

// Hands lists the methods of other operands the call gives operand o to.
func (s *Summary) Hands(o int) []Hand {
	var out []Hand
	for h, given := range s.handed {
		if given.has(surface(o)) || given.has(deeper(o)) {
			out = append(out, Hand{h.on / 2, h.on%2 == 0, Run{Method: h.method, pkg: h.pkg}, h.param})
		}
	}
	return out
}

// Keeping says how an operand is kept: itself, or only something it leads to.
type Keeping struct {
	Why
	Itself bool
}

// Keepers gives the operands that keep operand o, as it may itself. Any lost
// one may keep any other.
func (s *Summary) Keepers(o int) map[int]Keeping {
	out := map[int]Keeping{}
	add := func(into, from part, w Why) {
		out[into/2] = Keeping{w, out[into/2].Itself || from == surface(o)}
	}
	for _, from := range []part{surface(o), deeper(o)} {
		if w, ok := s.unknown[from]; ok {
			for into := range s.unknown {
				add(into, from, w)
			}
		}
		for into, w := range s.kept[from] {
			add(into, from, w)
		}
	}
	return out
}

// Result says what a result of a call may be.
type Result struct {
	// is holds the parts the result may point into. in holds those it leads
	// to at all, as what a new object keeps.
	is, in set
	// Global is set where the result may be what a package variable leads to,
	// and leadsGlobal where it may lead there.
	Global, leadsGlobal bool
	// Fresh is set where the result may be a new object. All a call makes, for
	// its results and in its operands, counts as one object.
	Fresh bool
	// inert is set where the result is a function known to change nothing.
	// Only the table of readers says so.
	inert bool
	// plain is set where the result may be an error whose methods change nothing. fails
	// is set in the table, for an error that is plain or not by the operands of the
	// call (see failures.go).
	plain, fails bool
	// holds has the types an interface may hold.
	holds holding
}

// keeps records that operand into keeps operand o.
func (s *Summary) keeps(o, into int, why Why) {
	for _, from := range []part{surface(o), deeper(o)} {
		for _, to := range []part{surface(into), deeper(into)} {
			put(s.kept, from, to, why)
		}
	}
}

// spares records that the call neither changes nor keeps operand o, whatever
// the analysis found.
func (s *Summary) spares(o int) {
	parts := setOf(surface(o), deeper(o))
	for p := range parts.all {
		delete(s.writes, p)
		delete(s.unknown, p)
		delete(s.passed, p)
		delete(s.global, p)
		delete(s.kept, p)
	}
	for h, given := range s.handed {
		s.handed[h] = rest(given, parts)
	}
	if o > 0 {
		for i, r := range s.Results {
			s.Results[i].is, s.Results[i].in = rest(r.is, parts), rest(r.in, parts)
		}
	}
}

// silent reports a call that does nothing with what it is given, and whose
// results come from none of it.
func (s *Summary) silent() bool {
	if len(s.writes)+len(s.unknown)+len(s.passed)+len(s.handed)+len(s.runs)+len(s.asserts)+len(s.kept)+len(s.global)+len(s.GlobalWrites)+len(s.installs)+len(s.lends) > 0 {
		return false
	}
	for _, r := range s.Results {
		// A pointer an unsafe conversion made may have the wrong type.
		if r.Fresh || r.inert || r.plain || r.is.len() > 0 || r.Global && s.raw {
			return false
		}
	}
	return true
}

// size grows with every effect added, so a fixpoint can tell a change.
func (s *Summary) size() int {
	if s == nil {
		return 0
	}
	// A part that is lost no longer counts its writes, and one with a write of
	// any kind counts no other (see flow.write).
	n := 0
	if s.leaks {
		n++
	}
	if s.raw {
		n++
	}
	n += len(s.unknown)<<48 + len(s.installs) + len(s.opened) + len(s.lends) + len(s.passed) + len(s.global) + cellCount(s.GlobalWrites)
	for _, m := range s.writes {
		n += cellCount(m)
	}
	for _, m := range s.runs {
		n += len(m)
	}
	for _, m := range s.kept {
		n += len(m)
	}
	for _, m := range s.asserts {
		n += len(m)
	}
	for _, m := range s.handed {
		n += m.len()
	}
	for _, r := range s.Results {
		n += r.is.len() + r.in.len() + len(r.holds)
		for _, b := range []bool{r.Global, r.leadsGlobal, r.Fresh, r.plain} {
			if b {
				n++
			}
		}
	}
	return n
}

// Gives reports whether the result may lead to operand o.
func (r Result) Gives(o int) bool {
	return r.is.has(surface(o)) || r.is.has(deeper(o)) || r.in.has(surface(o)) || r.in.has(deeper(o))
}

func put[K, V comparable, W any](m map[K]map[V]W, k K, v V, w W) bool {
	if m[k] == nil {
		m[k] = map[V]W{}
	}
	if _, ok := m[k][v]; ok {
		return false
	}
	m[k][v] = w
	return true
}

// set is a set of small integers.
type set []uint64

func (s set) has(i int) bool { return i>>6 < len(s) && s[i>>6]&(1<<(i&63)) != 0 }

func (s *set) add(i int) bool {
	for i>>6 >= len(*s) {
		*s = append(*s, 0)
	}
	if (*s)[i>>6]&(1<<(i&63)) != 0 {
		return false
	}
	(*s)[i>>6] |= 1 << (i & 63)
	return true
}

func (s *set) merge(o set) bool {
	for len(*s) < len(o) {
		*s = append(*s, 0)
	}
	grew := false
	for i, w := range o {
		if w&^(*s)[i] != 0 {
			(*s)[i] |= w
			grew = true
		}
	}
	return grew
}

// rest gives the members of s that are not in o.
func rest(s, o set) set {
	var out set
	for i := range s.all {
		if !o.has(i) {
			out.add(i)
		}
	}
	return out
}

// key names a set. Sets are equal where their words are, but for zeros at the
// end.
func (s set) key() string {
	for len(s) > 0 && s[len(s)-1] == 0 {
		s = s[:len(s)-1]
	}
	b := make([]byte, 0, 8*len(s))
	for _, w := range s {
		b = binary.LittleEndian.AppendUint64(b, w)
	}
	return string(b)
}

func (s set) len() int {
	n := 0
	for _, w := range s {
		n += bits.OnesCount64(w)
	}
	return n
}

func (s set) all(yield func(int) bool) {
	for i, w := range s {
		for ; w != 0; w &= w - 1 {
			if !yield(i<<6 | bits.TrailingZeros64(w)) {
				return
			}
		}
	}
}

// holds reports a type a value of which holds one of the type at the location
// called name, by value.
func holds(t types.Type, name string) bool {
	if own, _ := locationName(t); own == name {
		return true
	}
	switch u := t.Underlying().(type) {
	case *types.Struct:
		for f := range u.Fields() {
			if holds(f.Type(), name) {
				return true
			}
		}
	case *types.Array:
		return holds(u.Elem(), name)
	case *types.Tuple:
		for v := range u.Variables() {
			if holds(v.Type(), name) {
				return true
			}
		}
	}
	return false
}

func qualify(p *types.Package) string { return p.Path() }

// typeString names a type. Identical types have one name, however the source
// spells them: types.TypeString tells byte from uint8, and an alias inside
// another type from what it stands for.
func typeString(t types.Type) string {
	var b strings.Builder
	writeType(&b, t, false)
	return b.String()
}

// typeKey names a type as typeString does, and tells apart two that functions
// declare under one name. A map that holds what is known of a type goes by it.
// Names that two readings of a package have to share do not, since it holds a
// position.
func typeKey(t types.Type) string {
	var b strings.Builder
	writeType(&b, t, true)
	return b.String()
}

func writeType(b *strings.Builder, t types.Type, exact bool) {
	of := func(prefix string, elem types.Type) {
		b.WriteString(prefix)
		writeType(b, elem, exact)
	}
	name := typeString
	if exact {
		name = typeKey
	}
	switch t := types.Unalias(t).(type) {
	case *types.Basic:
		if t.Kind() < types.UntypedBool && t.Kind() != types.Invalid && t.Kind() != types.UnsafePointer {
			t = types.Typ[t.Kind()]
		}
		b.WriteString(t.String())
	case *types.Pointer:
		of("*", t.Elem())
	case *types.Slice:
		of("[]", t.Elem())
	case *types.Array:
		of("["+strconv.FormatInt(t.Len(), 10)+"]", t.Elem())
	case *types.Map:
		of("map[", t.Key())
		of("]", t.Elem())
	case *types.Chan:
		of([]string{types.SendRecv: "chan ", types.SendOnly: "chan<- ", types.RecvOnly: "<-chan "}[t.Dir()]+"(", t.Elem())
		b.WriteString(")")
	case *types.Named:
		if t.TypeArgs().Len() == 0 {
			b.WriteString(types.TypeString(t, qualify))
		} else {
			b.WriteString(qualify(t.Obj().Pkg()) + "." + t.Obj().Name())
		}
		if obj := t.Obj(); exact && obj.Pkg() != nil && obj.Parent() != obj.Pkg().Scope() {
			b.WriteString("·" + strconv.Itoa(int(obj.Pos())))
		}
		if t.TypeArgs().Len() == 0 {
			return
		}
		sep := "["
		for arg := range t.TypeArgs().Types() {
			of(sep, arg)
			sep = ","
		}
		b.WriteString("]")
	case *types.Signature:
		of("func", t.Params())
		if t.Variadic() {
			b.WriteString("...")
		}
		of(" ", t.Results())
	case *types.Tuple:
		b.WriteString("(")
		for v := range t.Variables() {
			of("", v.Type())
			b.WriteString(",")
		}
		b.WriteString(")")
	case *types.Struct:
		b.WriteString("struct{")
		for i := range t.NumFields() {
			// Two types that differ in tags alone convert to each other.
			f := t.Field(i)
			name := f.Id()
			if f.Embedded() {
				name = "embedded " + name
			}
			of(name+" ", f.Type())
			b.WriteString(";")
		}
		b.WriteString("}")
	case *types.Interface:
		if !t.IsMethodSet() {
			b.WriteString(types.TypeString(t, qualify))
			return
		}
		b.WriteString("interface{")
		var methods []string
		for m := range t.Methods() {
			methods = append(methods, m.Id()+name(m.Signature()))
		}
		slices.Sort(methods)
		b.WriteString(strings.Join(methods, ";") + "}")
	default:
		b.WriteString(types.TypeString(t, qualify))
	}
}

// Refers reports a type whose values lead to memory that can change.
func Refers(t types.Type) bool { return refers(t) }

// refers reports a type whose values lead to memory that can change. A
// string does not.
func refers(t types.Type) bool { return refersIn(t, nil) }

func refersIn(t types.Type, seen map[types.Type]bool) bool {
	switch u := t.Underlying().(type) {
	case *types.Basic:
		return u.Kind() == types.UnsafePointer || u.Kind() == types.Invalid
	case *types.Array:
		return refersIn(u.Elem(), seen)
	case *types.Struct:
		if seen[t] {
			return false
		}
		if seen == nil {
			seen = map[types.Type]bool{}
		}
		seen[t] = true
		for f := range u.Fields() {
			if refersIn(f.Type(), seen) {
				return true
			}
		}
		return false
	case *types.Tuple:
		for v := range u.Variables() {
			if refersIn(v.Type(), seen) {
				return true
			}
		}
		return false
	}
	return true
}

// Memory is what a value of some type leads to.
type Memory struct {
	// Cells holds the kinds of memory a caller can look at, and Beyond those
	// among them that more than one pointer leads to.
	Cells, Beyond map[Cell]bool
	// Holders holds the types met on the way, closed ones too: a library may
	// keep what it is given in an object of any of them.
	Holders map[string]bool
	// Hidden is set where an interface or an unsafe pointer hides what is
	// behind it, and Code where there may be a function.
	Hidden, Code bool
}

// Location names the location a value of type t is held in.
func Location(t types.Type) Cell { return at(t) }

// FieldOf names a field of the struct type owner.
func FieldOf(owner types.Type, field *types.Var) Cell {
	name, ok := locationName(owner)
	if !ok {
		return AnyCell
	}
	return Cell{Owner: name, Field: field.Name()}
}

// Located lists the locations inside one that holds a value of type t.
func Located(t types.Type) map[Cell]bool {
	cells, seen := map[Cell]bool{}, map[string]bool{}
	var walk func(t types.Type)
	walk = func(t types.Type) {
		if seen[typeKey(t)] {
			return
		}
		seen[typeKey(t)], cells[at(t)] = true, true
		switch u := t.Underlying().(type) {
		case *types.Struct:
			for f := range u.Fields() {
				cells[FieldOf(t, f)] = true
				walk(f.Type())
			}
		case *types.Array:
			walk(u.Elem())
		}
	}
	walk(t)
	return cells
}

// Pointed lists the locations a pointer, a slice or a map of type t itself
// points at, without what a struct there holds in fields of other types.
func Pointed(t types.Type) map[Cell]bool {
	var to types.Type
	switch u := t.Underlying().(type) {
	case *types.Pointer:
		to = u.Elem()
	case *types.Slice:
		to = u.Elem()
	case *types.Map:
		return map[Cell]bool{at(t): true}
	default:
		return nil
	}
	cells := map[Cell]bool{at(to): true}
	if st, ok := to.Underlying().(*types.Struct); ok {
		for f := range st.Fields() {
			cells[FieldOf(to, f)] = true
		}
	}
	return cells
}

// Only keeps the cells also in seen.
func (m *Memory) Only(seen map[Cell]bool) {
	for _, cells := range []map[Cell]bool{m.Cells, m.Beyond} {
		maps.DeleteFunc(cells, func(c Cell, _ bool) bool { return !seen[c] })
	}
}

// Merge adds what another value leads to.
func (m *Memory) Merge(o Memory) {
	if m.Cells == nil {
		m.Cells, m.Beyond, m.Holders = map[Cell]bool{}, map[Cell]bool{}, map[string]bool{}
	}
	maps.Copy(m.Cells, o.Cells)
	maps.Copy(m.Beyond, o.Beyond)
	maps.Copy(m.Holders, o.Holders)
	m.Hidden, m.Code = m.Hidden || o.Hidden, m.Code || o.Code
}

// Within lists the types with methods that a value of type t holds or leads to,
// its own first.
func Within(t types.Type) []types.Type {
	var out []types.Type
	seen := map[string]bool{}
	var walk func(t types.Type)
	walk = func(t types.Type) {
		name := typeKey(t)
		if seen[name] {
			return
		}
		seen[name] = true
		if types.NewMethodSet(t).Len()+types.NewMethodSet(types.NewPointer(t)).Len() > 0 && !types.IsInterface(t) {
			out = append(out, t)
		}
		switch u := t.Underlying().(type) {
		case *types.Pointer:
			walk(u.Elem())
		case *types.Slice:
			walk(u.Elem())
		case *types.Array:
			walk(u.Elem())
		case *types.Map:
			walk(u.Key())
			walk(u.Elem())
		case *types.Struct:
			for f := range u.Fields() {
				walk(f.Type())
			}
		}
	}
	walk(t)
	return out
}

// HolderName names the object a value of type t is, or points to.
func HolderName(t types.Type) string {
	if p, ok := t.Underlying().(*types.Pointer); ok {
		t = p.Elem()
	}
	return typeString(t)
}

// Behind walks what a value of type t leads to. closed reports a type whose
// memory only its own library looks into, and named whether code names a
// field, or is nil: the caller cannot reach anything through one it does not.
func Behind(t types.Type, closed func(types.Type) bool, named func(Cell) bool) Memory {
	m := Memory{Cells: map[Cell]bool{}, Beyond: map[Cell]bool{}, Holders: map[string]bool{}}
	type visit struct {
		name       string
		at, beyond bool
	}
	seen := map[visit]bool{}
	cell := func(c Cell, beyond bool) {
		m.Cells[c] = true
		if beyond {
			m.Beyond[c] = true
		}
	}
	// Only what has pointers can keep something.
	hold := func(t types.Type) {
		if refers(t) {
			m.Holders[HolderName(t)] = true
		}
	}
	// value walks a value of type t, and located the memory that holds one.
	// beyond is set where a pointer in other such memory leads there.
	var value, located func(t types.Type, beyond bool)
	located = func(t types.Type, beyond bool) {
		cell(at(t), beyond)
		hold(t)
		v := visit{typeKey(t), true, beyond}
		if seen[v] {
			return
		}
		seen[v] = true
		owner, _ := locationName(t)
		switch u := t.Underlying().(type) {
		case *types.Struct:
			for f := range u.Fields() {
				c := Cell{Owner: owner, Field: f.Name()}
				if named != nil && !named(c) {
					continue
				}
				cell(c, beyond)
				located(f.Type(), beyond)
			}
		case *types.Array:
			located(u.Elem(), beyond)
		default:
			value(t, true)
		}
	}
	value = func(t types.Type, beyond bool) {
		v := visit{typeKey(t), false, beyond}
		if seen[v] {
			return
		}
		seen[v] = true
		hold(t)
		if closed(t) {
			return
		}
		switch u := t.Underlying().(type) {
		case *types.Pointer:
			located(u.Elem(), beyond)
		case *types.Slice:
			located(u.Elem(), beyond)
		case *types.Array:
			value(u.Elem(), beyond)
		case *types.Map:
			cell(at(t), beyond)
			value(u.Key(), true)
			value(u.Elem(), true)
		case *types.Chan:
			cell(at(t), beyond)
			value(u.Elem(), true)
		case *types.Struct:
			owner, _ := locationName(t)
			for f := range u.Fields() {
				if named == nil || named(Cell{Owner: owner, Field: f.Name()}) {
					value(f.Type(), beyond)
				}
			}
		case *types.Interface:
			m.Hidden = true
		case *types.Signature:
			m.Code = true
		case *types.Basic:
			m.Hidden = m.Hidden || u.Kind() == types.UnsafePointer
		}
	}
	value(t, false)
	return m
}

// Loses says why the analysis cannot tell what the call does to memory operand
// o leads to, or that it gives it to code another operand has where given is
// set.
func (s *Summary) Loses(o int, m Memory, given bool) (Why, bool) {
	for _, of := range []struct {
		p     part
		cells map[Cell]bool
	}{{surface(o), m.Cells}, {deeper(o), m.Beyond}} {
		if len(of.cells) == 0 {
			continue
		}
		if w, ok := s.unknown[of.p]; ok {
			return w, true
		}
		if w, ok := s.passed[of.p]; ok && given {
			return w, true
		}
	}
	return Why{}, false
}

// Touches gives a write among writes to memory in cells, or false. A write of
// a whole struct or array names each location inside it (see Located).
func Touches(writes map[Cell]Why, cells map[Cell]bool) (Cell, Why, bool) {
	if len(cells) == 0 || len(writes) == 0 {
		return Cell{}, Why{}, false
	}
	for _, c := range slices.SortedFunc(maps.Keys(writes), CompareCells) {
		if c.Unnamed() || cells[c] || c.Owner != "" && cells[Cell{Type: c.Owner}] {
			return c, writes[c], true
		}
	}
	return Cell{}, Why{}, false
}

// CompareCells orders cells by name.
func CompareCells(a, b Cell) int {
	return strings.Compare(a.Owner+"."+a.Field+" "+a.Type, b.Owner+"."+b.Field+" "+b.Type)
}

// Running is what a call of a method of an interface does to its receiver.
func Running(m *types.Func) *Summary {
	s := newSummary(m.Signature().Results().Len())
	put(s.runs, surface(0), runOf(m), Why{What: "it calls its method " + m.Name()})
	return s
}

// Lost is what a call of a method of an interface does where nothing says
// which type holds the method: anything, to all it is given.
func Lost(m *types.Func) *Summary {
	s := newSummary(m.Signature().Results().Len())
	why := Why{What: "it is a method of an interface, and the check does not know which type has it"}
	for o := range m.Signature().Params().Len() {
		s.unknown[surface(o+1)] = why
	}
	return s
}

// CompareRuns orders runs by name.
func CompareRuns(a, b Run) int {
	return cmp.Or(strings.Compare(a.Method, b.Method), strings.Compare(a.Interface, b.Interface), strings.Compare(a.pkg, b.pkg), compareFlags(a.settled, b.settled))
}

func compareFlags(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	}
	return -1
}

func cellCount(cells map[Cell]Why) int {
	if _, any := cells[AnyCell]; any {
		return 1 << 32
	}
	return len(cells)
}
