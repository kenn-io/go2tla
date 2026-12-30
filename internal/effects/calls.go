package effects

import (
	"go/constant"
	"go/token"
	"go/types"
	"iter"
	"maps"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/tools/go/ssa"
)

// code is a function used as a value in the body that makes the value. One a
// call gives back is not known.
type code struct {
	name         string
	sig          *types.Signature
	params, free int
	fn           *ssa.Function
}

// codes holds the functions a value may be, by name. The empty name stands for
// one that is not known.
type codes map[string]*code

func (c codes) add(x *code) { c[x.name] = x }

var anyCode = codes{"": nil}

func (a *Analysis) codeOf(fn *ssa.Function) *code {
	c := a.codes[fn]
	if c == nil {
		c = &code{name: fn.String(), sig: fn.Signature, params: len(fn.Params), free: len(fn.FreeVars), fn: fn}
		a.codes[fn] = c
	}
	return c
}

// summary gives the summary of a function for the type arguments it has here.
func (f *flow) summary(fn *ssa.Function) *Summary {
	s := f.a.summary(fn)
	if args := fn.TypeArgs(); len(args) > 0 {
		s = s.Instantiate(args)
	}
	return s
}

// ofMethod gives the summary of a method for the type arguments of its receiver.
func (a *Analysis) ofMethod(m *types.Func) *Summary {
	s := a.byFunc(m)
	of := m.Signature().Recv().Type()
	if p, ok := types.Unalias(of).(*types.Pointer); ok {
		of = p.Elem()
	}
	if n, ok := types.Unalias(of).(*types.Named); ok && n.TypeArgs().Len() > 0 {
		s = s.Instantiate(slices.Collect(n.TypeArgs().Types()))
	}
	return s
}

// holding is the set of types an interface may hold, by key. The empty key
// stands for one that is not known.
type holding map[string]types.Type

func (h *holding) merge(o holding) bool {
	grew := false
	for name, t := range o {
		if _, ok := (*h)[name]; !ok {
			if *h == nil {
				*h = holding{}
			}
			(*h)[name] = t
			grew = true
		}
	}
	return grew
}

func (h holding) known() bool {
	_, any := h[""]
	return len(h) > 0 && !any
}

// dynamic gives the types v may hold: its own, where it is no interface.
func (f *flow) dynamic(v ssa.Value) holding {
	h := holding{}
	f.dynamicIn(v, map[ssa.Value]bool{}, h)
	return h
}

func (f *flow) dynamicIn(v ssa.Value, seen map[ssa.Value]bool, h holding) {
	if seen[v] {
		return
	}
	seen[v] = true
	if !types.IsInterface(v.Type()) {
		h[typeKey(v.Type())] = v.Type()
		return
	}
	switch x := v.(type) {
	case *ssa.Const:
		return // nil holds nothing
	case *ssa.MakeInterface:
		h[typeKey(x.X.Type())] = x.X.Type()
		return
	case *ssa.ChangeInterface:
		f.dynamicIn(x.X, seen, h)
		return
	case *ssa.Phi:
		for _, e := range x.Edges {
			f.dynamicIn(e, seen, h)
		}
		return
	case *ssa.Call:
		if held := f.holds[x]; len(held) > 0 {
			h.merge(held)
			return
		}
	case *ssa.Extract:
		if c, ok := x.Tuple.(*ssa.Call); ok {
			if held := f.holds[resultOf{c, x.Index}.value(f)]; len(held) > 0 {
				h.merge(held)
				return
			}
		}
	}
	h[""] = nil
}

// anywhere gives all that package variables lead to, with what this body put
// there.
func (f *flow) anywhere() set { return f.reach(setOf(f.global)) }

// deliver gives result i of a call to whatever reads it: the regions, and the
// types it may hold.
func (f *flow) deliver(in ssa.Instruction, i int, s set, types holding) {
	c, ok := in.(*ssa.Call)
	if !ok {
		return
	}
	v := ssa.Value(c)
	if c.Call.Signature().Results().Len() > 1 {
		v = resultOf{c, i}.value(f)
	}
	if len(types) == 0 {
		types = holding{"": nil}
	}
	have := f.holds[v]
	if have.merge(types) {
		f.version++
	}
	f.holds[v] = have
	f.grow(v, s)
}

// lost gives every result of a call that is not resolved: it may lead to all
// the call has, and what the function or the receiver leads to.
func (f *flow) lost(in ssa.Instruction, has set) {
	c, ok := in.(*ssa.Call)
	if !ok {
		return
	}
	s := slices.Clone(f.anywhere())
	s.merge(f.reach(has))
	for i := range c.Call.Signature().Results().Len() {
		f.deliver(in, i, s, nil)
	}
}

func (f *flow) call(in ssa.Instruction, c *ssa.CallCommon, pos token.Pos) {
	if b, ok := c.Value.(*ssa.Builtin); ok {
		f.builtin(in, b.Name(), c, pos)
		return
	}
	args := make([]set, len(c.Args))
	for i, a := range c.Args {
		args[i] = f.of(a)
	}
	if c.IsInvoke() {
		if typeMethod(c.Method) && !f.dynamic(c.Value).known() {
			for i := range c.Signature().Results().Len() {
				f.deliver(in, i, f.anywhere(), nil)
			}
			return
		}
		run, types := runOf(c.Method), f.dynamic(c.Value)
		run.Nested = parametric(c.Value.Type())
		if p, ok := promised(c.Method); ok && !types.known() {
			f.promise(in, p, c.Args, args, run, pos)
			args = nil
		}
		f.runMethod(in, run, f.of(c.Value), false, types, args, because("it calls its method "+run.Method, f.at(pos)), pos)
		return
	}
	if fn := c.StaticCallee(); fn != nil {
		if mc, ok := c.Value.(*ssa.MakeClosure); ok {
			for _, b := range mc.Bindings {
				args = append(args, f.of(b))
			}
		}
		f.leaveNamed(fn, c, args)
		f.apply(in, f.summary(fn), nameOf(fn), args, c.Args, pos)
		return
	}
	f.callValue(in, f.of(c.Value), false, args, because("it calls the function it is given", f.at(pos)), pos)
}

// verbs matches the verbs of a format, and what this does not read of one.
var verbs = regexp.MustCompile(`%[-+# 0]*[0-9]*(?:\.[0-9]*)?(?:.|$)`)

// leaveNamed takes the arguments a constant format prints with %T out of what a
// call of fmt is given: fmt only names their types. Many packages print the type
// of a key that way. It does so only for a list no other code can fill.
func (f *flow) leaveNamed(fn *ssa.Function, c *ssa.CallCommon, args []set) {
	last := len(c.Args) - 1
	if fn.Pkg == nil || fn.Pkg.Pkg.Path() != "fmt" || !strings.HasSuffix(fn.Name(), "f") || last < 1 {
		return
	}
	format, ok := c.Args[last-1].(*ssa.Const)
	slice, made := c.Args[last].(*ssa.Slice)
	if !ok || !made || slice.Low != nil || len(*slice.Referrers()) != 1 || format.Value == nil || format.Value.Kind() != constant.String {
		return
	}
	array, ok := slice.X.(*ssa.Alloc)
	if !ok {
		return
	}
	named := map[int64]bool{}
	n := int64(0)
	for _, verb := range verbs.FindAllString(constant.StringVal(format.Value), -1) {
		switch verb[len(verb)-1] {
		case '%':
			if verb == "%%" {
				continue
			}
			return
		case '*', '[':
			return // it counts the arguments another way
		case 'T':
			named[n] = true
		}
		n++
	}
	if len(named) == 0 {
		return
	}
	var printed set
	for _, use := range *array.Referrers() {
		if use == ssa.Instruction(slice) {
			continue
		}
		at, ok := use.(*ssa.IndexAddr)
		if !ok {
			return
		}
		i, ok := at.Index.(*ssa.Const)
		if !ok {
			return
		}
		for _, use := range *at.Referrers() {
			store, ok := use.(*ssa.Store)
			if !ok || store.Addr != at {
				return
			}
			if !named[i.Int64()] {
				printed.merge(f.of(store.Val))
			}
		}
	}
	args[last] = printed
}

func runOf(m *types.Func) Run {
	r := Run{Method: m.Name(), Interface: m.FullName(), takes: signature(m)}
	if !m.Exported() && m.Pkg() != nil {
		r.pkg = m.Pkg().Path()
	}
	return r
}

// promise does what the documentation of an interface says a method does with
// what it is given. values are what the call gives.
func (f *flow) promise(in ssa.Instruction, p promise, values []ssa.Value, args []set, run Run, pos token.Pos) {
	why := func() Why { return Why{What: "it passes it to " + run.Interface + ", which fills it", At: f.at(pos)} }
	if p.fills {
		for _, a := range args {
			f.write(a, Cell{Type: "uint8"}, why)
		}
	}
	if !p.gives {
		return
	}
	var given set
	for i, a := range args {
		given.merge(a)
		for name := range strings.FieldsSeq(p.runs) {
			why := because("it passes it to "+run.Interface+", which may call its method "+name, f.at(pos))
			f.runMethod(nil, Run{Method: name, Interface: name}, a, false, f.dynamic(values[i]), []set{nil}, why, pos)
			given.merge(f.reach(a)) // an error of the method
		}
	}
	if c, ok := in.(*ssa.Call); ok {
		for i := range c.Call.Signature().Results().Len() {
			f.deliver(in, i, given, nil)
		}
	}
}

// callValue calls the functions the regions stand for. in is nil where a callee
// calls them, and among is set where it calls any function they hold.
func (f *flow) callValue(in ssa.Instruction, on set, among bool, args []set, why reason, pos token.Pos) {
	var has set
	has.merge(on)
	for _, a := range args {
		has.merge(a)
	}
	unknown := because("it passes it to a function value, which may be any function", f.at(pos))
	if on.len() == 0 {
		if in == nil {
			return // the callee has no function to call
		}
		// Nothing here says which function it is, as where a callee set it.
		f.loseTo(has, unknown)
		f.lost(in, has)
	}
	for r := range on.all {
		if r < f.params {
			note(f.s.runs, r, Run{}, why)
			f.handOver(r, Run{}, args, because("it passes it to a function it is given", f.at(pos)))
			f.lost(in, has)
			continue
		}
		known := f.code[r]
		if len(known) == 0 {
			if among && r > f.global && !f.raw {
				continue // an object this body makes, which is no function
			}
			known = anyCode
		}
		ran := false
		for _, name := range slices.Sorted(maps.Keys(known)) {
			c := known[name]
			ran = ran || c == nil || c == inert || in == nil || callable(c.sig, in)
			switch {
			case c != nil && c != inert && in != nil && !callable(c.sig, in):
				// A function of another type is not the one called here.
			case c == inert:
			case c == nil, f.running[c], len(f.running) >= maxNested:
				f.loseTo(has, unknown)
				f.lost(in, has)
			default:
				full := make([]set, c.params+c.free)
				copy(full, args[:min(len(args), c.params)])
				for i := range c.free {
					// The closure's own variables are in its region.
					full[c.params+i] = f.held(setOf(r), nil)
				}
				if in == nil && !f.widen(c, full) {
					// Calling it again with no more than before adds nothing.
					continue
				}
				f.running[c] = true
				f.apply(in, f.summary(c.fn), c.name, full, nil, pos)
				delete(f.running, c)
			}
		}
		if !ran {
			f.loseTo(has, unknown)
			f.lost(in, has)
		}
	}
}

// widen adds to args all that c was called with before in this pass, and
// reports whether args had more than that. Where what they lead to has grown
// since, the next pass calls it again.
func (f *flow) widen(c *code, args []set) bool {
	have, before := f.applied[c]
	for len(have) < len(args) {
		have = append(have, nil)
	}
	grew := !before
	for i := range args {
		grew = have[i].merge(args[i]) || grew
		args[i] = slices.Clone(have[i])
	}
	f.applied[c] = have
	return grew
}

// callable reports a function the call may run, by what it takes and gives.
func callable(sig *types.Signature, in ssa.Instruction) bool {
	c, ok := in.(ssa.CallInstruction)
	if !ok {
		return true
	}
	want := c.Common().Signature()
	if sig.Params().Len() != want.Params().Len() || sig.Results().Len() != want.Results().Len() {
		return false
	}
	bare := func(s *types.Signature) types.Type {
		return types.NewSignatureType(nil, nil, nil, s.Params(), s.Results(), s.Variadic())
	}
	return parametric(want) || parametric(sig) || types.Identical(bare(sig), bare(want))
}

// handOver gives args to a function or method a parameter has at r. The caller
// may know which it is. It gets each argument as the parts of the parameters it
// leads to, so one built around such a part is lost instead. So is all that is
// given to what a lost parameter has, which may be any code.
func (f *flow) handOver(r part, run Run, args []set, why reason) {
	if f.isLost(r) {
		for _, a := range args {
			f.lose(a, why)
		}
		return
	}
	own := f.reach(setOf(r))
	for i, a := range args {
		// It may put what it has in an object this body made, as an option does.
		var made set
		for o := range a.all {
			if o > f.global {
				made.add(o)
			}
		}
		if made.len() > 0 {
			f.put(made, own, nil, noReason)
			f.s.opened[r] = true
		}
		// Giving it back what it put there tells it nothing.
		given := rest(f.reached(a).params, own)
		for o := range given.all {
			once(f.s.passed, o, why)
		}
		for o := range made.all {
			if rest(f.reached(setOf(o)).params, own).len() > 0 {
				f.lose(a, why)
				break
			}
		}
		h := hand{r, run.Method, run.pkg, i}
		have := f.s.handed[h]
		have.merge(given)
		f.s.handed[h] = have
	}
}

// runMethod calls a method on a value at on that holds one of the types. among is
// set where a callee calls it on any value inside.
func (f *flow) runMethod(in ssa.Instruction, run Run, on set, among bool, types holding, args []set, why reason, pos token.Pos) {
	var has set
	has.merge(on)
	for _, a := range args {
		has.merge(a)
	}
	if types.known() {
		found, embedded := true, false
		for _, name := range slices.Sorted(maps.Keys(types)) {
			if fn, _, has := f.a.methodOf(types[name], run); in == nil && has && fn == nil {
				embedded = true
				continue
			}
			found = f.method(in, types[name], run, on, args, pos) && found
		}
		if !found {
			f.loseTo(has, why)
			f.lost(in, has)
			return
		}
		if !embedded {
			return
		}
		// The method is one of an interface the value embeds, so it runs on
		// whatever that holds.
		on = f.reach(on)
	}
	unknown := func() Why {
		return Why{What: "it passes it to a method " + run.Method + ", which may be any implementation", At: f.at(pos)}
	}
	var made set
	boxed := false
	for r := range on.all {
		switch t := f.boxes[r]; {
		case r < f.params:
			run := run
			run.Nested = run.Nested || f.generic.has(r)
			note(f.s.runs, r, run, why)
			f.handOver(r, run, args, unknown)
		case f.isPlain(r):
			boxed = true
		case t != nil && f.boxMethod(in, t, r, run, among, args, pos):
			boxed = true
		default:
			made.add(r)
		}
	}
	if made.len() > 0 || on.len() == 0 && !boxed {
		own := f.reach(on)
		for _, a := range args {
			// An As method sets its target to what the error holds. That alone
			// tells it nothing.
			if !setsTarget(run) || rest(f.reached(a).params, own).len() > 0 {
				made.merge(a)
			}
		}
		switch {
		case on.len() == 0 && in == nil:
			// A callee runs the method on a value that leads to nothing, as a
			// printer on a text.
			f.lose(made, unknown)
		case run.settled && !made.has(f.global):
			// The method ran where the object was made (see settled).
		default:
			f.loseTo(made, unknown)
		}
	}
	f.lost(in, has)
}

// boxCall is a method called on the value a region stands for.
type boxCall struct {
	region int
	run    Run
}

// onlyReads reports a method that changes, keeps and gives away nothing of what
// it is called on. What else it is given is a printer's or an encoder's own.
func (a *Analysis) onlyReads(fn *types.Func) bool {
	if fn == nil {
		return false
	}
	s := a.ofMethod(fn)
	clean := len(s.GlobalWrites) == 0
	for _, p := range []part{surface(0), deeper(0)} {
		_, lost := s.unknown[p]
		_, passed := s.passed[p]
		_, global := s.global[p]
		clean = clean && !lost && !passed && !global && len(s.writes[p])+len(s.runs[p])+len(s.kept[p]) == 0
	}
	return clean
}

// boxMethod calls the method of the value of type t that region r stands for,
// and reports whether it could tell all that runs. Where the callee may call the
// method of any value inside, one that has it counts as not known: following
// each would multiply the work.
func (f *flow) boxMethod(in ssa.Instruction, t types.Type, r int, run Run, among bool, args []set, pos token.Pos) bool {
	if f.work > maxWork {
		return false
	}
	if among && run.Nested {
		for _, inside := range f.a.within(t) {
			if p, ok := t.Underlying().(*types.Pointer); types.Identical(inside, t) || ok && types.Identical(inside, p.Elem()) {
				continue
			}
			if fn, _, has := f.a.methodOf(inside, run); has && !f.a.onlyReads(fn) {
				return false
			}
		}
	}
	// A method that runs on the object again adds nothing to what is under way,
	// but for what it is given.
	call := boxCall{r, run}
	if f.boxing[call] {
		return len(args) == 0
	}
	f.boxing[call] = true
	defer delete(f.boxing, call)
	return f.method(in, t, run, f.held(setOf(r), nil), args, pos)
}

// setsTarget reports the method As of an error. The documentation of errors.As
// makes it responsible for setting its target. One whose type is known is read.
func setsTarget(run Run) bool { return run.Interface == errorAs }

const errorAs = "(error).As"

// method calls the method of type t that run names, or reports that it cannot
// tell which that is. A callee may ask for a method the type does not have,
// which then runs nothing.
func (f *flow) method(in ssa.Instruction, t types.Type, run Run, on set, args []set, pos token.Pos) bool {
	fn, promoted, has := f.a.methodOf(t, run)
	if fn == nil {
		return !has && in == nil
	}
	_, pointer := t.Underlying().(*types.Pointer)
	_, wants := fn.Signature().Recv().Type().Underlying().(*types.Pointer)
	if promoted || pointer && !wants {
		// The method runs on a part of the value, or on a copy of what it
		// points to.
		on = f.reach(on)
	}
	full := make([]set, fn.Signature().Params().Len()+1)
	full[0] = on
	copy(full[1:], args)
	f.apply(in, f.a.ofMethod(fn), fn.FullName(), full, nil, pos)
	return true
}

// apply runs a summary on the regions a call gives it. values are what the call
// gives, where it says.
func (f *flow) apply(in ssa.Instruction, s *Summary, callee string, args []set, values []ssa.Value, pos token.Pos) {
	f.work++
	if s.silent() {
		for i, r := range s.Results {
			var out set
			if r.Global {
				out.merge(f.anywhere())
			}
			f.deliver(in, i, out, r.holds)
		}
		return
	}
	through := func(w Why) reason {
		return func() Why { return Why{Path: append([]string{callee}, w.Path...), What: w.What, At: w.At} }
	}
	// given lists the regions a part of an operand is here.
	beyond := make([]set, len(args))
	given := func(p part) set {
		o := p / 2
		switch {
		case o >= len(args):
			return nil
		case p == surface(o):
			return args[o]
		case beyond[o] == nil:
			beyond[o] = append(set{}, append(f.reach(f.held(args[o], nil)), 0)...)
		}
		return beyond[o]
	}
	all := func(ps set) set {
		var out set
		for p := range ps.all {
			out.merge(given(p))
		}
		return out
	}
	for p, cells := range inOrder(s.writes) {
		to := given(p)
		for r := range to.all {
			if f.plain.has(r) {
				f.change(r)
			}
		}
		if !slices.ContainsFunc(slices.Collect(to.all), func(r int) bool { return r == f.global || r < f.params && !f.isLost(r) }) {
			continue
		}
		for c, w := range cells {
			f.write(to, c, through(w))
		}
	}
	if len(s.GlobalWrites) > 0 {
		global := f.reach(setOf(f.global))
		for c, w := range s.GlobalWrites {
			f.write(global, c, through(w))
		}
	}
	for p, w := range inOrder(s.unknown) {
		f.lose(given(p), through(w))
	}
	for p, w := range inOrder(s.global) {
		f.put(setOf(f.global), given(p), nil, through(w))
	}
	for p := range inOrder(s.lends) {
		f.put(given(p), f.anywhere(), nil, noReason)
	}
	if s.raw {
		f.setRaw()
	}
	// All the callee made is one object, which may hold itself.
	made := setOf()
	if len(s.installs) > 0 || slices.ContainsFunc(s.Results, func(r Result) bool { return r.Fresh && !r.fails }) {
		made = setOf(f.site(callObject{in, -1}))
		f.calm = rest(f.calm, made)
		f.code[f.site(callObject{in, -1})] = anyCode
		f.put(made, made, nil, noReason)
		leads := s.leaks || len(s.lends) > 0
		for _, r := range s.Results {
			if r.Fresh && !r.fails {
				f.put(made, all(r.in), nil, noReason)
				leads = leads || r.leadsGlobal
			}
		}
		for p := range inOrder(s.installs) {
			for o, by := range inOrder(s.kept) {
				if _, ok := by[p]; ok {
					f.put(made, given(o), nil, noReason)
				}
			}
			f.put(given(p), made, nil, noReason)
		}
		if leads {
			f.put(made, f.anywhere(), nil, noReason)
		}
		if s.leaks {
			f.put(setOf(f.global), made, nil, noReason)
		}
		if s.wraps && f.wrapsMemory(s, values, given) {
			f.calm.merge(made)
		}
	}
	for o, by := range inOrder(s.kept) {
		for into, w := range inOrder(by) {
			f.put(given(into), given(o), nil, through(w))
		}
	}
	handed := map[hand][]set{}
	for h, parts := range s.handed {
		to := hand{on: h.on, method: h.method, pkg: h.pkg}
		for len(handed[to]) <= h.param {
			handed[to] = append(handed[to], nil)
		}
		handed[to][h.param].merge(all(parts))
		if h.method == "As" {
			// The target is a variable that holds one of the parts.
			target := setOf(f.site(argument{in, callee, h}))
			f.put(target, all(parts), nil, noReason)
			handed[to][h.param].merge(target)
		}
	}
	for p, runs := range inOrder(s.runs) {
		if p/2 >= len(args) {
			continue
		}
		for _, run := range slices.SortedFunc(maps.Keys(runs), CompareRuns) {
			w := runs[run]
			with := handed[hand{on: p, method: run.Method, pkg: run.pkg}]
			if run.Method == "" {
				f.callValue(nil, given(p), p%2 == 1, with, through(w), pos)
				continue
			}
			if o := p / 2; o < len(values) && f.encodesItself(values[o], run) {
				continue
			}
			types := holding{"": nil}
			if o := p / 2; p == surface(o) && o < len(values) {
				types = f.dynamic(values[o])
			}
			on, among := given(p), p%2 == 1
			if among {
				// A value inside can be in the one the operand itself holds.
				on = slices.Clone(on)
				for r := range args[p/2].all {
					if f.boxes[r] != nil {
						on.add(r)
					}
				}
			}
			f.runMethod(nil, run, on, among, types, with, through(w), pos)
		}
	}
	for p := range s.opened {
		to := given(p)
		for r := range to.all {
			if r < f.params {
				f.s.opened[r] = true
			}
		}
	}
	for p, ts := range s.asserts {
		for t := range ts {
			f.asserts(given(p), t)
		}
	}
	for i, r := range s.Results {
		if r.fails {
			f.deliver(in, i, f.failure(in, i, s, values, given), r.holds)
			continue
		}
		out := all(r.is)
		if r.Global {
			out.merge(f.anywhere())
		}
		if r.Fresh {
			out.merge(made)
		}
		if r.plain {
			plain := f.site(callObject{in, i})
			f.plain.add(plain)
			f.hold(plain, all(r.in))
			if r.leadsGlobal {
				f.hold(plain, f.anywhere())
			}
			out.add(plain)
		}
		if r.inert {
			site := f.site(callObject{in, i})
			f.code[site] = codes{"inert": inert}
			out.add(site)
		}
		f.deliver(in, i, out, r.holds)
	}
}

// inOrder ranges over what is known of each part in order, so that the reason
// kept where there are several is always the same.
func inOrder[V any](m map[part]V) iter.Seq2[part, V] {
	return func(yield func(part, V) bool) {
		for _, p := range slices.Sorted(maps.Keys(m)) {
			if !yield(p, m[p]) {
				return
			}
		}
	}
}

// callObject keys the object that stands for all a call makes, where result is
// -1, or for a function known to do nothing that it gives back as a result.
type callObject struct {
	in     ssa.Instruction
	result int
}

// argument keys the target a callee gives to the method As of an error.
type argument struct {
	in     ssa.Instruction
	callee string
	hand   hand
}

// inert is the code of a function that changes nothing.
var inert = &code{name: "inert"}

func (f *flow) builtin(in ssa.Instruction, name string, c *ssa.CallCommon, pos token.Pos) {
	switch name {
	case "append":
		// It writes into the array it is given where that has room.
		into := f.of(c.Args[0])
		v := in.(ssa.Value)
		site := setOf(f.site(in))
		f.grow(v, site)
		f.grow(v, into)
		f.writeAll(into, f.location(elem(c.Args[0].Type())), because("it appends to the slice, which may have room", f.at(pos)))
		elemType := elem(c.Args[0].Type())
		as := elemType
		f.put(site, f.held(into, as), as, noReason)
		if refers(c.Args[1].Type()) {
			src := f.of(c.Args[1])
			if t := elem(c.Args[1].Type()); t == nil || refers(t) {
				kept := f.held(src, t)
				f.put(site, kept, as, noReason)
				f.put(into, kept, as, because("it appends it to a slice", f.at(pos)))
			}
		}
	case "copy":
		f.writeAll(f.of(c.Args[0]), f.location(elem(c.Args[0].Type())), because("it copies into the slice", f.at(pos)))
		if t := elem(c.Args[1].Type()); refers(c.Args[1].Type()) && (t == nil || refers(t)) {
			f.put(f.of(c.Args[0]), f.held(f.of(c.Args[1]), t), t, because("it copies it into a slice", f.at(pos)))
		}
	case "clear", "delete", "close":
		cells := f.location(c.Args[0].Type())
		if t := elem(c.Args[0].Type()); t != nil && name == "clear" {
			cells = f.location(t)
		} else if parametric(c.Args[0].Type()) {
			cells = f.location(nil)
		}
		f.writeAll(f.of(c.Args[0]), cells, because("it calls "+name+" on it", f.at(pos)))
	case "recover":
		if v, ok := in.(ssa.Value); ok {
			f.grow(v, setOf(f.global))
		}
	case "min", "max", "len", "cap", "print", "println", "real", "imag", "complex", "ssa:wrapnilchk", "ssa:deferstack":
		if v, ok := in.(ssa.Value); ok && name == "ssa:wrapnilchk" {
			f.grow(v, f.of(c.Args[0]))
		}
	default:
		// unsafe.Slice, unsafe.String and the like keep the pointer.
		f.setRaw()
		if v, ok := in.(ssa.Value); ok {
			for _, a := range c.Args {
				f.grow(v, f.of(a))
			}
			if name == "StringData" {
				// Nothing says what a string was made of.
				f.grow(v, setOf(f.global))
			}
		}
	}
}

func nameOf(fn *ssa.Function) string {
	if o := fn.Origin(); o != nil {
		fn = o
	}
	if obj := declared(fn); obj != nil {
		return obj.FullName()
	}
	return fn.String()
}
