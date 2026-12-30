package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"iter"
	"maps"
	"slices"

	"go.kenn.io/go2tla/internal/effects"
)

// A call outside the package may change what it is given. The summary of the
// function it calls says what that function writes, keeps and runs, read from
// its source (see package effects). The model holds only some memory, so a
// write matters only where the operand leads to memory of that kind that the
// model looks into:
//
//   - an operand that leads there itself is judged here, from its type;
//   - what an interface holds is known only as the model runs, so the check
//     stops there (see judgeChanges);
//   - one the function keeps is judged with every later call that can write
//     through what keeps it (see judgeKept).

// summaryOf gives the summary of fn and the operand the argument at index is
// in it (-1 for what a method is called on). It gives nil for a method of an
// interface.
func (l *lowerer) summaryOf(call *ast.CallExpr, fn *types.Func, index int) (*effects.Summary, int) {
	sig := fn.Signature()
	if n := sig.Params().Len(); sig.Variadic() && index >= n {
		index = n - 1
	}
	if sig.Recv() != nil {
		index++
		if types.IsInterface(sig.Recv().Type()) {
			return nil, index
		}
	}
	s := l.pkg.Effects.Of(fn)
	if call != nil && generic(fn) {
		s = s.Instantiate(l.calledArgs(call, fn))
	}
	return s, index
}

// judges reports an operand the summaries decide: one of a function no table
// lists, that can lead to memory.
func (l *lowerer) judges(fn *types.Func, e ast.Expr) bool {
	if l.pkg.Effects == nil || fn == nil || fn.Pkg() == nil || ruleFor(writerKey(fn)).kind != unlisted || syncFamily(fn.Pkg()) {
		return false
	}
	tv := l.info.value(e)
	return tv.Type != nil && !tv.IsNil() && tv.Value == nil && effects.Refers(tv.Type)
}

// changedOutside says why a call may change what it is called on or given, by
// the source of the function it calls, or gives "". It only adds to what the
// other rules refuse.
func (l *lowerer) changedOutside(call *ast.CallExpr, fn *types.Func, receiver ast.Expr, callbacks map[int]bool) string {
	recv := fn.Signature().Recv()
	if l.pkg.Effects != nil && fn.Pkg() != nil && !syncFamily(fn.Pkg()) && (recv == nil || !types.IsInterface(recv.Type())) && !slices.Contains(l.outsideFuncs, fn.Origin()) {
		l.outsideFuncs = append(l.outsideFuncs, fn.Origin())
	}
	spelled := func(e ast.Expr) string {
		return types.ExprString(e) + ", a " + types.TypeString(l.info.TypeOf(e), l.qualify) + ", "
	}
	if receiver != nil && recv != nil {
		if why := l.judgeOperand(call, fn, receiver, -1, callbacks != nil); why != "" {
			return "called on " + spelled(receiver) + why
		}
	}
	for i, arg := range call.Args {
		if callbacks[i] {
			continue
		}
		if why := l.judgeOperand(call, fn, arg, i, callbacks != nil); why != "" {
			return "given " + spelled(arg) + why
		}
	}
	return ""
}

// judgeOperand says why a call may change the operand e at index, or gives "".
// callback is set where the check runs the function the call is given.
func (l *lowerer) judgeOperand(call *ast.CallExpr, fn *types.Func, e ast.Expr, index int, callback bool) string {
	pointer := false
	if recv := fn.Signature().Recv(); recv != nil && index < 0 {
		_, pointer = receiverOf(recv)
	}
	if !l.judges(fn, e) && !(pointer && l.pkg.Effects != nil && ruleFor(writerKey(fn)).kind == unlisted) {
		return ""
	}
	mem := l.memory(e, pointer)
	l.memoryUse().narrow(&mem)
	t := l.info.TypeOf(e)
	if index >= 0 && variadicElement(call, fn, index) {
		// The operand of the call is the slice Go makes, which leads to e.
		mem.Beyond = maps.Clone(mem.Cells)
	}
	if l.modelled(fn, e, index) {
		return ""
	}
	name := l.calleeName(fn)
	if len(mem.Cells) == 0 && (!mem.Hidden || types.IsInterface(t)) && !mem.Code {
		// The operand leads to nothing the package reads. It may still lead to
		// an object that keeps something else, which judgeKept asks about.
		if len(mem.Holders) > 0 || types.IsInterface(t) {
			l.holderCalls = append(l.holderCalls, func() { l.keepsFor(call, fn, e, index, mem, name) })
		}
		return ""
	}
	s, o := l.summaryOf(call, fn, index)
	if s == nil {
		if index < 0 {
			// The method runs on whatever library object the interface holds.
			l.holderWrites = append(l.holderWrites, holderWrite{l.holder(l.info.TypeOf(e)), name, effects.Running(fn), 0})
		}
		if index < 0 || effects.Promised(fn) || ruleFor(writerKey(fn)).fillsInto(fn, l.info.TypeOf(e), index) {
			return ""
		}
		if len(mem.Cells) > 0 {
			return "which " + name + " may change: it is a method of an interface, and the check does not know what holds it"
		}
		return ""
	}
	if why := memoryChange(mem, s, o, name, callback || l.handsOff(call, fn, s, o, mem)); why != "" {
		return why
	}
	if _, isFunc := t.Underlying().(*types.Signature); mem.Code && !isFunc && !callback {
		itself, inside := s.Runs(o)
		w, ok := itself[effects.Run{}]
		if !ok {
			w, ok = inside[effects.Run{}]
		}
		if !ok {
			w, ok = s.Unknown(o)
		}
		if ok {
			return "which leads to a function " + name + " runs: " + w.String()
		}
	}
	// A slice of interfaces spread into the call is judged by its elements,
	// where the call runs (see guardChanges).
	held, spread := argumentType(call, index, t)
	spread = spread && types.IsInterface(held)
	if mem.Hidden && !types.IsInterface(t) && !spread && (touchesHeld(s, o) || runsMethods(s, o)) {
		// The types the program puts in an interface are known once it is all
		// read.
		l.hiddenOperands = append(l.hiddenOperands, l.kept(call, fn, e, mem, func(held effects.Memory) string {
			why := memoryChange(held, s, o, name, callback)
			for _, box := range l.p.boxes {
				if why == "" && !box.library {
					why = l.runChange(box.typ, held, s, o, name, true, false)
				}
			}
			if why != "" {
				why = "which holds an interface, " + why
			}
			return why
		}))
	}
	if !types.IsInterface(t) {
		if why := l.runChange(t, mem, s, o, name, variadicElement(call, fn, index), false); why != "" {
			return why
		}
	}
	return l.keepsFor(call, fn, e, index, mem, name)
}

// variadicElement reports an argument that Go puts in the slice it makes for
// the last parameter.
func variadicElement(call *ast.CallExpr, fn *types.Func, index int) bool {
	sig := fn.Signature()
	return sig.Variadic() && !call.Ellipsis.IsValid() && index >= sig.Params().Len()-1
}

// handsOff reports an operand the call only gives to methods of other
// operands, whose types the call names, and that leave it as it was.
func (l *lowerer) handsOff(call *ast.CallExpr, fn *types.Func, s *effects.Summary, o int, mem effects.Memory) bool {
	hands := s.Hands(o)
	shift := 0
	if fn.Signature().Recv() != nil {
		shift = 1
	}
	for _, h := range hands {
		arg := h.On - shift
		if !h.Itself || arg < 0 || arg >= len(call.Args) {
			return false
		}
		t := l.info.TypeOf(call.Args[arg])
		if types.IsInterface(t) {
			return false
		}
		m, ms := l.pkg.Effects.MethodOf(t, h.Run)
		if m == nil || memoryChange(mem, ms, h.Param+1, l.calleeName(m), false) != "" {
			return false
		}
	}
	return len(hands) > 0
}

// KnownReader reports a method the call policy knows to leave what it is
// called on as it was.
func KnownReader(fn *types.Func) bool {
	recv := fn.Signature().Recv()
	return recv != nil && (ruleFor(writerKey(fn)).kind == readsReceiver || opaqueHandle(recv.Type()))
}

// runChange says what the methods the call runs on a value of type t may
// change. One of the module must only read, and one of a library must write
// nothing in mem. behind is set where the operand leads to the value, as a list
// or an interface in it does. With library set, methods of the module do not
// count.
func (l *lowerer) runChange(t types.Type, mem effects.Memory, s *effects.Summary, o int, name string, behind, library bool) string {
	itself, inside := s.Runs(o)
	if why := l.runsOn(t, itself, mem, name, library); why != "" || len(inside) == 0 {
		return why
	}
	if behind {
		if why := l.runsOn(t, inside, mem, name, library); why != "" {
			return why
		}
	}
	// A printer or an encoder calls them on a value in a field or an element too.
	inside = maps.Clone(inside)
	maps.DeleteFunc(inside, func(r effects.Run, _ effects.Why) bool { return !r.Nested })
	if len(inside) == 0 {
		return ""
	}
	if library && (stringMethod(t) != nil || formats(t)) {
		return "" // fmt prints what that gives, and looks no further
	}
	for _, t := range effects.Within(t) {
		if why := l.runsOn(t, inside, mem, name, library); why != "" {
			return why
		}
	}
	return ""
}

func (l *lowerer) runsOn(t types.Type, runs map[effects.Run]effects.Why, mem effects.Memory, name string, library bool) string {
	for run, w := range allRuns(runs, nil) {
		if run.Method == "" {
			continue
		}
		m, ms := l.pkg.Effects.MethodOf(t, run)
		if m == nil || m.Pkg() == nil {
			continue
		}
		if !l.inModule(m.Pkg().Path()) {
			if why := memoryChange(mem, ms, 0, run.Method, false); why != "" {
				return "on which " + name + " may call " + run.Method + ", " + why
			}
			continue
		}
		if library {
			continue
		}
		proof := methodReader{l: l, seen: map[string]bool{}}
		if _, _, why := proof.checkMethod(m); why != "" {
			return "and " + name + " may run " + l.calleeName(m) + " (" + w.String() + "), which " + why
		}
	}
	return ""
}

// modelled reports an operand the call writes into where the model writes a
// value of its own there, or a slice only the caller holds.
func (l *lowerer) modelled(fn *types.Func, e ast.Expr, index int) bool {
	t := l.info.TypeOf(e)
	// Only the caller holds the array of such a slice, but the elements may
	// lead to what others hold.
	s, _ := t.Underlying().(*types.Slice)
	owned := s != nil && !effects.Refers(s.Elem()) && l.sliceWriter(fn, t, index) && l.ownedSlice(e)
	return ruleFor(writerKey(fn)).fillsInto(fn, t, index) || owned || len(l.ownFields(fn, index)) > 0
}

// memory gives what an operand leads to. New memory, as a literal's own, is
// nothing the scenario holds, so only what is put in it counts.
func (l *lowerer) memory(e ast.Expr, address bool) effects.Memory {
	var m effects.Memory
	e = ast.Unparen(e)
	if tv := l.info.value(e); tv.IsNil() || tv.Value != nil {
		return m
	}
	switch x := e.(type) {
	case *ast.CompositeLit:
		return l.literalMemory(x)
	case *ast.UnaryExpr:
		if lit, ok := ast.Unparen(x.X).(*ast.CompositeLit); ok && x.Op == token.AND {
			return l.literalMemory(lit)
		}
	case *ast.CallExpr:
		if l.fresh(x) && len(x.Args) == 1 && l.info.value(x.Args[0]).IsValue() {
			// new(value) keeps what the value leads to.
			m.Merge(l.memory(x.Args[0], false))
			maps.Copy(m.Beyond, m.Cells)
			return m
		}
		if l.fresh(x) || l.info.makesSlice(x) && grown(l.info.base, x) == nil {
			return m
		}
		if given, ok := l.sampledResult(x); ok {
			// Nothing the scenario holds leads to a result it uses in place, but
			// for what the call was given.
			for _, in := range given {
				m.Merge(l.memory(in, false))
			}
			back := l.behind(l.info.TypeOf(e))
			m.Only(back.Cells)
			m.Beyond, m.Holders = maps.Clone(m.Cells), back.Holders
			return m
		}
	}
	t := l.info.TypeOf(e)
	if address {
		if _, ok := t.Underlying().(*types.Pointer); !ok {
			t = types.NewPointer(t)
		}
	}
	return l.behind(t)
}

// sampledResult reports a call whose result the model makes up, so that asking again
// gives another, and lists what the call is on and given.
func (l *lowerer) sampledResult(call *ast.CallExpr) ([]ast.Expr, bool) {
	fun, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok || l.plan != nil {
		return nil, false
	}
	var given []ast.Expr
	fn, _ := l.info.use(fun.Sel).(*types.Func)
	if sel := l.selection(fun); sel != nil {
		if sel.Kind() != types.MethodVal {
			return nil, false
		}
		fn, _ = sel.Obj().(*types.Func)
		given = append(given, fun.X)
	}
	if fn == nil || fn.Pkg() == nil || fn.Pkg() == l.pkg.Pkg || syncFamily(fn.Pkg()) || l.pkg.decls[fn.Origin()] != nil || l.stubFor(fn) != nil || ruleFor(writerKey(fn)).kind != unlisted {
		return nil, false
	}
	if recv := fn.Signature().Recv(); recv != nil {
		if iface, ok := recv.Type().Underlying().(*types.Interface); ok {
			// A type of the package may give back what it holds, or anything
			// else its method reads. One that only embeds the interface asks
			// what it holds, which counts as given.
			own := func(im implementer) bool { return !im.promoted || im.decl != nil }
			if isContext(recv.Type()) || slices.ContainsFunc(l.implementers(iface, fn.Name()), own) {
				return nil, false
			}
		}
	}
	for _, arg := range call.Args {
		if _, ok := l.info.TypeOf(arg).Underlying().(*types.Signature); ok {
			return nil, false
		}
		given = append(given, arg)
	}
	return given, true
}

func (l *lowerer) literalMemory(lit *ast.CompositeLit) effects.Memory {
	var m effects.Memory
	t := l.info.TypeOf(lit)
	var elem types.Type
	st, _ := t.Underlying().(*types.Struct)
	switch u := t.Underlying().(type) {
	case *types.Slice:
		elem = u.Elem()
	case *types.Array:
		elem = u.Elem()
	case *types.Map:
		elem = u.Elem()
	}
	for i, elt := range lit.Elts {
		to := elem
		if st != nil {
			field, value := literalField(l.info, st, i, elt)
			if field != nil {
				to, elt = field.Type(), value
			}
		} else if kv, ok := elt.(*ast.KeyValueExpr); ok {
			if _, isMap := t.Underlying().(*types.Map); isMap {
				m.Merge(l.memory(kv.Key, false))
			}
			elt = kv.Value
		}
		m.Merge(l.memory(elt, false))
		// What goes in an interface has methods a call may run.
		if to != nil && types.IsInterface(to) && !l.info.value(elt).IsNil() {
			m.Hidden = true
		}
	}
	// What the literal is given lies beyond it, or in it where it is a struct.
	maps.Copy(m.Beyond, m.Cells)
	return m
}

// atomicValue reports a type of sync/atomic, or a pointer to one, whose methods
// the model runs as Go does.
func atomicValue(t types.Type) bool {
	path, _ := pointerName(t)
	if n, ok := types.Unalias(t).(*types.Named); ok && n.Obj().Pkg() != nil {
		path = n.Obj().Pkg().Path()
	}
	return path == "sync/atomic"
}

// closed reports a type whose memory the model does not look into: a library
// struct, or a pointer to one, with no field code outside its package can
// name. The model does compare such a struct where the package holds it by
// value, so a pointer to one whose address the package takes is open, unless
// Go cannot compare it.
func (l *lowerer) closed(t types.Type) bool {
	if isTime(t) || atomicValue(t) {
		return false
	}
	if isTemplate(t) {
		return true
	}
	named, pointer := types.Unalias(t), false
	if p, ok := named.(*types.Pointer); ok {
		named, pointer = types.Unalias(p.Elem()), true
	}
	n, ok := named.(*types.Named)
	if !ok || n.Obj().Pkg() == nil || n.Obj().Pkg() == l.home.Pkg {
		return false
	}
	st, ok := n.Underlying().(*types.Struct)
	if !ok || !sealed(st, nil) {
		return false
	}
	return !pointer || !types.Comparable(n) || !l.pkg.addressTaken()[n.Obj()]
}

// behind walks what a value of type t leads to that the package can reach.
func (l *lowerer) behind(t types.Type) effects.Memory {
	return effects.Behind(t, l.closed, l.named)
}

// named reports a field the package's code names, or reads in a struct it
// compares.
func (l *lowerer) named(field effects.Cell) bool {
	u := l.memoryUse()
	return u.contract || u.fields[field] || u.reads[field]
}

func allRuns(itself, inside map[effects.Run]effects.Why) iter.Seq2[effects.Run, effects.Why] {
	return func(yield func(effects.Run, effects.Why) bool) {
		for _, m := range []map[effects.Run]effects.Why{itself, inside} {
			for _, r := range slices.SortedFunc(maps.Keys(m), effects.CompareRuns) {
				if !yield(r, m[r]) {
					return
				}
			}
		}
	}
}

// addressTypes lists the types the package takes the address of a value of,
// by & or by calling a method with a pointer receiver.
func (pkg Package) addressTypes() map[*types.TypeName]bool {
	taken, info := map[*types.TypeName]bool{}, pkg.Info
	add := func(e ast.Expr) {
		if _, lit := ast.Unparen(e).(*ast.CompositeLit); lit {
			return
		}
		if named, ok := types.Unalias(info.TypeOf(e)).(*types.Named); ok {
			taken[named.Obj()] = true
		}
	}
	for _, f := range pkg.Files {
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.UnaryExpr:
				if x.Op == token.AND {
					add(x.X)
				}
			case *ast.SelectorExpr:
				if sel := info.Selections[x]; sel != nil && sel.Kind() == types.MethodVal {
					if _, pointer := receiverOf(sel.Obj().(*types.Func).Signature().Recv()); pointer {
						add(x.X)
					}
				}
			}
			return true
		})
	}
	return taken
}

// A library may keep what it is given in an object only it looks into, as a
// bytes.Buffer keeps the slice it was made of. The model knows such an object
// by its type alone, so what one object of a type keeps, every object of the
// type may.

// An interface is a holder by its own type. A value moves from one interface to
// another where the first has the methods of the second (see interfaceEdges).

// globalHolder stands for the package variables of every library.
const globalHolder = "package variable"

type globalWrite struct {
	name   string
	writes map[effects.Cell]effects.Why
}

type keptOperand struct {
	call         *ast.CallExpr
	named        string // the call as a message names it
	takes        string // how the call has the operand
	expr, spells string
	remedy       string
	why          string
	mem          effects.Memory
	holder       string
	judge        func(effects.Memory) string
}

func (l *lowerer) kept(call *ast.CallExpr, fn *types.Func, e ast.Expr, mem effects.Memory, judge func(effects.Memory) string) keptOperand {
	takes := "is called on"
	if slices.Contains(call.Args, e) {
		takes = "is given"
	}
	return keptOperand{
		takes: takes,
		call:  call, named: l.called(call, fn), expr: types.ExprString(e), spells: types.TypeString(l.info.TypeOf(e), l.qualify),
		remedy: l.advice(call, fn), mem: mem, judge: judge,
	}
}

// holderWrite is a call given an object that may keep what an earlier call
// was given, with all it does to the object.
type holderWrite struct {
	holder, name string
	sum          *effects.Summary
	operand      int
}

// holderEdge says that one holder keeps another, and whether only in
// interfaces.
type holderEdge struct {
	from, to string
	hidden   bool
}

// keepsFor notes what the call keeps of the operand and where, and what it
// may write through an object that keeps something.
func (l *lowerer) keepsFor(call *ast.CallExpr, fn *types.Func, e ast.Expr, index int, mem effects.Memory, name string) string {
	s, o := l.summaryOf(call, fn, index)
	if s == nil {
		if index < 0 || effects.Promised(fn) {
			return ""
		}
		// Nothing says which method runs, so it may write what the operand
		// keeps. One given as an interface is judged by what that holds.
		if types.IsInterface(l.info.TypeOf(e)) {
			return ""
		}
		s = effects.Lost(fn)
	}
	sig := l.calledSig(call, fn)
	from := slices.Sorted(maps.Keys(mem.Holders))
	if own := l.holder(l.info.TypeOf(e)); !slices.Contains(from, own) {
		from = append(from, own)
	}
	for _, h := range from {
		l.holderWrites = append(l.holderWrites, holderWrite{h, name, s, o})
	}
	keep := func(h, why string, hidden bool, mem effects.Memory) {
		for _, f := range from {
			if edge := (holderEdge{f, h, hidden}); !slices.Contains(l.holderEdges, edge) {
				l.holderEdges = append(l.holderEdges, edge)
			}
		}
		if len(mem.Cells) == 0 {
			return
		}
		k := l.kept(call, fn, e, mem, nil)
		k.why, k.holder = why, h
		l.keptOperands = append(l.keptOperands, k)
	}
	if w, itself, ok := s.Global(o); ok {
		kept := mem
		if !itself {
			kept.Cells = mem.Beyond
		}
		keep(globalHolder, w.String(), false, kept)
	}
	shift := 0
	if sig.Recv() != nil || fn.Signature().Recv() != nil {
		shift = 1
	}
	// An option gives up what it holds to the object it is applied to.
	hidden := behindInterface(fn, o) && !s.Opens(o)
	for into, w := range s.Keepers(o) {
		var t types.Type
		if into < shift {
			t = fn.Signature().Recv().Type()
		} else if into-shift < sig.Params().Len() {
			t = sig.Params().At(into - shift).Type()
		}
		if t == nil {
			continue
		}
		// It may be in any object the operand leads to.
		kept := mem
		if !w.Itself {
			kept.Cells = mem.Beyond
		}
		for _, h := range l.holdersBehind(t) {
			keep(h, w.String(), hidden, kept)
		}
	}
	for i, r := range s.Results {
		if !r.Gives(o) || i >= sig.Results().Len() {
			continue
		}
		t := sig.Results().At(i).Type()
		if !effects.Refers(t) || l.discards(call, i) {
			continue
		}
		// The model takes what a result points at to be new memory.
		writes := l.memoryUse().writes
		for c := range effects.Pointed(t) {
			if mem.Cells[c] && writes[c] {
				return "which " + name + " may give back a part of, so the check cannot follow what a later write through the result changes"
			}
		}
		for _, h := range l.holdersBehind(t) {
			keep(h, "", hidden, mem)
		}
	}
	return ""
}

// holdersBehind names the objects a value of type t is and leads to.
func (l *lowerer) holdersBehind(t types.Type) []string {
	own := l.holder(t)
	out := []string{own}
	for _, h := range slices.Sorted(maps.Keys(l.behind(t).Holders)) {
		if h != own {
			out = append(out, h)
		}
	}
	return out
}

// behindInterface reports an operand the function takes as an interface. What
// keeps it then writes it only in a method it calls, or after it asks for the
// operand's type.
func behindInterface(fn *types.Func, o int) bool {
	if fn.Signature().Recv() != nil {
		o--
	}
	param := paramType(fn.Signature(), o)
	return param != nil && types.IsInterface(param)
}

// judgeKept refuses a call that keeps an operand in an object a later call can
// write it through, and one that may change what an interface inside the
// operand holds.
func (l *lowerer) judgeKept() {
	if len(l.hiddenOperands) > 0 {
		held := l.boxedMemory()
		for _, k := range l.hiddenOperands {
			l.refuseKept(k, k.judge(held))
		}
	}
	if len(l.keptOperands) == 0 {
		return
	}
	for _, note := range l.holderCalls {
		note()
	}
	if l.keptGlobally() {
		// Whatever a package variable keeps, any call may write.
		for _, fn := range l.outsideFuncs {
			if s := l.pkg.Effects.Of(fn); len(s.GlobalWrites) > 0 {
				l.globalWrites = append(l.globalWrites, globalWrite{l.calleeName(fn), s.GlobalWrites})
			}
		}
	}
	between := l.interfaceEdges()
	for _, k := range l.keptOperands {
		// A stub for one of the calls cannot give the object that keeps it.
		k.remedy = "move both calls into a function of the package, and give that function a stub"
		l.refuseKept(k, l.keptChange(k, between))
	}
}

// keptGlobally reports an operand a package variable of a library may keep.
func (l *lowerer) keptGlobally() bool {
	return slices.ContainsFunc(l.keptOperands, func(k keptOperand) bool { return k.holder == globalHolder }) ||
		slices.ContainsFunc(l.holderEdges, func(e holderEdge) bool { return e.to == globalHolder && !e.hidden })
}

// boxedMemory is what the values of every type the program puts in an interface
// lead to.
func (l *lowerer) boxedMemory() effects.Memory {
	var held effects.Memory
	for _, b := range l.p.boxes {
		if !b.library {
			held.Merge(l.behind(b.typ))
		}
	}
	l.memoryUse().narrow(&held)
	// The box may be in the operand, or beyond it.
	maps.Copy(held.Beyond, held.Cells)
	return held
}

func (l *lowerer) refuseKept(k keptOperand, why string) {
	if why == "" {
		return
	}
	l.refuse(k.call.Pos(), "%s is outside the package the check reads, and %s %s, a %s, %s: %s", k.named, k.takes, k.expr, k.spells, why, k.remedy)
}

// holder names the object a value of type t is, or points to, and keeps the type
// for the name.
func (l *lowerer) holder(t types.Type) string {
	name := effects.HolderName(t)
	if l.holderTypes == nil {
		l.holderTypes = map[string]types.Type{}
	}
	l.holderTypes[name] = t
	return name
}

// interfaceEdges says which holders a value of each type in an interface, and
// each interface, may be found in.
func (l *lowerer) interfaceEdges() []holderEdge {
	var held []types.Type
	for _, name := range slices.Sorted(maps.Keys(l.holderTypes)) {
		held = append(held, l.holderTypes[name])
	}
	for _, b := range l.p.boxes {
		if !b.library {
			l.holder(b.typ)
			held = append(held, b.typ)
		}
	}
	var edges []holderEdge
	for _, t := range held {
		for _, i := range held {
			iface, ok := i.Underlying().(*types.Interface)
			if !ok || t == i {
				continue
			}
			asked := types.IsInterface(t) && slices.ContainsFunc(l.p.asserted, func(a *types.Interface) bool { return types.Identical(a, iface) })
			if asked || types.Implements(t, iface) {
				edges = append(edges, holderEdge{effects.HolderName(t), effects.HolderName(i), !types.IsInterface(t)})
			}
		}
	}
	return edges
}

// step is one object on the way from what keeps the operand to what a call is
// given.
type step struct {
	holder string
	hidden bool // the next one keeps it only in an interface
}

func (l *lowerer) keptChange(k keptOperand, between []holderEdge) string {
	edges := append(slices.Clone(l.holderEdges), between...)
	// A way that no interface hides says more than one that an interface does.
	seen := map[step]bool{}
	var found string
	var visit func(way []step)
	visit = func(way []step) {
		at := way[len(way)-1].holder
		here := step{at, slices.ContainsFunc(way, func(s step) bool { return s.hidden })}
		if seen[here] || found != "" {
			return
		}
		seen[here] = true
		if at == globalHolder && !here.hidden {
			for _, w := range l.globalWrites {
				if _, why, ok := effects.Touches(w.writes, k.mem.Cells); ok {
					found = "which it keeps after it returns (" + k.why + "), and " + w.name + " may write later: " + why.String()
					return
				}
			}
		}
		for _, w := range l.holderWrites {
			if w.holder != at {
				continue
			}
			if why := l.writesThrough(way, w.sum, w.operand, k.mem.Cells, map[*types.Func]bool{}); why != "" {
				found = "which " + at + " may keep, and " + w.name + " may write later: " + why
				return
			}
		}
		for _, e := range edges {
			if e.from == at {
				next := slices.Clone(way)
				next[len(next)-1].hidden = e.hidden
				visit(append(next, step{holder: e.to}))
			}
		}
	}
	visit([]step{{holder: k.holder}})
	return found
}

// writesThrough says how a call given the last object of way may write what
// the first keeps, or "". An object kept only in an interface is out of reach
// but for the methods the call runs on it, unless the call asks for its type.
func (l *lowerer) writesThrough(way []step, s *effects.Summary, o int, cells map[effects.Cell]bool, called map[*types.Func]bool) string {
	// Code the analysis does not see may ask for any type.
	if w, ok := s.Unknown(o); ok {
		return w.String()
	}
	behind := -1
	for i := range len(way) - 1 {
		if way[i].hidden && !s.Asserts(o, way[i].holder) {
			behind = i
		}
	}
	if behind < 0 {
		if _, w, ok := effects.Touches(s.Writes(o), cells); ok {
			return w.String()
		}
		// It may still call a method of the last one that does. What an
		// interface holds is a holder of its own.
		behind = len(way) - 1
		if t := l.holderTypes[way[behind].holder]; t == nil || types.IsInterface(t) {
			return ""
		}
	}
	t := l.holderTypes[way[behind].holder]
	itself, inside := s.Runs(o)
	for run, w := range allRuns(itself, inside) {
		if run.Method == "" {
			continue
		}
		if t == nil {
			return "it calls the method " + run.Method + " of a value whose type the check does not know: " + w.String()
		}
		m, ms := l.pkg.Effects.MethodOf(t, run)
		if m == nil || called[m] {
			continue
		}
		called[m] = true
		if why := l.writesThrough(way[:behind+1], ms, 0, cells, called); why != "" {
			return "it calls its method " + run.Method + ": " + why
		}
	}
	return ""
}
