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
	// Zero is the value the slot has before the call, as TLA+.
	Zero string
	// Defers is the deferred call a slot belongs to: the slot that is TRUE
	// once the defer statement has run, or one that keeps a Part of the call.
	// Armed is the key of the first of the two.
	Defers, Part, Armed string

	// Live is set where code the caller has not run yet may read the slot. A
	// slot of the model's own keeps its last value until its call returns.
	Live bool

	// Depth and Index say where the slot is in locals kept as one sequence
	// for each call, both counted from 1. Index is 0 where they are one map.
	Depth, Index int
}

// Slots lists what the calls hold that a caller is in at a program counter,
// the outermost call first. A caller that has returned, or that has not
// started, is in none.
func (p *Program) Slots(actor string, pc int) []Slot {
	for _, r := range p.routines {
		if !slices.Contains(r.runners(), actor) || pc < 1 || pc > len(r.instrs) {
			continue
		}
		lay := buildLocalLayout(r)
		labels, reads := r.variableNames(), r.readsFrom(pc)
		var slots []Slot
		for f := r.activeFrame(pc); f != nil; f = f.parent {
			slots = append(p.frameSlots(r, f, lay.nested, labels, reads), slots...)
		}
		return slots
	}
	return nil
}

func (p *Program) frameSlots(r *routine, f *frame, nested bool, labels map[*types.Var]string, reads map[string]bool) []Slot {
	vars := map[string]*types.Var{}
	for v, key := range f.vars {
		if key != "" && v.Name() != "" && v.Name() != "_" {
			vars[key] = v
		}
	}
	var slots []Slot
	for i, k := range f.keys {
		s := Slot{Key: k.key, Frame: f.id, Func: f.name, Type: k.typ, Zero: k.zero, Live: reads[k.key], Depth: f.depth}
		if nested {
			s.Index = i + firstSlot
		}
		if v := vars[k.key]; v != nil {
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

// readsFrom finds the slots that an instruction a routine can still reach from
// a program counter reads. It takes in some that are written first.
func (r *routine) readsFrom(pc int) map[string]bool {
	reads := map[string]bool{}
	seen := make([]bool, len(r.instrs)+1)
	next := []int{pc}
	for len(next) > 0 {
		at := next[len(next)-1]
		next = next[:len(next)-1]
		if at < 1 || at > len(r.instrs) || seen[at] {
			continue
		}
		seen[at] = true
		in := r.instrs[at-1]
		for _, text := range []string{in.guard, in.body} {
			for i := 0; i < len(text); {
				j := strings.Index(text[i:], `s.l["`)
				if j < 0 {
					break
				}
				i += j + len("s.l")
				if key, _, ok := flatIndexAt(text, i); ok {
					reads[key] = true
				}
			}
		}
		to, ok := tla.AppendSuccessors(nil, in.body)
		if !ok {
			// An instruction whose way on is not known may go anywhere.
			for i := range r.instrs {
				to = append(to, i+1)
			}
		}
		next = append(next, to...)
	}
	return reads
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
	o := Object{Name: strings.ReplaceAll(pool.typ, p.homePrefix(), ""), Type: pool.of}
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
	o := Object{Name: name, Type: v.Type()}
	switch v.Type().Underlying().(type) {
	case *types.Map:
		o.Kind = MapObject
	case *types.Interface:
		o.Kind = ErrorObject
	}
	return o, true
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
func (p *Program) Caller(actor string) bool {
	return slices.ContainsFunc(p.Starts(), func(s Stop) bool { return s.Actor == actor })
}

// GlobalName gives the package variable an object made before Setup holds.
func GlobalName(id string) (string, bool) { return strings.CutPrefix(id, globalSite+" &") }

// TextRune gives the rune of Go that one of a text in the model stands for.
func TextRune(r rune) rune {
	if r == nulRune {
		return 0
	}
	return r
}
