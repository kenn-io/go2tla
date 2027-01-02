package extract

import (
	"go/ast"
	"go/types"
	"strings"
)

// A few calls of the standard library are read exactly, where the outside
// call policy (see outside.go) would give a guess the program's branches
// depend on:
//
//   - errors.New, Is, As, Join and Unwrap, and fmt.Errorf, whose error
//     wraps the one %w names. Each error keeps its text for Error.
//     See errors.go.
//   - log and log/slog, as calls that write nothing. Their receiver and
//     arguments are evaluated as any call's are.
//   - context: Background and TODO make a context that is never done, as
//     they do in Go. With Cancel and With Timeout give it back with a cancel
//     that does nothing, and WithValue adds a value that Value finds.
//   - slices, maps, sort and cmp operate on the model's collections
//     and elements (see collections.go).
//   - time: times and durations are computed (see times.go and spans.go).

// The types of the contexts the library makes. Two contexts have no identity in
// the model, so a comparison ends the check (see comparisons).
const (
	backgroundContext = "context.backgroundCtx"
	todoContext       = "context.todoCtx"
	valueContext      = "*context.valueCtx"
	cancelContext     = "*context.cancelCtx"
	timerContext      = "*context.timerCtx"
	// outsideContext stands for the type of a context that another package
	// gives. It also stands for that of one made with a timeout whose parent may
	// have a deadline: Go makes a *context.cancelCtx where that is sooner.
	outsideContext = "context of another package"
)

// contextTypes are all of them, and emptyContexts those with no deadline.
var (
	emptyContexts = "{" + quote(backgroundContext) + ", " + quote(todoContext) + "}"
	contextTypes  = "{" + quote(backgroundContext) + ", " + quote(todoContext) + ", " + quote(valueContext) + ", " + quote(cancelContext) + ", " + quote(timerContext) + ", " + quote(outsideContext) + "}"
)

// MadeContext reports a type the model gives to a context.
func MadeContext(name string) bool { return strings.Contains(contextTypes, quote(name)) }

// boxContext gives a context of a type the library makes.
func (l *lowerer) boxContext(kind, carried string) string {
	l.boxKind(kind)
	return boxValue(kind, carried)
}

// madeContext is a context another package gives. It may hold values the
// check does not know, which one last entry stands for: its key is nil, which
// context.WithValue does not take.
var madeContext = boxValue(outsideContext, "<<[key |-> "+nilBox+", value |-> "+unknownCarried+"]>>")

// unknownCarried is what a lookup finds in it.
var unknownCarried = boxValue(outsideValue, quote("{unknown value of a context}"))

// known lowers a call of the standard library the check reads with no
// stub, and reports whether it was one.
func (l *lowerer) known(call *ast.CallExpr, fn *types.Func, receiver ast.Expr, embedded []int) bool {
	if fn.Pkg() == nil {
		return false
	}
	path, name := packagePath(fn.Pkg()), fn.Name()
	if l.timeCall(call, fn) {
		return true
	}
	if recv := fn.Signature().Recv(); recv != nil {
		of, _ := receiverOf(recv)
		named, ok := types.Unalias(of).(*types.Named)
		if !ok {
			return false
		}
		methodType := path + "." + named.Obj().Name()
		switch methodType {
		case "log/slog.Logger", "log.Logger":
			if len(embedded) > 0 {
				l.refuse(call.Pos(), "%s is a method of the standard library reached through an embedded field, which a scenario check does not read yet: call it on the field itself", types.ExprString(call.Fun))
				return true
			}
		}
		switch methodType {
		case "html/template.Template", "text/template.Template":
			return l.templateMethod(call, fn)
		case "log/slog.Logger", "log.Logger":
			return l.logged(call, fn, receiver)
		}
		return false
	}
	switch path {
	case "errors":
		return l.errorsFunction(call, name)
	case "fmt":
		switch name {
		case "Errorf":
			return l.errorf(call)
		case "Sprint", "Sprintln":
			return l.sprint(call, fn)
		case "Sprintf":
			if text, _, _, ok := l.format(call, false); ok {
				l.give(call, types.Typ[types.String], text)
			}
			return true
		}
	case "strconv":
		if name == "Itoa" {
			n := l.carried(call.Args[0], types.Typ[types.Int])
			l.give(call, types.Typ[types.String], l.digits(n))
			return true
		}
	case "strings":
		return name == "Compare" && l.compareOrdered(call, false)
	case "context":
		return l.contextFunction(call, name)
	case "slices":
		return l.slicesFunction(call, fn)
	case "sort":
		switch name {
		case "Slice", "SliceStable":
			return l.sortSlice(call, byLess)
		case "Ints", "Strings":
			return l.sortSlice(call, byValue)
		}
	case "cmp":
		if name == "Compare" || name == "Less" {
			return l.compareOrdered(call, name == "Less")
		}
	case "maps":
		return l.mapsFunction(call, name)
	case "log", "log/slog":
		return l.logged(call, fn, nil)
	}
	return false
}

// give puts a value the call gives in a slot of its own.
func (l *lowerer) give(call *ast.CallExpr, t types.Type, value string) {
	key := l.local("result", t)
	l.update(call.Pos(), write(key)+" = "+value)
	l.setResults(call, key)
}

// resultType gives the type of the nth result of a call.
func (l *lowerer) resultType(call *ast.CallExpr, n int) types.Type {
	switch t := l.info.TypeOf(call).(type) {
	case *types.Tuple:
		return t.At(n).Type()
	default:
		return t
	}
}

// ---- context

func (l *lowerer) contextFunction(call *ast.CallExpr, name string) bool {
	switch name {
	case "Background", "TODO":
		kind := backgroundContext
		if name == "TODO" {
			kind = todoContext
		}
		l.give(call, l.resultType(call, 0), l.boxContext(kind, "<<>>"))
	case "WithValue":
		if len(call.Args) != 3 {
			return false
		}
		anyType := types.Universe.Lookup("any").Type()
		parent := l.parent(call)
		k, v := l.value(call.Args[1], anyType), l.carried(call.Args[2], anyType)
		// Go checks the key's type here. It compares the key only on lookup.
		l.panics(call.Pos(), boxedType(k)+` = ""`, "panic: nil key")
		l.panics(call.Pos(), boxedType(k)+" \\in GoUncomparable", "panic: key is not comparable")
		l.give(call, l.resultType(call, 0), l.boxContext(valueContext, "<<[key |-> "+k+", value |-> "+v+"]>> \\o "+boxedValue(parent)))
	case "WithCancel", "WithTimeout", "WithDeadline", "WithCancelCause", "WithTimeoutCause", "WithDeadlineCause":
		if name != "WithCancel" && name != "WithCancelCause" {
			l.timeouts(func(u *timeoutUse) { u.made = true })
		}
		withCause := name == "WithTimeoutCause" || name == "WithDeadlineCause"
		if withCause && len(call.Args) != 3 {
			return false
		}
		// The context is never done, so it holds what its parent does, and its
		// cancel does nothing.
		parent := l.parent(call)
		if withCause {
			cause := call.Args[2]
			l.causeGiven(cause)
			if makes(l, cause) {
				l.carry(cause) // for the checks Go makes there
			}
		}
		made := l.boxContext(cancelContext, boxedValue(parent))
		switch {
		case name == "WithCancel" || name == "WithCancelCause":
		case l.noDeadline(call.Args[0]):
			made = l.boxContext(timerContext, boxedValue(parent))
		default:
			made = "(IF " + boxedType(parent) + " \\in " + emptyContexts + " THEN " + l.boxContext(timerContext, boxedValue(parent)) + " ELSE " + l.boxContext(outsideContext, boxedValue(parent)) + ")"
		}
		ctx, cancel := l.local("context", l.resultType(call, 0)), l.local("cancel", l.resultType(call, 1))
		l.update(call.Pos(), write(ctx)+" = "+made, write(cancel)+" = "+noopFunc)
		l.setResults(call, ctx, cancel)
	case "Cause":
		l.asksTimeout(call)
		l.asksCause(call)
		l.give(call, l.resultType(call, 0), nilBox)
	default:
		return false
	}
	return true
}

// noDeadline reports a parent written as context.Background() or context.TODO().
func (l *lowerer) noDeadline(parent ast.Expr) bool {
	call, ok := ast.Unparen(parent).(*ast.CallExpr)
	if !ok {
		return false
	}
	fn := l.functionOf(call.Fun)
	return fn != nil && packagePath(fn.Pkg()) == "context" && (fn.Name() == "Background" || fn.Name() == "TODO") && l.stubFor(fn) == nil
}

// parent reads the parent context of a call of context, which Go stops the
// program on where it is nil, and which must be one the library made.
func (l *lowerer) parent(call *ast.CallExpr) string {
	p := l.value(call.Args[0], l.info.TypeOf(call.Args[0]))
	l.panics(call.Pos(), boxedType(p)+` = ""`, "panic: cannot create context from nil parent")
	l.halts(call.Pos(), boxedType(p)+" \\notin "+contextTypes, "the parent context is of a type the check does not read,")
	return p
}

// Visit the newest binding first, as Go does. A comparison can panic
// even when storing the key was legal, but only if the lookup reaches it.
var contextValue = `RECURSIVE GoContextValue(_, _)
GoContextValue(items, k) ==
  IF items = <<>> THEN [c |-> GoDifferent, v |-> ` + nilBox + `]
  ELSE IF GoTag(Head(items).key) = "" THEN [c |-> GoDifferent, v |-> Head(items).value]
  ELSE LET item == Head(items)
           c == GoBoxCompare(item.key, k)
       IN IF c.blind \/ c.bad # "" \/ c.eq THEN [c |-> c, v |-> item.value]
          ELSE GoContextValue(Tail(items), k)
`

// timeoutUse says what a scenario does with timeouts: makes a context that has
// one, sleeps, and asks a context whether it is done.
type timeoutUse struct{ made, slept, asked bool }

// timeouts records a use, and reads the scenario again where it is the last of
// the three.
func (l *lowerer) timeouts(record func(*timeoutUse)) {
	before := l.receivers.timeouts
	record(&l.receivers.timeouts)
	all := timeoutUse{true, true, true}
	l.retryDispatch = l.retryDispatch || before != all && l.receivers.timeouts == all
}

// asksTimeout ends the check where the code asks a context whether it is done
// or when it will be, in a scenario that makes one with a timeout and sleeps.
// The model never ends such a context, which the sleep may have outlasted.
func (l *lowerer) asksTimeout(call *ast.CallExpr) {
	l.timeouts(func(u *timeoutUse) { u.asked = true })
	if u := l.receivers.timeouts; u.made && u.slept {
		l.halts(call.Pos(), "TRUE", "a context made with a timeout may be done here, since the code sleeps, and the check does not follow when: give time.Sleep a stub that does nothing, or make the context without a timeout,")
	}
}

// causeUse says what a scenario does with causes: gives one to a context, and
// asks a context for one.
type causeUse struct{ given, asked bool }

func (l *lowerer) causes(record func(*causeUse)) {
	before := l.receivers.causes
	record(&l.receivers.causes)
	all := causeUse{true, true}
	l.retryDispatch = l.retryDispatch || before != all && l.receivers.causes == all
}

// causeGiven records a cause the code gives to a context, unless it is nil.
func (l *lowerer) causeGiven(arg ast.Expr) {
	if !l.info.value(arg).IsNil() {
		l.causes(func(u *causeUse) { u.given = true })
	}
}

// asksCause ends the check where the code asks a context for its cause, in a
// scenario that gives one a cause. The model keeps none, so it would skip what
// the code does with it.
func (l *lowerer) asksCause(call *ast.CallExpr) {
	l.causes(func(u *causeUse) { u.asked = true })
	if l.receivers.causes.given {
		l.halts(call.Pos(), "TRUE", "the code gives a context a cause, and the check does not know which one context.Cause gives back: add a stub for context.Cause, or for the function that calls it,")
	}
}

// contextMethod lowers a method of context.Context called on a context the
// library made: it is never done, and Value finds what WithValue added.
func (l *lowerer) contextMethod(call *ast.CallExpr, fn *types.Func, box string) bool {
	anyType := types.Universe.Lookup("any").Type()
	l.halts(call.Pos(), boxedType(box)+" \\notin "+contextTypes, "the context is of a type the check does not read,")
	if fn.Name() != "Value" {
		l.asksTimeout(call)
	}
	switch fn.Name() {
	case "Done":
		l.give(call, l.resultType(call, 0), `""`)
	case "Err":
		l.give(call, l.resultType(call, 0), nilBox)
	case "Value":
		k := l.value(call.Args[0], anyType)
		found := "GoContextValue(" + boxedValue(box) + ", " + k + ")"
		l.checkComparison(call.Pos(), comparisonAt(found+".c"), "context.Value compares keys whose identity the check does not know,")
		l.halts(call.Pos(), found+".v"+" = "+unknownCarried, "another package gave the context, and the check does not know the values it holds: give the call that gave it a stub,")
		l.give(call, anyType, found+".v")
	case "Deadline":
		at, ok := l.local("deadline", l.resultType(call, 0)), l.local("ok", types.Typ[types.Bool])
		l.update(call.Pos(), write(at)+" = "+timeZero, write(ok)+" = FALSE")
		l.setResults(call, at, ok)
	default:
		return false
	}
	return true
}

// isContext reports context.Context.
func isContext(t types.Type) bool {
	return isNamed(t, "context", "Context")
}

// ---- logging

// logs reports a call of log or log/slog that writes or makes nothing the
// program reads.
func (l *lowerer) logs(call *ast.CallExpr) bool {
	fn := l.functionOf(call.Fun)
	if fun, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr); ok {
		if sel := l.selection(fun); sel != nil && sel.Kind() == types.MethodVal {
			fn, _ = sel.Obj().(*types.Func)
		}
	}
	return isLog(fn)
}

func isLog(fn *types.Func) bool {
	if fn == nil || fn.Pkg() == nil {
		return false
	}
	switch packagePath(fn.Pkg()) {
	case "log":
		return strings.HasPrefix(fn.Name(), "Print")
	case "log/slog":
		switch strings.TrimSuffix(fn.Name(), "Context") {
		case "Debug", "Info", "Warn", "Error", "Log", "LogAttrs":
			return true
		}
	}
	return false
}

// logged lowers a call of log or log/slog. The planner has evaluated what
// the call is made on and what it is given, as for any call. A call that
// writes does nothing more, apart from Go's stop on a nil logger.
// slog.Default and log.Default give a logger, Logger.With gives back its
// own, and an attribute such as slog.String is a value the model does not
// look into. Other calls of the packages follow the policy.
func (l *lowerer) logged(call *ast.CallExpr, fn *types.Func, receiver ast.Expr) bool {
	logger := func() string {
		if fun, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr); ok {
			if key, ok := l.temps[ast.Expr(fun)]; ok {
				return read(key)
			}
		}
		return l.expr(receiver)
	}
	switch {
	case l.logs(call):
		if receiver != nil {
			l.checkNil(call.Pos(), logger())
		}
		l.update(call.Pos())
		l.setResults(call)
	case receiver == nil && fn.Name() == "Default":
		l.give(call, l.resultType(call, 0), quote("{"+types.TypeString(l.resultType(call, 0), l.qualify)+"}"))
	case receiver != nil && fn.Name() == "With":
		at := logger()
		l.checkNil(call.Pos(), at)
		l.give(call, l.resultType(call, 0), at)
	case receiver == nil && isAttribute(fn):
		l.give(call, l.resultType(call, 0), l.zero(l.resultType(call, 0)))
	default:
		return false
	}
	return true
}

func isAttribute(fn *types.Func) bool {
	return packagePath(fn.Pkg()) == "log/slog" && fn.Signature().Recv() == nil && attribute[fn.Name()]
}

// attribute names the functions of log/slog that make an attribute.
var attribute = map[string]bool{"Any": true, "Bool": true, "Duration": true, "Float64": true, "Group": true, "Int": true, "Int64": true, "String": true, "Time": true, "Uint64": true}
