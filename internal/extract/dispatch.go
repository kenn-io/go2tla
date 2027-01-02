package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strings"
)

// A method called on an interface runs the method of the type the
// interface holds. The model holds that type by its name, so the call is
// a branch over the types of the package that implement the interface:
// each one's method is read in place, as any call of the package is, on
// the value the interface holds. A nil interface stops the program, as in
// Go. An interface that holds a type whose method the check does not read
// ends the check.

// implementer is a type of the package that implements an interface.
type implementer struct {
	typeKey
	typ types.Type
	// pointer is set where the interface holds a pointer to the type.
	pointer bool
	method  *types.Func
	decl    *ast.FuncDecl
	// promoted is set where the method comes from an embedded field.
	promoted bool
}

// A nil tag records a receiver considered before the scenario boxed it.
// Keep the actual Go type across retries because distinct types can print alike.
// A retry may give a type another name in the model, so nothing in here holds one:
// keep the typeKey, and ask nameOf where an instruction is written.
type receiverSet struct {
	// types names the types in an interface.
	types   typeNames
	tags    map[typeKey]types.Type
	methods map[interfaceMethod][]implementer
	// makers names the calls whose results the outside call policy made up,
	// where a number can come from one, and asked is set once the lowering
	// asked whether there is any (see numbersMadeUp).
	makers map[string]bool
	asked  bool
	// timeouts says what the scenario does with them (see asksTimeout).
	timeouts timeoutUse
	// causes says what the scenario does with them (see asksCause).
	causes causeUse
	// boxed lists the types the scenario puts in an interface, and ownOnly the
	// methods of interfaces taken to be the package's own (see
	// mayRunLibrary).
	boxed   map[string]types.Type
	ownOnly []interfaceMethod
	// gaps is set once an operation may give a duration of unknown length,
	// and unknowns once one may give a number or a text the model does not
	// know. The scenario is then read again with the tests they need.
	gaps, unknowns bool
	// wides is set once an integer may be past 32 bits (see wideints.go).
	wides bool
	// madeMaps lists the types of map the outside call policy may give whose
	// entries hold a time or a duration, and missed those a lookup may miss in
	// (see knownEntry).
	madeMaps, missed []*types.Map
	// timeBoxes holds, in the order of their identities, the types in an
	// interface that have a method of a time or a duration, and guessing is set once a call of an
	// interface may run a library's method.
	timeBoxes []timeBox
	guessing  bool
}

// The set of method bodies is independent of the receiver tags each
// caller reaches. An instantiated interface can have its own method set.
type interfaceMethod struct {
	iface *types.Interface
	name  string
}

// implementers lists the types of the package, and the pointers to them,
// that implement iface, with their method called name.
func (l *lowerer) implementers(iface *types.Interface, name string) []implementer {
	key := interfaceMethod{iface, name}
	if found, ok := l.receivers.methods[key]; ok {
		return found
	}
	var found []implementer
	for named := range concreteTypes(l.pkg.Pkg) {
		if named.TypeParams().Len() > 0 {
			continue
		}
		for _, t := range []types.Type{named, types.NewPointer(named)} {
			if !types.Implements(t, iface) {
				continue
			}
			obj, index, _ := types.LookupFieldOrMethod(t, true, l.pkg.Pkg, name)
			method, ok := obj.(*types.Func)
			if !ok {
				continue
			}
			of, ok := l.tagType(t)
			if !ok {
				continue
			}
			_, pointer := t.(*types.Pointer)
			found = append(found, implementer{typeKey: of.key(), typ: t, pointer: pointer, method: method, decl: l.pkg.decls[method.Origin()], promoted: len(index) > 1})
		}
	}
	if l.receivers.methods == nil {
		l.receivers.methods = make(map[interfaceMethod][]implementer)
	}
	l.receivers.methods[key] = found
	return found
}

// includeReceiver keeps initialization and dispatch on the same set of
// methods. A call returning an interface may supply an unknown receiver,
// so keep every branch there. For stored values, boxName records each
// type the scenario puts in an interface, including in a later actor.
func (l *lowerer) includeReceiver(receiver ast.Expr, im implementer) bool {
	if boxed := l.receivers.tags[im.typeKey]; boxed != nil {
		return types.Identical(boxed, im.typ)
	}
	l.receivers.tags[im.typeKey] = nil
	_, returned := ast.Unparen(receiver).(*ast.CallExpr)
	return returned
}

// alike gives the other types in an interface that print as one does. The
// policy for calls outside the package would guess what their methods give, and
// a reader of the code would take them for the package's.
func (r *receiverSet) alike(of typeKey) []typeKey {
	var others []typeKey
	for other, t := range r.tags {
		if t != nil && other != of && other.printed == of.printed {
			others = append(others, other)
		}
	}
	slices.SortFunc(others, func(a, b typeKey) int { return strings.Compare(a.identity, b.identity) })
	return others
}

// dispatch lowers a method called on an interface.
func (l *lowerer) dispatch(call *ast.CallExpr, fn *types.Func, receiver ast.Expr, embedded []int) {
	fun, _ := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	iface, _ := fn.Signature().Recv().Type().Underlying().(*types.Interface)
	if fun == nil || iface == nil || len(embedded) > 0 {
		l.refuse(call.Pos(), "%s is a method of an interface reached through an embedded field, which a scenario check does not read yet: call it on the interface itself", l.called(call, fn))
		return
	}
	defer l.argumentsFirst(call)()
	// A method of a context the library made, unless the scenario stubs it.
	if isContext(fn.Signature().Recv().Type()) && l.stubFor(fn) == nil {
		box := l.expr(receiver)
		l.checkNil(call.Pos(), boxedType(box))
		// An empty context answers as Go's does. A call that makes any other
		// context, or samples one, is recorded where it is made.
		if l.contextMethod(call, fn, box) {
			return
		}
		l.approximate(call)
	}
	impls := l.implementers(iface, fn.Name())
	// Error on an error errors.New, fmt.Errorf or errors.Join made gives
	// back its text.
	isError := fn.Name() == "Error" && fn.Pkg() == nil
	// The stub, when there is one, runs where the interface holds no type
	// of the package.
	stub := l.callStub(call, fn)
	// Where neither a type of the package nor a stub can stand in, the
	// interface holds a value of another package, and the outside call
	// policy does.
	guessed := l.unguessable(call, fn, receiver, true)
	if syncFamily(fn.Pkg()) {
		// A method of a sync interface, as sync.Locker's Lock, is never a
		// guess.
		guessed = l.called(call, fn) + " is outside the package the check reads, and is a sync operation, which a scenario check does not guess: give it a stub"
	}
	if len(impls) == 0 && !isError && stub == nil && guessed != "" {
		if l.madeDone(call, fn, receiver) {
			l.approximate(call)
			return
		}
		l.refuse(call.Pos(), "%s is a method of an interface, and no type of the package implements it: %s", l.called(call, fn), strings.Replace(guessed, l.called(call, fn)+" is outside the package the check reads, and ", "it ", 1))
		return
	}
	box := l.heldCallee(call, receiver)
	// Go stops a call on a nil interface. A stub stands in for a value the
	// scenario did not set, so it runs there instead.
	if stub == nil {
		l.checkNil(call.Pos(), boxedType(box))
	}
	outs := l.resultSlots(fn.Signature().Results())
	end := l.label()
	saved, had := l.temps[fun]
	if stub == nil {
		l.libraryErrorMethod(call, fn, iface, box, outs, end)
	}
	for _, t := range impls {
		for _, alike := range l.receivers.alike(t.typeKey) {
			l.halts(call.Pos(), boxedType(box)+" = "+quote(l.nameOf(alike)), "the interface holds a different Go type also named "+t.printed+", whose "+fn.Name()+" method the check does not select,")
		}
		if !l.includeReceiver(receiver, t) {
			continue
		}
		next := l.when(call.Pos(), boxedType(box)+" = "+quote(l.nameOf(t.typeKey)))
		why := ""
		switch {
		case t.decl == nil || t.decl.Body == nil:
			why = "the interface holds a " + t.printed + ", whose " + fn.Name() + " is outside the package the check reads,"
		case t.promoted:
			why = "the interface holds a " + t.printed + ", whose " + fn.Name() + " comes from an embedded field, which a check does not follow through an interface yet,"
		case slices.Contains(l.active, t.method.Origin()):
			// A method that forwards to an interface of its own type, as a
			// wrapper does, reaches itself only where the interface holds
			// that type again. That path ends the check; the others run.
			why = "the interface holds a " + t.printed + ", whose " + fn.Name() + " is already running, and a check does not read a method that reaches itself,"
		}
		if why != "" {
			l.halts(call.Pos(), "TRUE", why)
			l.jump(call.Pos(), end)
			l.mark(next)
			continue
		}
		// The receiver the method gets: what the interface holds, or the
		// struct it points to, which a value receiver copies.
		value := boxedValue(box)
		if of, wants := receiverOf(t.method.Signature().Recv()); t.pointer && !wants {
			l.checkNil(call.Pos(), value)
			// A cell holds its value under a field of its own.
			if k, _ := l.kindOf(of); k.cell() {
				value = "s.h[" + value + "]" + l.cellField(of)
			} else {
				value = l.recordPlace(value, of).read()
			}
		}
		key := l.local("receiver", t.method.Signature().Recv().Type())
		l.update(call.Pos(), write(key)+" = "+value)
		l.saveTemp(fun, key)
		delete(l.results, call)
		if why := l.tryCall(call, func() { l.walk(call, t.method, t.decl, nil, nil) }); why != "" {
			l.emit(call.Pos(), "GoHalt(s, "+quote("the interface holds a "+t.printed+", whose "+fn.Name()+" the check cannot read ("+why+"), at "+l.position(call.Pos()).String())+")")
			l.mark(next)
			continue
		}
		l.copyResults(call, outs)
		l.jump(call.Pos(), end)
		l.mark(next)
	}
	if had {
		l.temps[fun] = saved
	} else {
		delete(l.temps, fun)
	}
	// A type no branch names comes from outside the package: the stub
	// stands in for its method, or the check ends there.
	if stub != nil {
		delete(l.results, call)
		l.stubbed(call, fn, stub, box)
		l.copyResults(call, outs)
	} else if guessed == "" {
		for _, arg := range call.Args {
			l.evaluate(arg)
		}
		l.timeInInterface(call, fn, box, outs, end)
		// A value of another package that reaches what the scenario
		// shares, as a sort.IntSlice of its slice, may be changed by the
		// method.
		l.halts(call.Pos(), boxedType(box)+" \\in GoShares", "the interface holds a value of another package that reaches values the scenario shares, whose "+fn.Name()+" the check cannot follow,")
		l.heldBox = box
		l.ownMethod = !l.mayRunLibrary(iface, fn)
		l.fill(call, fn)
		l.heldBox = ""
		l.guess(call, fn, outs, l.keptResults(call, fn, nil, box))
		l.ownMethod = false
	} else {
		for _, arg := range call.Args {
			l.evaluate(arg)
		}
		l.timeInInterface(call, fn, box, outs, end)
		l.emit(call.Pos(), "GoHalt(s, "+quote("the interface holds a type outside the package the check reads, whose "+fn.Name()+" the check cannot follow, at "+l.position(call.Pos()).String())+")")
	}
	l.mark(end)
	l.setResults(call, outs...)
}

// argumentsFirst makes the checks of a call's arguments, as an index in
// range, before the ones of finding what it runs: where both would stop the
// program, Go stops in the argument. An argument that makes something, as
// []int{xs[i]}, is made here, once, and kept in a slot every function the
// call may run reads it from, until the caller calls what this returns. An
// argument already in a slot, as a deferred call's is, was read before.
func (l *lowerer) argumentsFirst(call *ast.CallExpr) func() {
	var kept []ast.Expr
	for _, arg := range call.Args {
		if _, saved := l.temps[arg]; saved || !makes(l, arg) {
			l.evaluate(arg)
			continue
		}
		key := l.local("argument", l.info.TypeOf(arg))
		l.update(arg.Pos(), write(key)+" = "+l.carry(arg))
		l.saveTemp(arg, key)
		kept = append(kept, arg)
	}
	return func() {
		for _, arg := range kept {
			delete(l.temps, arg)
		}
	}
}

// heldCallee reads the interface or function value once for all branches.
// A deferred call already saved it at the defer statement.
func (l *lowerer) heldCallee(call *ast.CallExpr, e ast.Expr) string {
	if key, ok := l.temps[ast.Unparen(call.Fun)]; ok {
		return read(key)
	}
	key := l.local("callee", l.info.TypeOf(e))
	l.update(call.Pos(), write(key)+" = "+l.expr(e))
	return read(key)
}

// Each possible callee returns into its own slots. The caller reads one
// set of slots whichever branch ran.
func (l *lowerer) resultSlots(results *types.Tuple) []string {
	var outs []string
	for v := range results.Variables() {
		outs = append(outs, l.local("result", v.Type()))
	}
	return outs
}

func (l *lowerer) copyResults(call *ast.CallExpr, outs []string) {
	var clauses []string
	for i, key := range l.results[call] {
		if i < len(outs) {
			clauses = append(clauses, write(outs[i])+" = "+read(key))
		}
	}
	if len(clauses) > 0 {
		l.update(call.Pos(), clauses...)
	}
}

// tryCall reads one possible callee. A refusal in the call itself stays.
// A refusal in the callee only stops the branch that runs it. Undo that
// branch and give the caller the reason to put in its GoHalt.
func (l *lowerer) tryCall(call *ast.CallExpr, run func()) string {
	instrs, frames, slots := len(l.r.instrs), len(l.r.frames), l.r.slotCount
	keys, loops, spawns, timers := len(l.f.keys), len(l.p.loops), len(l.spawns), len(l.p.timerSpawns)
	allocations, marks := len(l.r.allocations), l.p.marks.Len()
	refused, refusals, whole := len(l.refused), l.refusals, len(l.whole)
	checks, unsafe, origins := slices.Clone(l.checks), len(l.recovery.unsafe[l.r]), l.origins
	l.trying++
	run()
	l.trying--
	// A failed admission must refuse the entire check, even in a dispatch branch.
	if l.fatalAdmission || l.treeDepth > 0 || l.refusals == refusals {
		return ""
	}
	from, to := l.position(call.Pos()), l.position(call.End())
	inside := func(p token.Position) bool {
		return p.Filename == from.Filename && !before(p, from) && before(p, to)
	}
	why := "a call it makes"
	for _, r := range l.refused[refused:] {
		if inside(r.Pos) {
			return ""
		}
		if why == "a call it makes" {
			why = r.Pos.String() + ": " + r.Message
		}
	}
	// The frames go, and with them their slots, so the next frame, which
	// takes a frame's number again, declares none twice.
	l.r.instrs, l.r.frames, l.p.loops = l.r.instrs[:instrs], l.r.frames[:frames], l.p.loops[:loops]
	l.r.allocations = l.r.allocations[:allocations]
	l.p.marks.Cut(marks)
	l.r.slotCount, l.f.keys = slots, l.f.keys[:keys]
	// Discard the goroutines only this branch would have started.
	l.spawns, l.p.timerSpawns = l.spawns[:spawns], l.p.timerSpawns[:timers]
	l.refused, l.refusals, l.whole, l.checks = l.refused[:refused], refusals, l.whole[:whole], checks
	// Reaching the branch now ends the check, so no value comes from it.
	l.origins = origins
	// The instructions a panic must not leave are gone too, and their
	// numbers go to the code read next.
	if l.recovery.unsafe != nil {
		l.recovery.unsafe[l.r] = l.recovery.unsafe[l.r][:unsafe]
	}
	return why
}

// before reports whether p comes before q in one file.
func before(p, q token.Position) bool {
	return p.Line < q.Line || p.Line == q.Line && p.Column < q.Column
}
