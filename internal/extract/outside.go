package extract

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strings"

	"go.kenn.io/go2tla/internal/process"
)

// A call of code outside the package the check reads is resolved in one
// place, outside, in this order:
//
//  1. A stub the scenario gives stands in for it.
//  2. A call of the standard library the check reads exactly (library.go
//     and stdlib.go) is read as Go runs it.
//  3. The policy: the call returns any value of its result types, and
//     changes nothing the scenario shares. It is refused where it is given
//     something that can reach the scenario's shared values, where it is a
//     sync operation, or where a result is of a type the check cannot make
//     up.
//
// A model of a library that a later version plugs in would sit between the
// built-in calls and the policy.

// outsideError is the type an interface holds for an error a call outside
// the package returned. The check does not know its text, what it wraps,
// or its methods.
const outsideError = "error of another package"

// outside lowers a call of a function or method outside the package.
func (l *lowerer) outside(call *ast.CallExpr, fn *types.Func, receiver ast.Expr, embedded []int) {
	// time.AfterFunc reads its function as a go statement does, which
	// evaluates what it is given itself (see timers.go).
	if l.afterFunc(call, fn) {
		l.approximate(call)
		return
	}
	// Go evaluates what the call is made on and given first, whatever
	// stands in for the call.
	l.evaluateOperands(call, receiver)
	if l.timerMethod(call, fn, receiver) {
		l.approximate(call)
		return
	}
	if stub := l.callStub(call, fn); stub != nil {
		l.stubbed(call, fn, stub, "")
		return
	}
	// A new error of a constant text is the one Go makes, and so is an empty
	// context.
	if !exactCall(l.info, call, fn) && !l.exactTime(call, fn) && !emptyContext(fn) {
		l.approximate(call)
	}
	if l.known(call, fn, receiver, embedded) || l.collectRows(call, fn) || l.forEachRow(call, fn) || l.callsOnce(call, fn) {
		return
	}
	if l.touchesOpened(call, fn, receiver) {
		l.refuse(call.Pos(), "%s takes or returns a type the check reads field by field, and is no function it follows: add a stub for it, %q, to the scenario's Stubs", l.called(call, fn), l.calleeName(fn))
		return
	}
	if syncFamily(fn.Pkg()) {
		l.refuse(call.Pos(), "%s is a call a scenario check does not give a meaning yet", l.called(call, fn))
		return
	}
	if stopsProgram(packagePath(fn.Pkg()), fn.Name()) {
		remedy := fmt.Sprintf("add a stub for it, %q, to the scenario's Stubs", l.calleeName(fn))
		if fn.Signature().Variadic() {
			remedy = "call it from a function of the package with fixed parameters, and give that function a stub"
		}
		l.refuse(call.Pos(), "%s stops the program or the goroutine, which a scenario check does not follow: %s", l.called(call, fn), remedy)
		return
	}
	if why := l.unguessable(call, fn, receiver, false); why != "" {
		l.refuse(call.Pos(), "%s", why)
		return
	}
	l.fill(call, fn)
	l.guess(call, fn, nil, l.keptResults(call, fn, receiver, ""))
}

// libraryMethod reports a method of a type of a package outside the
// scenario's module, which is no listed writer.
func (l *lowerer) libraryMethod(fn *types.Func) bool {
	return fn.Pkg() != nil && !l.inModule(fn.Pkg().Path()) && !ruleFor(writerKey(fn)).at(-1)
}

// neverRuns reports the operand at index of a function that registers it
// to run when a context is done: context.AfterFunc. A context in a
// scenario is never done, so the function never runs.
func neverRuns(name string, index int) bool {
	return name == "context.AfterFunc" && index == 1
}

// option gives the call that made e, and its function, where e is a
// function value a function of a library outside the module returns, as
// an option such as flock.SetPermissions(0o600) is. A library's option
// sets what the library is given to configure: the check takes it to
// change nothing the scenario shares, and reads what it was given as it
// reads what any call is given. It gives nil for any other e.
func (l *lowerer) option(e ast.Expr) (*ast.CallExpr, *types.Func) {
	call, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok {
		return nil, nil
	}
	fn := l.functionOf(call.Fun)
	if fn == nil || fn.Pkg() == nil || fn.Pkg() == l.home.Pkg || l.inModule(fn.Pkg().Path()) || fn.Signature().Recv() != nil || l.stubFor(fn) != nil {
		return nil, nil
	}
	if _, ok := l.info.TypeOf(e).Underlying().(*types.Signature); !ok {
		return nil, nil
	}
	return call, fn
}

// stopsProgram reports a function or method of the standard library that
// does not return: it exits the program, panics or ends the goroutine.
func stopsProgram(pkg, name string) bool {
	switch pkg {
	case "log":
		return strings.HasPrefix(name, "Fatal") || strings.HasPrefix(name, "Panic")
	case "os":
		return name == "Exit"
	case "runtime":
		return name == "Goexit"
	}
	return false
}

func callableSig(t types.Type) *types.Signature {
	if t == nil {
		return nil
	}
	sig, _ := t.Underlying().(*types.Signature)
	return sig
}

// calledSig gives the signature of the function a call runs, with the
// type arguments of a generic one put in.
func (l *lowerer) calledSig(call *ast.CallExpr, fn *types.Func) *types.Signature {
	if sig := callableSig(l.info.TypeOf(call.Fun)); sig != nil {
		return sig
	}
	return fn.Signature()
}

// unguessable says why the policy cannot stand in for the call, or "".
// viaInterface is set for a method called on an interface, whose receiver
// is a value of another package.
func (l *lowerer) unguessable(call *ast.CallExpr, fn *types.Func, receiver ast.Expr, viaInterface bool) string {
	if viaInterface {
		receiver = nil
	}
	return l.checkOutside(call, fn, receiver, nil)
}

// checkOutside checks the receiver, arguments and results. callbacks is
// nil for an ordinary call. Otherwise it names the arguments the callback
// checks have already covered.
func (l *lowerer) checkOutside(call *ast.CallExpr, fn *types.Func, receiver ast.Expr, callbacks map[int]bool) string {
	name, stub := l.called(call, fn), l.calleeName(fn)
	addStub := "add a stub for it, " + quote(stub) + ", to the scenario's Stubs"
	if callbacks == nil {
		addStub = l.advice(call, fn)
	}
	if recv := fn.Signature().Recv(); recv != nil && receiver != nil {
		t := l.info.TypeOf(receiver)
		_, wantsPointer := receiverOf(recv)
		p, isPointer := t.Underlying().(*types.Pointer)
		if wantsPointer && !isPointer && (l.plan != nil || !l.libraryMethod(fn)) {
			// Go takes the address of the value the method is called on,
			// and the method may change it. A method of a library outside
			// the module is taken to read it, as the policy takes a call to
			// read what it is given. A check that follows library source
			// compares what such a value holds, so it takes no such guess.
			return name + " is outside the package the check reads, and is called on " + types.ExprString(receiver) + ", a value the scenario holds, through a pointer, so the check cannot know what the call changes: " + addStub
		}
		// Only ordinary calls allow a value method on a copy of a cell
		// whose value reaches nothing shared. For a callback the receiver
		// itself must pass the operand check.
		copied := callbacks == nil && isPointer && !wantsPointer && (l.cellPointer(t) && l.reaches(p.Elem(), nil) == "" || l.plan != nil && valueOnly(p.Elem()))
		// A timer AfterFunc made says the most of why, ahead of the write
		// the call may make into it.
		if why := l.timerGiven(receiver); why != "" {
			return name + " is outside the package the check reads, and is called on " + types.ExprString(receiver) + ", " + why + ": " + addStub
		}
		if why := l.operand(fn, receiver, -1); why != "" && !copied {
			return name + " is outside the package the check reads, and is called on " + types.ExprString(receiver) + ", " + why + ": " + addStub
		}
	}
	if why := l.outsideArgs(call, fn, callbacks); why != "" {
		return why + ": " + addStub
	}
	if why := l.changedOutside(call, fn, receiver, callbacks); why != "" {
		return name + " is outside the package the check reads, and is " + why + ": " + addStub
	}
	results := l.calledSig(call, fn).Results()
	fresh := 0
	for i := range results.Len() {
		v := results.At(i)
		if l.freshPointer(v.Type()) && !l.discards(call, i) {
			fresh++
		}
	}
	if fresh > 1 {
		return name + " is outside the package the check reads, and returns more than one pointer to a struct the check makes up, which it does not read yet: " + addStub
	}
	for i := range results.Len() {
		v := results.At(i)
		if !l.fillable(v.Type()) && !l.discards(call, i) {
			return name + " is outside the package the check reads, and returns a " + types.TypeString(v.Type(), l.qualify) + ", which the check cannot make up: " + addStub
		}
	}
	return ""
}

// outsideArgs checks the arguments other than the callbacks the call
// handles itself.
func (l *lowerer) outsideArgs(call *ast.CallExpr, fn *types.Func, callbacks map[int]bool) string {
	for i, arg := range call.Args {
		if callbacks[i] {
			continue
		}
		why := l.timerGiven(arg)
		if why == "" && !l.judgedAtRun(call, fn, i) {
			why = l.operand(fn, arg, i)
		}
		if why == "" {
			why = l.methodsWrite(call, fn, arg, i)
		}
		if why != "" {
			return l.called(call, fn) + " is outside the package the check reads, and is given " + types.ExprString(arg) + ", " + why
		}
	}
	return ""
}

// heldAddress reports the address of a value the scenario holds. The type of
// a pointer does not say so: a *lib.Conn is an object only its library can
// look into, unless it is the address of a lib.Conn in a field.
func heldAddress(e ast.Expr) bool {
	u, ok := ast.Unparen(e).(*ast.UnaryExpr)
	if !ok || u.Op != token.AND {
		return false
	}
	_, literal := ast.Unparen(u.X).(*ast.CompositeLit)
	return !literal
}

// operand says why the policy cannot stand in for a call of fn given e at
// index (-1 for what a method is called on), or "": Go evaluates e first,
// which the check must read, and the call must not write into what the
// scenario shares through it (see writes.go).
func (l *lowerer) operand(fn *types.Func, e ast.Expr, index int) string {
	tv := l.info.value(e)
	if tv.IsNil() || tv.Value != nil {
		return ""
	}
	if k, why := l.kindOf(types.Default(tv.Type)); k == unheld {
		return "which the check cannot read (" + why + ")"
	} else if k == record {
		if why := l.fieldIssue(tv.Type, forComparison); why != "" {
			return "which the check cannot read (" + why + ")"
		}
	}
	if l.reaches(tv.Type, nil) != "" || l.plan != nil && heldAddress(e) {
		spelled := "a " + types.TypeString(tv.Type, l.qualify)
		switch tv.Type.Underlying().(type) {
		case *types.Chan:
			// What a call does with a channel is a send, a receive or a
			// close, which a guess at its results leaves out.
			return spelled + ", which the call may send on, receive from or close, and the check does not follow"
		case *types.Signature:
			if neverRuns(writerKey(fn), index) {
				return ""
			}
			if inner, innerFn := l.option(e); inner != nil {
				// An option a library made holds what it was given, which
				// the policy reads as for any call.
				for i, arg := range inner.Args {
					if why := l.operand(innerFn, arg, i); why != "" {
						return spelled + " that " + l.calleeName(innerFn) + " made from " + types.ExprString(arg) + ", " + why
					}
				}
				return ""
			}
			return spelled + ", which the call may run, and the check does not follow"
		}
		if why := l.writes(fn, e, index); why != "" {
			return spelled + ", " + why
		}
	}
	return ""
}

// reaches says how a value of type t passed to code outside the package
// can reach the values the scenario shares, or "" where it cannot: a
// boolean, an integer, a string, a value held whole, an error, a context, a
// struct of those, or a pointer to an object of another package that the
// model does not look into.
func (l *lowerer) reaches(t types.Type, seen map[types.Type]bool) string {
	if t == nil {
		return ""
	}
	if seen[t] {
		return ""
	}
	given := seen == nil
	if given {
		seen = map[types.Type]bool{}
	}
	seen[t] = true
	spelled := "a " + types.TypeString(t, l.qualify)
	switch k, _ := l.kindOf(types.Default(t)); k {
	case unheld:
		// A field the model does not hold can still point into what the
		// scenario shares.
		switch t.Underlying().(type) {
		case *types.Pointer, *types.Slice, *types.Map, *types.Chan, *types.Signature, *types.Interface:
			return spelled + ", which can reach values the scenario shares"
		}
		return ""
	case boolean, integer, duration, text, opaque:
		return ""
	case boxed:
		// A check that follows library source judges an error or a context
		// a call is given by what it holds (see judgeRuns). One inside
		// another value may hold anything.
		if (l.plan == nil || given) && (isError(t) || isContext(t)) {
			return ""
		}
		return spelled + ", which may hold the scenario's values"
	case record:
		st, _ := t.Underlying().(*types.Struct)
		for field := range st.Fields() {
			if why := l.reaches(field.Type(), seen); why != "" {
				return why
			}
		}
		return ""
	case pointer:
		if l.handle(t) {
			return ""
		}
	}
	return spelled + ", which reaches values the scenario shares"
}

// isError reports the error interface.
func isError(t types.Type) bool {
	return types.Identical(t, types.Universe.Lookup("error").Type())
}

// handle reports a pointer to an object of another package that code
// outside that package cannot look into: a named struct with no exported
// and no embedded field, as *sql.DB, *regexp.Regexp or *slog.Logger. The
// model holds such a pointer as an identity, or "" for nil, and passes it
// to the calls of its package.
func (l *lowerer) handle(t types.Type) bool {
	named := pointedType(t)
	if named == nil || named.Obj().Pkg() == nil || named.Obj().Pkg() == l.home.Pkg || l.opened(named) {
		return false
	}
	if syncFamily(named.Obj().Pkg()) || isTime(named) {
		return false
	}
	st, ok := named.Underlying().(*types.Struct)
	return ok && sealed(st, nil)
}

// sealed reports a struct of another package that code outside it cannot
// look into: it has no exported field, and an embedded field only of an
// unexported type that is sealed in turn, as os.File embeds *file. Such an
// embedded field promotes no field another package can name.
func sealed(st *types.Struct, seen map[*types.Struct]bool) bool {
	if seen[st] {
		return true
	}
	if seen == nil {
		seen = map[*types.Struct]bool{}
	}
	seen[st] = true
	for field := range st.Fields() {
		if field.Exported() {
			return false
		}
		if !field.Embedded() {
			continue
		}
		t := field.Type()
		if p, ok := types.Unalias(t).(*types.Pointer); ok {
			t = p.Elem()
		}
		inner, ok := t.Underlying().(*types.Struct)
		if !ok || !sealed(inner, seen) {
			return false
		}
	}
	return true
}

// locks reports a struct that holds a sync value by value, at any depth
// of the structs it holds by value, which a copy would copy.
func (l *lowerer) locks(st *types.Struct, seen map[*types.Struct]bool) bool {
	if seen[st] {
		return false
	}
	if seen == nil {
		seen = map[*types.Struct]bool{}
	}
	seen[st] = true
	for field := range st.Fields() {
		if named, ok := types.Unalias(field.Type()).(*types.Named); ok && named.Obj().Pkg() != nil && syncFamily(named.Obj().Pkg()) {
			return true
		}
		if inner, ok := field.Type().Underlying().(*types.Struct); ok && l.locks(inner, seen) {
			return true
		}
	}
	return false
}

// anyValues gives the values the policy lets a result of type t take, or
// nil where the check cannot make one up. A result whose type the model
// does not hold takes one value the code cannot read without a refusal.
func (l *lowerer) anyValues(t types.Type) []string {
	switch k, _ := l.kindOf(t); k {
	case unheld:
		return []string{`""`}
	case boolean:
		return []string{"TRUE", "FALSE"}
	case integer:
		if b, ok := t.Underlying().(*types.Basic); ok && b.Info()&types.IsUnsigned != 0 {
			return []string{"0", "1"}
		}
		return []string{"-1", "0", "1"}
	case duration:
		// One value stands for every length: it compares either way.
		l.gap()
		return []string{"GoGapAny"}
	case text:
		return []string{`""`, `"{text}"`}
	case opaque:
		if a := l.heldArray(t); a != nil {
			return l.arrayValues(a)
		}
		if isFloat(t) {
			return []string{`"0"`, madeFloat}
		}
		if isTime(t) {
			return []string{timeZero, timeMade}
		}
		return []string{`"{}"`, `"{value}"`}
	case pointer:
		if l.handle(t) {
			return []string{`""`, l.sharedHandle(t)}
		}
	case boxed:
		// An interface that is an error, as one declared with Error()
		// string, holds an error of another package.
		if isError(t) || types.Implements(t, errorInterface()) {
			return []string{nilBox, l.madeUpBox(outsideError)}
		}
		if isContext(t) {
			// A context another package gives is one that is never done.
			l.boxKind(contextType)
			l.boxKind(outsideValue)
			return []string{madeContext}
		}
		// An interface holds nil, or a value of another package whose
		// methods follow the policy, as an error of another package does.
		return []string{nilBox, l.madeUpBox(outsideValue)}
	case callable:
		// A function that returns nothing does nothing.
		if l.noop(t) {
			return []string{noopFunc}
		}
	case record:
		// A struct is its zero value, or one whose every field takes the
		// policy's other value: two choices, however many fields, so the
		// states stay few.
		if full, ok := l.filled(t); ok {
			return []string{l.zero(t), full}
		}
	}
	return nil
}

// filled writes a value of the struct type t whose every field the model
// holds takes a value other than its zero one. A field whose value the
// check cannot make up, as a slice, keeps its zero value: the policy's
// values are a sample, and a stub gives a particular one. It reports false
// where t is not a struct.
func (l *lowerer) filled(t types.Type) (string, bool) {
	st, ok := t.Underlying().(*types.Struct)
	if !ok {
		return "", false
	}
	return l.recordValue(st, func(f *types.Var) string {
		value, _ := nonzero(l.anyValues(f.Type()), l.zero(f.Type()))
		return value
	}), true
}

// nonzero picks the first alternative to the zero value. A struct field
// can keep its zero when there is none, but a map key needs a distinct value.
func nonzero(values []string, zero string) (string, bool) {
	for _, v := range values {
		if v != zero {
			return v, true
		}
	}
	return zero, false
}

// freshPointer reports a pointer to a struct the policy can make up, which
// a result is nil, or a new object of, made as filled makes a struct.
func (l *lowerer) freshPointer(t types.Type) bool {
	p, ok := types.Unalias(t).(*types.Pointer)
	if !ok || l.handle(t) {
		return false
	}
	if k, _ := l.kindOf(t); k != pointer {
		return false
	}
	named, ok := types.Unalias(p.Elem()).(*types.Named)
	if !ok || named.TypeArgs().Len() > 0 {
		return false
	}
	// A pointer to a value held whole is a cell, made otherwise.
	if k, _ := l.kindOf(p.Elem()); k != record {
		return false
	}
	_, ok = l.filled(p.Elem())
	return ok
}

// outsideErrorBox is an interface that holds an error of another package.
var outsideErrorBox = boxValue(outsideError, `""`)

// outsideValue is the type an interface holds for a value of another
// package the policy makes up, as an os.FileInfo; outsideValueBox holds one.
const outsideValue = "value of another package"

var outsideValueBox = boxValue(outsideValue, `""`)

// guess lowers a call the policy stands in for: Go evaluates what the call
// is given, and the call returns any of the values anyValues allows, in
// every combination, into the slots keys, or slots of its own where keys
// is nil. kept says, for each result, when it may keep something the call
// was given (see keptResults).
func (l *lowerer) guess(call *ast.CallExpr, fn *types.Func, keys, kept []string) {
	if fun, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr); ok && keys == nil {
		if sel := l.selection(fun); sel != nil && sel.Kind() == types.MethodVal {
			l.outsideReceiver(call, fn, fun)
		}
	}
	l.makeArgs(call, nil)
	l.supplier = fn
	l.choose(call, l.calledSig(call, fn).Results(), keys, kept)
	l.supplier = nil
}

// outsideReceiver checks the pointer a method is called on. A deferred
// call saved its receiver at the defer statement.
func (l *lowerer) outsideReceiver(call *ast.CallExpr, fn *types.Func, fun *ast.SelectorExpr) {
	key, deferred := l.temps[fun]
	on := l.info.TypeOf(fun.X)
	if _, ok := l.aliasOf(fun.X); ok && !deferred {
		return // another name for a place, which is there
	}
	switch {
	case l.handle(on) || l.structPointer(on):
		// Most methods on nil stop the program. The check does not guess which.
		var at string
		if deferred {
			at = read(key)
		} else {
			at = l.expr(fun.X)
		}
		l.halts(call.Pos(), at+` = ""`, l.called(call, fn)+" is called on a nil "+types.TypeString(on, l.qualify)+", which the check does not follow,")
		if panics := zeroTimer(fn); panics != "" && !promoted(l.selection(fun)) {
			// See promotedReceiver for the timer a struct embeds.
			l.panics(call.Pos(), notStarted(fn, at), panics)
		}
	case isTimer(on):
		// One held by value is a zero one, or a copy Go stops at too.
		if panics := zeroTimer(fn); panics != "" {
			l.panics(call.Pos(), "TRUE", panics)
		}
	case !deferred && l.cellPointer(on):
		// A value method on a cell reads what it points to, and panics on nil.
		if _, wantsPointer := fn.Signature().Recv().Type().(*types.Pointer); !wantsPointer {
			l.readCell(fun.X.Pos(), fun.X)
		}
	}
}

// makeArgs reads what evaluateOperands left to the consumer, such as
// literals and make. The call reads the callbacks separately.
func (l *lowerer) makeArgs(call *ast.CallExpr, callbacks map[int]bool) {
	for i, arg := range call.Args {
		if !callbacks[i] && makes(l, arg) {
			l.carry(arg)
		}
	}
}

// structPointer reports a pointer to a struct the model follows, as one the
// policy makes up: a method called on a nil one reads through nil.
func (l *lowerer) structPointer(t types.Type) bool {
	p, ok := types.Unalias(t).(*types.Pointer)
	if !ok || l.cellPointer(t) {
		return false
	}
	if k, _ := l.kindOf(t); k != pointer {
		return false
	}
	_, ok = p.Elem().Underlying().(*types.Struct)
	return ok
}

// makes reports an operand that makes something, as a literal or make
// does.
func makes(l *lowerer, e ast.Expr) bool {
	made := false
	ast.Inspect(e, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CompositeLit:
			made = true
		case *ast.CallExpr:
			if id, ok := ast.Unparen(n.Fun).(*ast.Ident); ok && (id.Name == "make" || id.Name == "new") {
				if _, builtin := l.info.use(id).(*types.Builtin); builtin {
					made = true
				}
			}
		case *ast.FuncLit:
			return false
		}
		return !made
	})
	return made
}

// evaluateOperands evaluates what a call outside the package is made on and given,
// as Go does before the call, with the checks Go makes there, such as an
// index in range. It is the one place that does, ahead of the calls the
// check reads exactly, stubs and the policy, so none of them skips it.
func (l *lowerer) evaluateOperands(call *ast.CallExpr, receiver ast.Expr) {
	if fun, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr); ok && receiver != nil {
		// A deferred call's receiver was evaluated at its defer statement.
		if _, deferred := l.temps[ast.Expr(fun)]; !deferred {
			l.evaluate(receiver)
		}
	}
	for _, arg := range call.Args {
		l.evaluate(arg)
	}
}

// evaluate reads an operand for the checks Go makes while it evaluates it,
// where the model can read it. What the value is does not matter here. An
// address &x has no check to make, and a value the model cannot read is
// refused by the policy, or passed by a call that only logs it.
func (l *lowerer) evaluate(e ast.Expr) {
	tv := l.info.value(e)
	if tv.Value != nil || tv.IsNil() || tv.Type == nil || tv.IsType() {
		return
	}
	// A deferred call's operand was evaluated at its defer statement.
	if _, saved := l.temps[e]; saved {
		return
	}
	// An operand that makes something, as a literal or make does, is read
	// once, by what consumes it; reading it here too would make it twice.
	if makes(l, e) {
		return
	}
	// &x has the checks of reaching x, as an index in range or a pointer
	// that is not nil.
	if u, ok := ast.Unparen(e).(*ast.UnaryExpr); ok && u.Op == token.AND {
		if _, ok := ast.Unparen(u.X).(*ast.Ident); !ok {
			l.evaluate(u.X)
		}
		return
	}
	if _, ok := tv.Type.Underlying().(*types.Signature); ok {
		// A func value read from a field, an element or through a pointer
		// has the checks of reaching it. A call that makes one, as an
		// option, runs as a call of its own before this one.
		switch x := ast.Unparen(e).(type) {
		case *ast.SelectorExpr:
			switch sel := l.selection(x); {
			case sel != nil && sel.Kind() == types.FieldVal:
				l.carry(e)
			case sel != nil && sel.Kind() == types.MethodVal:
				// A method value reads what it is called on where it is
				// made.
				l.evaluate(x.X)
			}
		case *ast.IndexExpr:
			// An instance of a generic function, as pgx.RowTo[string], is
			// the function: it indexes nothing.
			if !l.info.value(x.Index).IsType() {
				l.carry(e)
			}
		case *ast.StarExpr:
			l.carry(e)
		}
		return
	}
	switch k, _ := l.kindOf(tv.Type); k {
	case record:
		if l.fieldIssue(tv.Type, forComparison) == "" {
			l.carry(e)
		}
	case boolean, integer, duration, text, opaque, pointer, mapping, sequence, channel, boxed:
		l.carry(e)
	}
}

// errorInterface is Go's error interface.
func errorInterface() *types.Interface {
	return types.Universe.Lookup("error").Type().Underlying().(*types.Interface)
}

// madeSlice reports a slice result the policy makes up: nil, or one
// element where sliceElement makes one.
func (l *lowerer) madeSlice(t types.Type) bool {
	if _, ok := t.Underlying().(*types.Slice); !ok {
		return false
	}
	k, _ := l.kindOf(t)
	return k == sequence
}

// sliceElement gives the element a made-up slice holds: the policy's value
// other than the zero one, or a struct made as the policy makes one. A
// slice of pointers, or of what the policy cannot make up, is nil only.
func (l *lowerer) sliceElement(t types.Type) (string, bool) {
	elem := t.Underlying().(*types.Slice).Elem()
	if _, pointer := elem.Underlying().(*types.Pointer); pointer {
		return "", false
	}
	if k, _ := l.kindOf(elem); k == record {
		return l.filled(elem)
	}
	values := l.anyValues(elem)
	if values == nil {
		return "", false
	}
	return nonzero(values, l.zero(elem))
}

// madeMap reports a map result the policy makes up: nil, or a new map of
// one entry, whose key and value it makes up as it makes up a result, as
// url.Values or a map[string]bool. A map whose key or value it cannot make
// up is refused.
func (l *lowerer) madeMap(t types.Type) bool {
	m, ok := t.Underlying().(*types.Map)
	if !ok {
		return false
	}
	if k, _ := l.kindOf(t); k != mapping {
		return false
	}
	_, ok = l.mapEntry(m)
	return ok
}

// mapEntry gives the one entry a made-up map holds, as key :> value.
func (l *lowerer) mapEntry(m *types.Map) (string, bool) {
	key, ok := l.other(m.Key())
	if !ok {
		return "", false
	}
	if _, isSlice := m.Elem().Underlying().(*types.Slice); isSlice {
		// A slice in the map, as a url.Values holds, is made when the map
		// is: its element is the slice's one element.
		if !l.madeSlice(m.Elem()) {
			return "", false
		}
		if _, ok := l.sliceElement(m.Elem()); !ok {
			return "", false
		}
		return key, true
	}
	if _, ok := l.entryValue(m.Elem()); !ok {
		return "", false
	}
	return key, true
}

// entryValue gives the value the one entry of a made-up map holds, other
// than a slice: the policy's other value, or, in an empty interface, as a
// decoder fills a map[uint64]any, a value of another package, as it makes
// up an any a decoder fills.
func (l *lowerer) entryValue(t types.Type) (string, bool) {
	if iface, ok := t.Underlying().(*types.Interface); ok && iface.Empty() {
		l.boxKind(outsideValue)
		return outsideValueBox, true
	}
	return l.other(t)
}

// other gives the value the policy makes up for a boolean, an integer, a
// string or a value held whole other than its zero one.
func (l *lowerer) other(t types.Type) (string, bool) {
	switch k, _ := l.kindOf(t); k {
	case boolean, integer, duration, text, opaque:
	default:
		return "", false
	}
	return nonzero(l.anyValues(t), l.zero(t))
}

// madeCell reports a pointer to a boolean, an integer, a string or a value
// held whole that the policy makes up, as stripe.String gives: nil, or a
// new cell that holds a made-up value.
func (l *lowerer) madeCell(t types.Type) bool {
	if !l.cellPointer(t) {
		return false
	}
	// A call that gives a *time.Time is refused: the policy makes up a time,
	// not yet a pointer to one.
	if isTime(t.Underlying().(*types.Pointer).Elem()) {
		return false
	}
	_, ok := l.other(t.Underlying().(*types.Pointer).Elem())
	return ok
}

// freshHeld makes the map or the cell a result of the call may be, and gives
// it. The call can give it only where able holds (see mayGive).
func (l *lowerer) freshHeld(call *ast.CallExpr, at int, t types.Type, able string) string {
	key := l.local("new", t)
	if p, ok := t.Underlying().(*types.Pointer); ok {
		v, _ := l.other(p.Elem())
		return l.mayGive(call, able, func() string {
			v := l.oneOf(call, l.placeAt(call, at), p.Elem(), v)
			l.ownObject(call.Pos(), key, l.cellObject(p.Elem(), l.ownLengths(v)), p.Elem())
			return read(key)
		})
	}
	m := t.Underlying().(*types.Map)
	if comparesLength(m.Key()) {
		// The model finds an entry by its key as it is held, and one of any
		// length would equal no key the code looks up.
		l.halts(call.Pos(), "TRUE", types.ExprString(call.Fun)+" may give a map whose keys hold a time.Duration the check does not know, where it cannot look one up: give the call a stub,")
	}
	k, _ := l.mapEntry(m)
	if !l.canAllocate(call) {
		return `""`
	}
	return l.mayGive(call, able, func() string {
		value, _ := l.entryValue(m.Elem())
		if _, isSlice := m.Elem().Underlying().(*types.Slice); isSlice {
			element, _ := l.sliceElement(m.Elem())
			value = l.freshSlice(call, at, m.Elem(), element)
		} else {
			value = l.oneOf(call, l.placeAt(call, at), m.Elem(), value)
		}
		k := l.oneOf(call, l.keyAt(call, at), m.Key(), k)
		l.objectAt(call.Pos(), key, "("+k+" :> "+l.ownLengths(value)+")", mapSite, m)
		return read(key)
	})
}

// freshSlice makes an array of one element and gives the slice of it.
func (l *lowerer) freshSlice(call *ast.CallExpr, at int, t types.Type, element string) string {
	return l.mayGive(call, "", func() string {
		element := l.oneOf(call, l.placeAt(call, at), t.Underlying().(*types.Slice).Elem(), element)
		return l.arrayAt(call.Pos(), t, "<<"+l.ownLengths(element)+">>", "1", "1")
	})
}

// freshObject makes the object a pointer result of an outside call may
// point to and gives the expression that reads it.
func (l *lowerer) freshObject(call *ast.CallExpr, at int, t types.Type) string {
	elem := t.Underlying().(*types.Pointer).Elem()
	named := types.Unalias(elem).(*types.Named)
	full, _ := l.filled(elem)
	key := l.local("new", t)
	return l.mayGive(call, "", func() string {
		full := l.oneOf(call, l.placeAt(call, at), elem, full)
		l.recordAt(call.Pos(), key, l.ownLengths(full), l.objectName(named), elem)
		return read(key)
	})
}

// A writer that fills what it is given, as json.Unmarshal fills the value
// its pointer points to and io.ReadFull fills a []byte, writes a value the
// policy makes up, as it makes up a result: the zero value or one other
// for a value, a pointer that is nil or points to a new object, and a
// slice that is nil or holds one element. A slice it fills keeps its
// length, and each element it holds takes one made-up value. A type the
// policy cannot make up, as a map, is refused, as is a value whose type
// the check cannot tell, as one in an any. A nil pointer is not written
// through: these functions report it as an error.

// unfillable says why the policy cannot make up what a writer writes
// through e, or "".
func (l *lowerer) unfillable(e ast.Expr) string {
	t := l.info.TypeOf(e)
	if t == nil {
		return "the type check did not resolve it"
	}
	switch u := t.Underlying().(type) {
	case *types.Slice:
		// A buffer of bytes or other integers. A []any of pointers, as
		// Scan(dest...) is given, is written through, not filled.
		if k, _ := l.kindOf(u.Elem()); k != integer {
			return "the check fills only a slice of integers, and this is a " + types.TypeString(t, l.qualify) + ": give the call a stub"
		}
		return ""
	case *types.Pointer:
		if l.handle(t) && !l.heldAt(e) {
			return ""
		}
		// A decoder writes into the array a slice already has, and through
		// a pointer an interface holds, which the check does not follow.
		// A variable that is nil where the call runs has no array and
		// holds no pointer, so the writer writes new values into it.
		// A decoder adds entries to a map that is not nil, which other code
		// may hold.
		switch k, _ := l.kindOf(u.Elem()); k {
		case sequence, boxed, mapping, pointer:
			// A pointer that is not nil points to what it points to, which
			// the decoder writes through, as json.Unmarshal into &p does.
			if !l.zeroAtCall(e) {
				return "the check cannot follow what it writes into a " + types.TypeString(u.Elem(), l.qualify) + ", which may share what the scenario holds: declare it with var just before the call, or give the call a stub"
			}
		}
		if !l.fillable(u.Elem()) {
			return "the check cannot make up a " + types.TypeString(u.Elem(), l.qualify) + " to write"
		}
		return ""
	case *types.Interface:
		if held := l.heldStatically(e, 0); held != nil {
			for _, h := range held {
				if why := l.unfillableType(h); why != "" {
					return why
				}
			}
			return ""
		}
		return "the check cannot tell what the " + types.TypeString(t, l.qualify) + " holds: pass a pointer of its own type"
	}
	return "the check cannot make up what it writes"
}

// unfillableType says why the policy cannot fill what a pointer of type t
// points to, which an interface holds, or "".
func (l *lowerer) unfillableType(t types.Type) string {
	elem := t.Underlying().(*types.Pointer).Elem()
	if l.madeMap(elem) && l.cellPointer(t) {
		// A map that is nil where the decoder runs; the check ends where
		// it is not.
		return ""
	}
	if k, _ := l.kindOf(elem); k != record {
		return "the check fills a pointer in an interface only where it points to a struct or to a map, and this is a " + types.TypeString(t, l.qualify)
	}
	if why := l.fieldIssue(elem, forComparison); why != "" {
		return "the check cannot write a " + types.TypeString(elem, l.qualify) + " whole (" + why + ")"
	}
	if _, ok := l.filled(elem); !ok {
		return "the check cannot make up a " + types.TypeString(elem, l.qualify) + " to write"
	}
	return ""
}

// zeroAtCall reports &x of a local variable that holds its zero value where
// the call runs: x is declared with var and no value in the block of the
// statement that holds the call, before that statement, and no statement
// between them names it, nor the statement itself before the call.
func (l *lowerer) zeroAtCall(e ast.Expr) bool {
	u, ok := ast.Unparen(e).(*ast.UnaryExpr)
	if !ok || u.Op != token.AND {
		return false
	}
	id, ok := ast.Unparen(u.X).(*ast.Ident)
	if !ok {
		return false
	}
	v, ok := l.info.use(id).(*types.Var)
	if !ok || v.IsField() || v.Pkg() != l.pkg.Pkg || v.Parent() == l.pkg.Pkg.Scope() {
		return false
	}
	names := func(n ast.Node, before token.Pos) bool {
		found := false
		ast.Inspect(n, func(m ast.Node) bool {
			if x, ok := m.(*ast.Ident); ok && x != id && x.Pos() < before && l.info.use(x) == v {
				found = true
			}
			return !found
		})
		return found
	}
	zero := false
	// statements reads one list of statements, a block's or a case's, for
	// the declaration of x, and the statement that holds the call.
	statements := func(list []ast.Stmt) {
		declared := false
		for _, stmt := range list {
			if stmt.Pos() <= e.Pos() && e.Pos() < stmt.End() {
				// The statement that holds the call. A loop runs its
				// condition and post statement again, and a deferred or a
				// go statement runs the call after what follows.
				held := stmt
				for {
					labeled, ok := held.(*ast.LabeledStmt)
					if !ok {
						break
					}
					held = labeled.Stmt
				}
				switch x := held.(type) {
				case *ast.ForStmt:
					if x.Init == nil || e.Pos() < x.Init.Pos() || e.Pos() >= x.Init.End() {
						declared = false
					}
				case *ast.RangeStmt, *ast.DeferStmt, *ast.GoStmt:
					declared = false
				}
				zero = declared && !names(stmt, u.Pos())
				return
			}
			if declared && names(stmt, stmt.End()) {
				declared = false
			}
			if decl, ok := stmt.(*ast.DeclStmt); ok {
				if gen, ok := decl.Decl.(*ast.GenDecl); ok && gen.Tok == token.VAR {
					for _, spec := range gen.Specs {
						if vs, ok := spec.(*ast.ValueSpec); ok && len(vs.Values) == 0 && slices.ContainsFunc(vs.Names, func(n *ast.Ident) bool { return l.info.def(n) == v }) {
							// Another spec of the declaration that names
							// x, as alias = &x, may reach it.
							declared = !names(gen, gen.End())
						}
					}
				}
			}
		}
	}
	for _, f := range l.pkg.Files {
		if f.Pos() > e.Pos() || e.Pos() >= f.End() {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if n == nil || n.Pos() > e.Pos() || e.Pos() >= n.End() {
				return false
			}
			switch x := n.(type) {
			case *ast.BlockStmt:
				statements(x.List)
			case *ast.CaseClause:
				statements(x.Body)
			case *ast.CommClause:
				statements(x.Body)
			}
			return true
		})
	}
	return zero
}

// heldKey identifies a search for the types passed to a parameter.
// A generic call can change the argument types, and the depth limits
// how far back the search can follow callers.
type heldKey struct {
	info  typeView
	param *types.Var
	depth int
}

// heldStatically gives the pointer types an interface e holds wherever the
// code reaches it, where the check can tell: e is a parameter of a
// function of the package that is only called, never used as a value, and
// every call gives it a pointer of one of those types, as two callers of a
// decode helper give two structs, or a parameter of the same kind. It
// gives nil otherwise, as for a caller that gives a value that is no
// pointer.
func (l *lowerer) heldStatically(e ast.Expr, depth int) []types.Type {
	id, ok := ast.Unparen(e).(*ast.Ident)
	if !ok || depth > 4 {
		return nil
	}
	v, ok := l.info.use(id).(*types.Var)
	if !ok {
		return nil
	}
	key := heldKey{l.info, v, depth}
	if held, ok := l.heldTypes[key]; ok {
		return held
	}
	if l.heldTypes == nil {
		l.heldTypes = make(map[heldKey][]types.Type)
	}
	held := l.typesFromCallers(v, depth)
	l.heldTypes[key] = held
	return held
}

// typesFromCallers walks the package for every call that supplies v.
func (l *lowerer) typesFromCallers(v *types.Var, depth int) []types.Type {
	fn, index := l.parameterOf(v)
	if fn == nil || l.info.modified(l.pkg.decls[fn].Body, v) {
		return nil
	}
	var held []types.Type
	used := true
	for _, f := range l.pkg.Files {
		ast.Inspect(f, func(n ast.Node) bool {
			if !used {
				return false
			}
			switch x := n.(type) {
			case *ast.CallExpr:
				if l.functionOf(x.Fun) != fn {
					return true
				}
				if index >= len(x.Args) || x.Ellipsis.IsValid() {
					used = false
					return false
				}
				arg := x.Args[index]
				given := []types.Type{l.info.TypeOf(arg)}
				if given[0] != nil && types.IsInterface(given[0]) {
					given = l.heldStatically(arg, depth+1)
				}
				if given == nil {
					used = false
					return false
				}
				for _, t := range given {
					if _, ok := types.Unalias(t).(*types.Pointer); !ok {
						used = false
						return false
					}
					if !slices.ContainsFunc(held, func(h types.Type) bool { return types.Identical(h, t) }) {
						held = append(held, t)
					}
				}
				// The callee is named in Fun: the arguments are what is left
				// to look at.
				for _, a := range x.Args {
					if l.info.references(a, fn) {
						used = false
						break
					}
				}
				return false
			case *ast.Ident:
				// A use of the function other than a call: its callers are
				// not all here.
				if l.info.use(x) == fn {
					used = false
				}
			}
			return true
		})
	}
	if !used {
		return nil
	}
	return held
}

// parameterOf gives the function of the package v is a parameter of, and
// its index, or nil.
func (l *lowerer) parameterOf(v *types.Var) (*types.Func, int) {
	for fn, decl := range l.pkg.decls {
		if decl == nil || decl.Type.Params == nil || fn.Signature().Variadic() {
			continue
		}
		for i, id := range process.NamedFields(decl.Type.Params) {
			if l.info.def(id) == v {
				return fn, i
			}
		}
	}
	return nil, 0
}

// fillable reports a type the policy makes up a value of.
func (l *lowerer) fillable(t types.Type) bool {
	return l.anyValues(t) != nil || l.freshPointer(t) || l.madeSlice(t) || l.madeMap(t) || l.madeCell(t)
}

// fill lowers what a writer the policy stands in for writes into the
// operands it fills, before it returns.
func (l *lowerer) fill(call *ast.CallExpr, fn *types.Func) {
	w := ruleFor(writerKey(fn))
	l.guardMethods(call, fn, w)
	l.guardChanges(call, fn)
	for i, e := range call.Args {
		t := l.info.TypeOf(e)
		if i == 0 && w.fill == fillFromReader {
			l.readFrom(call, fn, e)
		}
		// What the call is given new, as make([]byte, n) or &T{}, no
		// other code can read.
		if w.fillsInto(fn, t, i) && !l.fresh(e) {
			l.fillOne(call, i)
			continue
		}
		// A function of the module that stores only to fields of what a
		// pointer it is given points to.
		if _, isPointer := t.Underlying().(*types.Pointer); isPointer && !l.handle(t) && l.inModule(fn.Pkg().Path()) && !l.fresh(e) {
			if fields := l.ownFields(fn, i); len(fields) > 0 {
				l.fillFields(call, i, fields)
			}
		}
	}
}

// fillPlace returns the destination and the pointer to test for nil.
// The writer decides what nil means. Keep checks for evaluating e, but
// omit the check for the synthetic dereference.
func (l *lowerer) fillPlace(e ast.Expr) (place, string, bool) {
	if x, ok := ast.Unparen(e).(*ast.UnaryExpr); ok && x.Op == token.AND {
		p, ok := l.place(x.X)
		return p, "", ok
	}
	pointer := l.expr(e)
	checks := len(l.checks)
	p, ok := l.place(&ast.StarExpr{Star: e.Pos(), X: e})
	l.checks = l.checks[:checks]
	return p, pointer, ok
}

// fillFields lowers what a function of the module writes into the fields
// of what e points to, before it returns: they keep their values, or each
// takes its zero value, or each takes the policy's other value, or a further
// one the code compares it with (see samples.go). The other fields keep
// theirs. A nil pointer ends the check, where Go may stop.
func (l *lowerer) fillFields(call *ast.CallExpr, argument int, fields [][]string) {
	e := call.Args[argument]
	elem := l.info.TypeOf(e).Underlying().(*types.Pointer).Elem()
	p, pointer, ok := l.fillPlace(e)
	if !ok {
		return
	}
	var places []place
	var zeroes, others []string
	var choices [][]string
	further := false
	for _, path := range fields {
		fp, t := p, elem
		var last *types.Var
		for _, name := range path {
			pkg := l.pkg.Pkg
			if named, isNamed := types.Unalias(t).(*types.Named); isNamed && named.Obj().Pkg() != nil {
				pkg = named.Obj().Pkg()
			}
			// A field a struct brings along from one it embeds by value
			// is that struct's field, as r.Count is r.Stats.Count.
			obj, index, _ := types.LookupFieldOrMethod(t, true, pkg, name)
			if _, isVar := obj.(*types.Var); !isVar {
				l.refuse(call.Pos(), "%s writes the field %s, which the check cannot find", types.ExprString(call.Fun), name)
				return
			}
			for _, i := range index {
				st, isStruct := t.Underlying().(*types.Struct)
				if !isStruct {
					l.refuse(call.Pos(), "%s writes the field %s through a pointer, which the check does not follow", types.ExprString(call.Fun), name)
					return
				}
				field := st.Field(i)
				fp.selectField(field)
				t, last = field.Type(), field.Origin()
			}
		}
		values := l.outsideValues(call, writtenAt(argument), t, false)
		if values == nil {
			l.refuse(call.Pos(), "%s writes the field %s, a %s, which the check cannot make up", types.ExprString(call.Fun), strings.Join(path, "."), types.TypeString(t, l.qualify))
			return
		}
		zero := l.zero(t)
		other, _ := nonzero(values, zero)
		zeroes, others = append(zeroes, zero), append(others, other)
		made := madeUp{call: l.id(call), at: writtenAt(argument), field: last}
		l.makesUp(made, l.supplierName(call), t)
		each := []string{other, zero}
		more := l.moreValues(made, t, each)
		if l.receivers != nil {
			if _, compared := l.receivers.demands[made]; !compared {
				each = each[:1]
			}
		}
		if k, _ := l.kindOf(t); k == record {
			for _, v := range values {
				if v != zero && v != other {
					more = append(more, v) // Another struct for the whole field.
				}
			}
		}
		further = further || len(more) > 0
		places, choices = append(places, fp), append(choices, append(each, more...))
	}
	if further {
		l.receivers.tried[l.supplierName(call)] = true
	}
	next, settled := l.next(), l.settled()
	outcome := func(stores []string) string {
		return "[s EXCEPT " + strings.Join(append(append(slices.Clone(stores), settled...), "!.pc = "+next), ", ") + "]"
	}
	if pointer != "" {
		// The function reads through the pointer, which Go stops at where
		// it is nil; the check does not follow which read stops first.
		l.halts(call.Pos(), pointer+` = ""`, types.ExprString(call.Fun)+" is given a nil "+types.TypeString(l.info.TypeOf(e), l.qualify)+", which it reads through, which the check does not follow,")
	}
	outcomes := []string{outcome(nil)}
	for _, values := range slices.Concat([][]string{zeroes, others}, combined(choices)) {
		var stores []string
		for i, p := range places {
			stores = append(stores, p.store(values[i])...)
		}
		if o := outcome(stores); !slices.Contains(outcomes, o) {
			outcomes = append(outcomes, o)
		}
	}
	l.emit(call.Pos(), "{"+strings.Join(outcomes, ", ")+"}")
}

// readFrom guards the reader a writer reads from, whose Read the check
// does not run. A reader of the package, or one of another package that
// reaches the scenario's values, as an io.LimitedReader around one, changes
// as it is read: the check refuses a reader of the package given as its own
// type, and ends where an interface holds either.
func (l *lowerer) readFrom(call *ast.CallExpr, fn *types.Func, e ast.Expr) {
	tv := l.info.value(e)
	if tv.IsNil() || tv.Type == nil {
		return
	}
	iface, _ := tv.Type.Underlying().(*types.Interface)
	if iface == nil {
		// A type of the package may run a Read of its own, or one it gets
		// from a field, as an embedded io.Reader that holds the package's
		// reader. A struct of no name may get the package's Read from a
		// field.
		of := tv.Type
		if p, ok := of.Underlying().(*types.Pointer); ok {
			of = p.Elem()
		}
		named, ok := types.Unalias(of).(*types.Named)
		m, read := lookup(tv.Type, l.pkg.Pkg, "Read").(*types.Func)
		if ok && named.Obj().Pkg() == l.pkg.Pkg || read && m.Pkg() == l.pkg.Pkg {
			l.refuse(e.Pos(), "%s is given %s, a reader of the package, whose Read the check does not run here: add a stub for it, %s, to the scenario's Stubs", l.called(call, fn), types.ExprString(e), quote(l.calleeName(fn)))
		}
		return
	}
	box := l.expr(e)
	var names []string
	for _, impl := range l.implementers(iface, "Read") {
		names = append(names, quote(impl.name))
	}
	if len(names) > 0 {
		l.halts(call.Pos(), boxedType(box)+" \\in {"+strings.Join(names, ", ")+"}", "the reader "+types.ExprString(e)+" holds a type of the package, whose Read the check does not run here,")
	}
	l.halts(call.Pos(), boxedType(box)+" \\in GoShares", "the reader "+types.ExprString(e)+" holds a value of another package that reaches values the scenario shares, whose Read the check cannot follow,")
}

// fillOne lowers a write of a made-up value through e.
func (l *lowerer) fillOne(call *ast.CallExpr, argument int) {
	e := call.Args[argument]
	t := l.info.TypeOf(e)
	pos := call.Pos()
	switch u := t.Underlying().(type) {
	case *types.Interface:
		// An interface that holds a pointer to a struct of one of the
		// types its callers give, wherever the code reaches it: the struct
		// takes its zero value or a made-up one, or keeps its value. A nil
		// interface, or a nil pointer in it, is reported as an error and
		// not written through.
		held := l.heldStatically(e, 0)
		if held == nil {
			return
		}
		for _, h := range held {
			l.makesNumbers(call, h.Underlying().(*types.Pointer).Elem())
			l.makesUpIn(call, argument, h.Underlying().(*types.Pointer).Elem())
		}
		names := make([]string, len(held))
		for i, h := range held {
			name, ok := l.boxName(e.Pos(), h, types.ExprString(e))
			if !ok {
				return
			}
			names[i] = name
		}
		box := l.expr(e)
		fresh := make([]string, len(held))
		for i, h := range held {
			if elem := h.Underlying().(*types.Pointer).Elem(); l.madeMap(elem) {
				// A decoder makes a map only for the pointer the interface
				// holds, so the other types have no choice to make: one for
				// each would double the states of the step.
				fresh[i] = l.freshHeld(call, writtenAt(argument), elem, boxedType(box)+" = "+quote(names[i])+` /\ `+boxedValue(box)+` # ""`)
			}
		}
		next, settled := l.next(), l.settled()
		after := func(store string) string {
			clauses := slices.Clone(settled)
			if store != "" {
				clauses = append(clauses, store)
			}
			return "[s EXCEPT " + strings.Join(append(clauses, "!.pc = "+next), ", ") + "]"
		}
		kept := after("")
		// Where the interface holds another type after all, as one the
		// check found no caller give, the check ends: it fills only the
		// types it found.
		quoted := make([]string, len(names))
		for i, name := range names {
			quoted[i] = quote(name)
		}
		found := ", the one every call the check found gives it,"
		if len(names) > 1 {
			found = ", the types the calls the check found give it,"
		}
		halt := "GoHalt(s, " + quote("the "+types.TypeString(t, l.qualify)+" "+types.ExprString(e)+" holds a type other than "+strings.Join(names, " or ")+found+" at "+l.position(pos).String()) + ")"
		var b strings.Builder
		b.WriteString("LET filled == " + box + ` IN IF GoTypeOf(filled) = "" \/ GoValueOf(filled) = "" THEN {` + kept + "}")
		for i, h := range held {
			elem := h.Underlying().(*types.Pointer).Elem()
			if l.madeMap(elem) {
				// A nil map stays nil or takes a new map of one made-up
				// entry. A decoder adds to a map that is not nil, which
				// other code may hold, and the check does not follow that.
				cell := "s.h[GoValueOf(filled)]" + l.cellField(elem)
				added := "GoHalt(s, " + quote(types.ExprString(call.Fun)+" adds entries to the "+types.TypeString(elem, l.qualify)+" that "+types.ExprString(e)+" points to, which is not nil, at "+l.position(pos).String()+", and the check does not follow what it adds") + ")"
				b.WriteString(" ELSE IF GoTypeOf(filled) = " + quoted[i] + " THEN (IF " + cell + ` = "" THEN ` + l.agreeing(fresh[i:i+1], []outcome{{state: kept}, {after("!.h[GoValueOf(filled)]" + l.cellField(elem) + " = " + fresh[i]), fresh[i : i+1]}}) + " ELSE " + added + ")")
				continue
			}
			if len(l.cellsOf(elem)) > 0 {
				l.refuse(pos, "%s fills a %s through an interface, and a scenario check does not yet fill a struct with a field whose address the code keeps", types.ExprString(call.Fun), types.TypeString(elem, l.qualify))
				return
			}
			full, _ := l.filled(elem)
			b.WriteString(" ELSE IF GoTypeOf(filled) = " + quoted[i] + " THEN {" + kept + ", " + after("!.h[GoValueOf(filled)] = "+l.zero(elem)) + ", " + after("!.h[GoValueOf(filled)] = "+l.ownLengths(full)))
			for _, more := range l.moreOf(call, l.placeAt(call, writtenAt(argument)), elem, l.zero(elem), full) {
				b.WriteString(", " + after("!.h[GoValueOf(filled)] = "+more))
			}
			b.WriteString("}")
		}
		b.WriteString(" ELSE " + halt)
		l.emit(pos, b.String())
	case *types.Slice:
		// The buffer keeps what it held, as after a read that gives no
		// byte, or each element takes one made-up value.
		l.makesNumbers(call, u.Elem())
		l.makesUpIn(call, argument, u.Elem())
		slice := l.expr(e)
		settled := l.settled()
		kept := "[s EXCEPT " + strings.Join(append(slices.Clone(settled), "!.pc = "+l.next()), ", ") + "]"
		outcomes := []string{kept}
		values := l.anyValues(u.Elem())
		for _, v := range append(values, l.moreOf(call, l.placeAt(call, writtenAt(argument)), u.Elem(), values...)...) {
			outcomes = append(outcomes, "[s EXCEPT "+strings.Join(append(slices.Clone(settled), fillElements("filled", v), "!.pc = "+l.next()), ", ")+"]")
		}
		l.emit(pos, "LET filled == "+slice+` IN IF filled.a = "" THEN {`+kept+"} ELSE {"+strings.Join(outcomes, ", ")+"}")
	case *types.Pointer:
		if l.handle(t) && !l.heldAt(e) {
			return
		}
		elem := u.Elem()
		if l.copies(e.Pos(), elem, "what "+types.ExprString(call.Fun)+" writes through "+types.ExprString(e)) {
			return
		}
		p, pointer, ok := l.fillPlace(e)
		if !ok {
			return
		}
		l.makesUpIn(call, argument, elem)
		l.fillAt(call, writtenAt(argument), elem, p, pointer)
	}
}

// fillAt lowers a write of a made-up value of the type t to the place p,
// which pointer points to, or "" where it cannot be nil. at is as in
// outsideValues.
func (l *lowerer) fillAt(call *ast.CallExpr, at int, t types.Type, p place, pointer string) {
	values := l.outsideValues(call, at, t, false)
	// The place keeps its value, as where the input sets none of it, or
	// takes a made-up one.
	next, settled := l.next(), l.settled()
	kept := "[s EXCEPT " + strings.Join(append(slices.Clone(settled), "!.pc = "+next), ", ") + "]"
	outcomes := []outcome{{state: kept}}
	for _, v := range values {
		outcomes = append(outcomes, outcome{"[s EXCEPT " + strings.Join(append(append(p.store(v), settled...), "!.pc = "+next), ", ") + "]", []string{v}})
	}
	body := l.agreeing(values, outcomes)
	if pointer != "" {
		body = "IF " + pointer + ` = "" THEN ` + l.agreeing(values, outcomes[:1]) + " ELSE " + body
	}
	l.emit(call.Pos(), body)
}

// heldAt reports &x of a variable or a field that holds a value of another
// package the model holds whole and Go can compare, as a netip.Addr: a
// writer given its address changes the value the model holds, as for any
// value given by address. The address of one Go cannot compare, as a
// bytes.Buffer, is a library object whose state the model does not keep.
func (l *lowerer) heldAt(e ast.Expr) bool {
	u, ok := ast.Unparen(e).(*ast.UnaryExpr)
	if !ok || u.Op != token.AND {
		return false
	}
	elem := l.info.TypeOf(u.X)
	if elem == nil || !types.Comparable(elem) {
		return false
	}
	k, _ := l.kindOf(elem)
	return k == opaque
}

// fresh reports an operand that is new storage no other code holds: a
// literal, &T{...}, or make or new itself. One that only has such a thing
// inside, as append(s, b...), may still reach what the scenario holds.
func (l *lowerer) fresh(e ast.Expr) bool {
	switch x := ast.Unparen(e).(type) {
	case *ast.CompositeLit:
		return true
	case *ast.UnaryExpr:
		_, lit := ast.Unparen(x.X).(*ast.CompositeLit)
		return x.Op == token.AND && lit
	case *ast.CallExpr:
		if id, ok := ast.Unparen(x.Fun).(*ast.Ident); ok && (id.Name == "make" || id.Name == "new") {
			_, builtin := l.info.use(id).(*types.Builtin)
			return builtin
		}
	}
	return false
}
