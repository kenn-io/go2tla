package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strings"

	"go.kenn.io/go2tla/internal/tla"
)

// A deferred function that calls recover stops a panic. The model keeps,
// for a frame with such a deferral, a slot that holds Go's message while
// the frame panics and "" otherwise. A panic in the frame's body, or in a
// call it reads in place, sets the slot and jumps to the frame's exit, once
// the deferral is armed. There the armed calls run as on any return, and
// recover, called by one of them directly, gives a made-up value that is
// not nil and empties the slot. The frame then returns as Go's does, with
// the results it holds. A slot still set after the deferred calls passes
// the panic on to the caller. A call read in place below such a frame keeps
// a slot too where it has deferrals of its own, so they run before the panic
// reaches the recover. With no recover on the way out a panic stops the
// program where it is raised, and no deferred call runs.
//
// Only a panic that changes nothing before it stops the program is
// stopped: one the model checks before an instruction's effect, as a nil
// pointer, and the built-in panic. Other code that panics, as a send on a
// closed channel or a WaitGroup's counter below zero, changes state the
// model then drops, so where a recover could stop such a panic the check
// ends as unfinished. A fatal error, as unlocking a free mutex, stops the
// program in Go whatever is deferred.

// recovery is what the lowerer knows of the panics a recover may stop.
type recovery struct {
	// messages holds each panic, by its message as the model writes it,
	// that changes nothing before it stops the program.
	messages map[string]bool
	// handed holds the value each panic of the code hands to a recover (see
	// judgeRecovered), by its instruction. Two may have one message.
	handed map[panicSite]string
	// unsafe holds, for each routine, the instructions a panic must not
	// leave for a recover outside them.
	unsafe map[*routine][]unsafeSpan
}

// panicSite is an instruction that panics.
type panicSite struct {
	routine *routine
	pc      int
	message string
}

// unsafeSpan is a run of instructions a panic must not leave for a recover
// outside them, and what the panic would leave, as a message names it.
type unsafeSpan struct {
	from, to int
	what     string
}

// A caller's pc locates a panic. Keep its message independent of position
// so equivalent schedules reach the same state. Setup has no pc in the
// resulting state, so include the enclosing statement's location instead.
func (l *lowerer) panicLocation(pos token.Pos) string {
	if l.r.index != 0 {
		return ""
	}
	if l.stating.IsValid() {
		pos = l.stating
	}
	return " at " + l.position(pos).String()
}

// panics checks for a runtime panic before an instruction takes effect.
func (l *lowerer) panics(pos token.Pos, cond, message string) {
	message = quote(message + l.panicLocation(pos))
	l.recoverable(message)
	l.check(cond, "GoPanic(s, "+message+")")
}

// stops checks a panic whose message contains values from the model.
func (l *lowerer) stops(pos token.Pos, cond, text string) {
	if loc := l.panicLocation(pos); loc != "" {
		text += ` \o ` + quote(loc)
	}
	l.recoverable(text)
	l.check(cond, "GoPanic(s, "+text+")")
}

// recoverable records the message of a panic that changes nothing before
// it stops the program.
func (l *lowerer) recoverable(message string) {
	if l.recovery.messages == nil {
		l.recovery.messages = map[string]bool{}
	}
	l.recovery.messages[message] = true
}

// unrecovered marks the instructions lowered from pc to the call of the
// function it returns as ones a panic must not leave for a recover
// outside them: something there runs on the way out that the model does
// not follow. what names what the panic would leave.
func (l *lowerer) unrecovered(pc int, what string) func() {
	return func() {
		if l.recovery.unsafe == nil {
			l.recovery.unsafe = map[*routine][]unsafeSpan{}
		}
		l.recovery.unsafe[l.r] = append(l.recovery.unsafe[l.r], unsafeSpan{pc, len(l.r.instrs), what})
	}
}

// deferring is a deferred call being lowered at its frame's exit.
type deferring struct {
	// frame is the frame whose exit runs the call.
	frame *frame
	// call is the deferred call, and direct the frame recover must be
	// called in to stop a panic: the frame itself for a function literal,
	// whose body runs there, and the frame of the call for a function.
	call   *ast.CallExpr
	direct *frame
	// recovers is set once recover is read in direct.
	recovers bool
}

// recovered lowers a call of the built-in recover. Called directly by a
// deferred function of a panicking frame, it stops the panic and gives a
// value that is not nil, which the model makes up. Anywhere else Go's
// recover gives nil.
func (l *lowerer) recovered(call *ast.CallExpr) {
	t := l.info.TypeOf(call)
	result := l.local("recovered", t)
	l.setResults(call, result)
	d := l.deferring
	if d == nil || l.f != d.direct {
		// The slot holds nil, recover's result here.
		return
	}
	d.recovers = true
	l.approximate(call)
	p := l.panicSlot(d.frame)
	l.boxKind(outsideValue)
	l.madeValue()
	l.update(call.Pos(),
		write(result)+" = IF "+read(p)+` # "" THEN `+outsideValueBox+" ELSE "+nilBox,
		write(p)+` = ""`)
}

// panicSlot gives the slot of a frame that holds the message of its panic.
func (l *lowerer) panicSlot(f *frame) string {
	// A slot made in a call the lowerer took back is gone.
	if !slices.ContainsFunc(f.keys, func(k slot) bool { return k.key == f.panic }) {
		current := l.f
		l.f = f
		f.panic = l.localWith("panic", `""`)
		l.f = current
	}
	return f.panic
}

// defersRecover reports a defer statement of body whose function literal, or
// function of the package, calls recover. One it does not find, as a method of an
// interface, costs only a verdict: see onPanic.
func (l *lowerer) defersRecover(body *ast.BlockStmt) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.DeferStmt:
			if lit, ok := ast.Unparen(n.Call.Fun).(*ast.FuncLit); ok {
				found = found || callsRecover(l.info, lit.Body)
			} else if fn := l.functionOf(unindexed(n.Call.Fun)); fn != nil {
				if decl := l.home.decls[fn.Origin()]; decl != nil && decl.Body != nil {
					found = found || callsRecover(typeView{base: l.home.Info}, decl.Body)
				}
			}
		}
		return !found
	})
	return found
}

// callsRecover reports a call of the built-in recover in body itself.
func callsRecover(info typeView, body *ast.BlockStmt) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if _, inner := n.(*ast.FuncLit); inner {
			return false
		}
		if call, ok := n.(*ast.CallExpr); ok && builtinName(info.base, call.Fun) == "recover" {
			found = true
		}
		return !found
	})
	return found
}

// recoveringCaller gives the nearest frame above f that may stop a panic
// which leaves f, or nil.
func recoveringCaller(f *frame) *frame {
	for g := f.parent; g != nil; g = g.parent {
		if g.recovers {
			return g
		}
	}
	return nil
}

// recovering makes the panics of a frame's body stop at its exit where one
// of deferrals is armed, and passes on what the deferred calls did not
// recover. by is the frame whose recover may stop them. body is the last
// instruction of the body. It runs after the deferred calls are lowered.
func (l *lowerer) recovering(f, by *frame, recovers []deferral, body int) {
	if len(recovers) == 0 {
		return
	}
	// A recover the lowerer took back with a call it gave up on may have
	// taken the slot with it.
	l.panicSlot(f)
	var armed []string
	for _, d := range recovers {
		armed = append(armed, read(d.armed))
	}
	when := strings.Join(armed, " \\/ ")
	for pc := f.startPC + 1; pc <= len(l.r.instrs); pc++ {
		in := l.r.instrs[pc-1]
		handle := func(message string) string {
			return l.onPanic(f, by, pc, body, message)
		}
		in.body = guardPanics(in.body, when, handle)
	}
	// What the deferred calls did not stop goes on to the caller, as it
	// was raised.
	p := read(f.panic)
	l.recoverable(p)
	l.emit(recovers[0].call.Pos(), tla.If(p+` # ""`, "GoPanic(s, "+p+")", tla.Transition(l.next())))
}

// A deferred recover intercepts only non-fatal panics, and only once
// the defer statement has run.
func guardPanics(text, when string, handle func(string) string) string {
	const panicCall = "GoPanic(s, "
	if !strings.Contains(text, panicCall) {
		return text
	}
	out := edits{text: text}
	for i := 0; i < len(text); i++ {
		if text[i] == '"' {
			i = tla.SkipString(text, i)
		} else if strings.HasPrefix(text[i:], panicCall) {
			end := tla.Closing(text, i+len("GoPanic"))
			if end < 0 {
				break
			}
			message := text[i+len(panicCall) : end]
			if !fatal(message) {
				out.replace(i, end+1, "(IF "+when+" THEN "+handle(message)+" ELSE "+text[i:end+1]+")")
			}
			i = end
		}
	}
	return out.result()
}

// fatal reports the message of an error Go stops the program on whatever
// is deferred.
func fatal(message string) bool {
	for _, prefix := range []string{`"sync: unlock of unlocked`, `"sync: Unlock of unlocked`, `"sync: RUnlock of unlocked`} {
		if strings.HasPrefix(message, prefix) {
			return true
		}
	}
	return false
}

// runtimeError reports the message of a runtime error, as an index out of
// range, which the model checks before the instruction changes anything.
func runtimeError(message string) bool {
	return strings.HasPrefix(message, `"panic: runtime error: `) || strings.HasPrefix(message, `("panic: runtime error: `)
}

// Unwind to the exit of f, on the way to the recover of the frame by. If any
// step of that unwind would require running unmodeled code, stop the check
// instead.
func (l *lowerer) onPanic(f, by *frame, pc, body int, message string) string {
	halt := func(reason string) string {
		return "GoHalt(s, " + quote(reason+" at "+l.r.instrs[pc-1].pos.String()) + ")"
	}
	if pc > body {
		return halt("a panic in a deferred call, which a deferred recover of " + by.name + " may stop, is not followed by a scenario check yet")
	}
	if !l.recovery.messages[message] && !runtimeError(message) {
		return halt("this code panics after it changed what the model holds, and a deferred recover of " + by.name + " may stop the panic, which a scenario check does not follow yet")
	}
	for _, span := range l.recovery.unsafe[l.r] {
		if span.from <= pc && pc <= span.to && span.from > f.startPC {
			return halt("a panic here leaves " + span.what + ", for the deferred recover of " + by.name + ", which a scenario check does not follow yet")
		}
	}

	var unwind []*frame
	for g := l.r.activeFrame(pc); g != f; g = g.parent {
		unwind = append(unwind, g)
	}
	var resets, deferred []string
	for _, g := range slices.Backward(unwind) {
		resets = append(resets, l.r.resetFrame(g, nil))
		for _, d := range g.deferrals {
			deferred = append(deferred, read(d.armed))
		}
	}
	jump := tla.Transition(at(f.exit), append(resets, write(f.panic)+" = "+message)...)
	if v, ok := l.recovery.handed[panicSite{l.r, pc, message}]; ok {
		// What recover gives is made up, so a method of the value would run
		// where the model does not see it.
		l.recovers = true
		says := recoveredTest + "(s.h, " + v + ")"
		jump = "(IF " + says + ` # "" THEN GoHalt(s, ` + quote("at "+l.r.instrs[pc-1].pos.String()+", the panic holds ") + " \\o " + says + ") ELSE " + jump + ")"
	}
	if len(deferred) == 0 {
		return jump
	}
	stop := halt("a panic here unwinds through a function with deferred calls to the deferred recover of " + by.name + ", which a scenario check does not follow yet")
	return "(IF " + strings.Join(deferred, " \\/ ") + " THEN " + stop + " ELSE " + jump + ")"
}

// raised lowers a call of the built-in panic of a string or an error. The
// program stops with Go's message, or at the recover of a deferred call.
// Where the check does not know an error's text, the message says so.
func (l *lowerer) raised(call *ast.CallExpr) {
	if len(call.Args) != 1 {
		return
	}
	arg := call.Args[0]
	t := l.info.TypeOf(arg)
	errType := types.Universe.Lookup("error").Type()
	var text, handed string
	switch {
	case isString(t):
		text = l.value(arg, types.Typ[types.String])
		if mayHaveMethods(t) {
			handed = l.box(arg.Pos(), text, t, types.Universe.Lookup("any").Type())
		}
	case types.Implements(t, errType.Underlying().(*types.Interface)):
		e := l.value(arg, errType)
		handed = e
		text = "(IF " + boxedType(e) + ` = "" THEN "runtime error: panic called with nil argument" ELSE IF GoKnown(s.h, ` + e + ") THEN GoErrText(s.h, " + e + `) ELSE "(an error whose text the check does not know)")`
	default:
		l.refuse(call.Pos(), "a scenario check reads panic of a string or an error, and this is a %s: make it one of those", types.TypeString(t, l.qualify))
		return
	}
	message := `("panic: " \o ` + text + ")"
	if loc := l.panicLocation(call.Pos()); loc != "" {
		message = "(" + message + ` \o ` + quote(loc) + ")"
	}
	l.recoverable(message)
	if handed != "" {
		if l.recovery.handed == nil {
			l.recovery.handed = map[panicSite]string{}
		}
		l.recovery.handed[panicSite{l.r, len(l.r.instrs) + 1, message}] = handed
	}
	l.emit(call.Pos(), "GoPanic(s, "+message+")")
}

// recoveredTest is the operator that says why the value of a panic may change
// something once a recover has it, or gives "".
const recoveredTest = "GoRecovered"

// judgeRecovered writes that operator, by the judgement a value given to a
// library has (see guardMethods). An error leads to the errors it wraps, whose
// methods its own may run, and a value with an interface in it to any value.
func (l *lowerer) judgeRecovered() {
	if !l.recovers {
		return
	}
	const who, advice = "The code that recovers the panic", "Use a value whose methods only read, or give the function that panics a stub"
	anyType := types.Universe.Lookup("any").Type().Underlying().(*types.Interface)
	writes := map[*boxType]string{}
	inside := ""
	for _, box := range l.p.boxes {
		if box.library {
			continue
		}
		if m, method, why, _ := (methodReader{l: l}).check(box.typ, anyType); why != "" {
			if method != nil {
				m = l.calleeName(method)
			}
			writes[box] = m + ", which " + why
			if inside == "" {
				inside = types.TypeString(box.typ, l.qualify) + " in it, and " + m + " " + why
			}
		}
	}
	says := []string{keptTest + "(x) -> " + quote("a value another package of the module made, which may keep a pointer it was given. "+who+" may run a method that writes through it, and the check does not know its type. Give the function that made it a stub, or give the function that panics one")}
	for _, box := range l.p.boxes {
		is := "GoTypeOf(x) = " + quote(box.name) + " -> "
		spelled := "a value of type " + types.TypeString(box.typ, l.qualify)
		switch {
		case box.name == wrapSite:
			says = append(says, is+"(LET w == "+recoveredTest+`(h, h[GoValueOf(x)].w) IN IF w = "" THEN "" ELSE `+quote("an error that wraps ")+" \\o w)")
		case box.name == joinSite || box.name == wrapsSite:
			says = append(says, is+"(LET bad == {i \\in DOMAIN h[GoValueOf(x)].es : "+recoveredTest+`(h, h[GoValueOf(x)].es[i]) # ""} IN IF bad = {} THEN "" ELSE `+quote("an error that wraps ")+" \\o "+recoveredTest+"(h, h[GoValueOf(x)].es[CHOOSE i \\in bad : \\A j \\in bad : i <= j]))")
		case box.library:
		case writes[box] != "":
			says = append(says, is+quote(spelled+". "+who+" may run "+writes[box]+". The check does not run it there. "+advice))
		case inside != "" && mayHoldInterface(box.typ):
			says = append(says, is+quote(spelled+", which holds an interface. "+who+" may find a "+inside+". The check does not run it there. "+advice))
		}
	}
	l.p.runs = append(l.p.runs, "RECURSIVE "+recoveredTest+"(_, _)\n"+recoveredTest+"(h, x) == CASE "+strings.Join(append(says, `OTHER -> ""`), " [] "))
}
