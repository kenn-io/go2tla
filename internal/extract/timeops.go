package extract

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"math"
	"slices"
	"strings"
	"time"

	"go.kenn.io/go2tla/internal/tla"
)

// No operation of package time on a time or a duration samples its result. A
// sample such as -1, 0 or 1 leaves out what Go gives, and a rule that Go
// breaks could pass. timeOpOf lists the operations the model computes. Any
// other gives a result that holds every answer (see covered), or a number or
// a text the check does not know (see unknown), or ends the check.

// timeOp is an operation of package time the model computes.
type timeOp struct {
	// lower writes a call of fn. on is the value a method is called on. The
	// call may name a variable that holds fn.
	lower func(l *lowerer, call *ast.CallExpr, fn *types.Func, on string)
	// exact reports whether this call gives what Go gives. Nil means it
	// always does.
	exact func(l *lowerer, call *ast.CallExpr, fn *types.Func) bool
	// object is set for a method of an object the model does not look into, as
	// a Ticker, whose receiver the outside call policy reads.
	object bool
	// drops is set where lower may not read each argument, whose checks, as an
	// index in range, come first then.
	drops bool
}

// timeOpOf gives the operation a function or method of package time is, by
// its name in a stub without the package: Duration.Round. Both the lowering
// and the record of what a check approximates read this list.
func timeOpOf(name string) (timeOp, bool) {
	switch name {
	case "Duration.Nanoseconds", "Duration.Microseconds", "Duration.Milliseconds":
		return timeOp{lower: func(l *lowerer, call *ast.CallExpr, fn *types.Func, d string) {
			l.give(call, l.resultType(call, 0), l.wholeUnits(call.Pos(), name[len("Duration."):], d))
		}}, true
	case "Duration.Abs":
		return timeOp{lower: func(l *lowerer, call *ast.CallExpr, fn *types.Func, d string) {
			// The smallest duration has no opposite, and Go gives the largest.
			l.give(call, l.resultType(call, 0), l.ifKnown("(IF "+d+" = GoSpanMin THEN GoSpanMax ELSE GoSpanSize("+d+"))", d))
		}}, true
	case "Duration.Truncate", "Duration.Round":
		return timeOp{lower: func(l *lowerer, call *ast.CallExpr, fn *types.Func, d string) {
			unit := l.carry(call.Args[0])
			l.give(call, l.resultType(call, 0), l.ifKnown("GoSpan"+name[len("Duration."):]+"("+d+", "+unit+")", d, unit))
		}}, true
	case "Duration.String":
		return timeOp{lower: func(l *lowerer, call *ast.CallExpr, fn *types.Func, d string) {
			l.give(call, l.resultType(call, 0), l.ifLength(call.Pos(), "time."+name, d, "GoSpanText("+d+")"))
		}}, true
	case "ParseDuration":
		return timeOp{drops: true, lower: (*lowerer).parseDuration, exact: func(l *lowerer, call *ast.CallExpr, _ *types.Func) bool {
			_, err := l.constantDuration(call)
			return err == nil
		}}, true
	case "Now":
		// The machine's clock is a guess, so time.Since and time.Until are
		// guesses too where no stub stands in for it.
		return timeOp{exact: never, lower: func(l *lowerer, call *ast.CallExpr, fn *types.Func, _ string) {
			l.setResults(call, l.readClock(call, l.resultType(call, 0)))
		}}, true
	case "Since", "Until":
		return timeOp{exact: (*lowerer).clockStubbed, lower: func(l *lowerer, call *ast.CallExpr, fn *types.Func, _ string) {
			now, ok := l.now(call, fn)
			if !ok {
				return
			}
			if name == "Since" {
				l.subtract(call, now, l.expr(call.Args[0]))
			} else {
				l.subtract(call, l.expr(call.Args[0]), now)
			}
		}}, true
	case "NewTicker", "Ticker.Reset", "Tick":
		return timeOp{exact: never, object: true, lower: func(l *lowerer, call *ast.CallExpr, fn *types.Func, _ string) {
			l.ticks(call, fn)
		}}, true
	case "Sleep":
		return timeOp{lower: func(l *lowerer, call *ast.CallExpr, fn *types.Func, _ string) { l.sleep(call, l.carry(call.Args[0])) }}, true
	case "Unix", "UnixMilli", "UnixMicro":
		return timeOp{lower: func(l *lowerer, call *ast.CallExpr, fn *types.Func, _ string) {
			if at, ok := l.constantTime(call, name); ok {
				l.give(call, l.resultType(call, 0), timeText(at))
				return
			}
			// A number the check does not know, or one the outside call
			// policy made up, gives a time that compares either way.
			args, guessed := make([]string, len(call.Args)), false
			for i, arg := range call.Args {
				args[i] = l.carried(arg, types.Typ[types.Int64])
				guessed = guessed || l.guessed(arg)
			}
			at := "GoTime" + name + "(" + strings.Join(args, ", ") + ")"
			if guessed {
				at = timeAny
			} else if l.wides() {
				at = l.wideTime(call, name, args)
				if l.receivers.unknowns {
					at = "(IF GoLost(" + strings.Join(args, ") \\/ GoLost(") + ") THEN " + timeAny + " ELSE " + at + ")"
				}
			} else if l.unknowns() {
				at = "(IF GoUnknown(" + strings.Join(args, ") \\/ GoUnknown(") + ") THEN " + timeAny + " ELSE " + at + ")"
			}
			l.give(call, l.resultType(call, 0), at)
		}}, true
	case "Date":
		return timeOp{drops: true, exact: func(l *lowerer, call *ast.CallExpr, _ *types.Func) bool {
			_, constant := l.constantTime(call, name)
			return constant
		}, lower: func(l *lowerer, call *ast.CallExpr, fn *types.Func, _ string) {
			if at, ok := l.constantTime(call, name); ok {
				l.give(call, l.resultType(call, 0), timeText(at))
				return
			}
			l.located(call, fn, 7, "Date")
			l.give(call, l.resultType(call, 0), timeAny)
		}}, true
	case "Time.IsZero":
		return timeOp{lower: func(l *lowerer, call *ast.CallExpr, fn *types.Func, t string) {
			key := l.local("result", types.Typ[types.Bool])
			l.emit(call.Pos(), tla.Choices(l.next(), "o", "(IF "+t+" = "+timeAny+" THEN BOOLEAN ELSE {"+t+" = "+timeZero+"})", append(l.settled(), write(key)+" = o")...))
			l.setResults(call, key)
		}}, true
	case "Time.Before", "Time.After", "Time.Equal", "Time.Compare":
		return timeOp{lower: func(l *lowerer, call *ast.CallExpr, fn *types.Func, a string) {
			b, operator, value := l.expr(call.Args[0]), "GoTimeSign", "o.v"
			switch name {
			case "Time.Before":
				operator = "GoTimeLess"
			case "Time.After":
				operator, a, b = "GoTimeLess", b, a
			case "Time.Equal":
				value = "(o.v = 0)"
			}
			key := l.local("result", l.resultType(call, 0))
			l.answered(call.Pos(), key, operator+"("+clockRead+", "+a+", "+b+")", value)
			l.setResults(call, key)
		}}, true
	case "Time.Sub":
		return timeOp{lower: func(l *lowerer, call *ast.CallExpr, fn *types.Func, t string) {
			l.subtract(call, t, l.expr(call.Args[0]))
		}}, true
	case "Time.UTC", "Time.Local", "Time.In":
		return timeOp{lower: func(l *lowerer, call *ast.CallExpr, fn *types.Func, t string) {
			// These drop the monotonic reading. Where the time is shown is
			// not modeled, and the check refuses == on times.
			if name == "Time.In" {
				l.located(call, fn, 0, "Time.In")
			}
			l.dropsClock(call)
			l.give(call, l.resultType(call, 0), "GoTimeWall("+t+")")
		}}, true
	case "Time.Round", "Time.Truncate":
		return timeOp{lower: func(l *lowerer, call *ast.CallExpr, fn *types.Func, t string) {
			d := l.expr(call.Args[0])
			l.give(call, l.resultType(call, 0), "GoTime"+name[len("Time."):]+"("+t+", "+d+")")
		}}, true
	case "Time.Add":
		return timeOp{lower: func(l *lowerer, call *ast.CallExpr, fn *types.Func, t string) {
			d, add := l.carry(call.Args[0]), "GoTimeAdd"
			if l.elapses() {
				add = "GoGapShift"
			}
			l.give(call, l.resultType(call, 0), add+"("+t+", "+d+")")
		}}, true
	case "Time.AddDate":
		return timeOp{drops: true, exact: func(l *lowerer, call *ast.CallExpr, _ *types.Func) bool { return l.noShift(call) && l.inUTC(call) }, lower: (*lowerer).addDate}, true
	case "Time.Unix", "Time.UnixMilli", "Time.UnixMicro", "Time.UnixNano":
		return timeOp{lower: func(l *lowerer, call *ast.CallExpr, fn *types.Func, t string) {
			l.sinceEpoch(call, name[len("Time."):], t)
		}}, true
	case "Time.Nanosecond":
		return timeOp{lower: func(l *lowerer, call *ast.CallExpr, fn *types.Func, t string) {
			// No time zone moves a time by part of a second.
			l.give(call, l.resultType(call, 0), l.takenFrom(call.Pos(), "time."+name, "(IF ("+t+").by = GoYearOne THEN ("+t+").at[3] ELSE "+l.unknown(call.Pos(), "time."+name)+")"))
		}}, true
	}
	return timeOp{}, false
}

func never(*lowerer, *ast.CallExpr, *types.Func) bool { return false }

// clockStubbed reports a scenario with a stub for time.Now, which is then
// the clock of time.Since and time.Until too.
func (l *lowerer) clockStubbed(_ *ast.CallExpr, fn *types.Func) bool {
	clock, _ := fn.Pkg().Scope().Lookup("Now").(*types.Func)
	return clock != nil && l.stubFor(clock) != nil
}

// located adds Go's stop on a nil location, the argument at index.
func (l *lowerer) located(call *ast.CallExpr, fn *types.Func, index int, name string) {
	arg := call.Args[index]
	l.panics(call.Pos(), l.value(arg, fn.Signature().Params().At(index).Type())+` = ""`, "panic: time: missing Location in call to "+name)
}

// parsesIn adds Go's stop on a nil location to time.ParseInLocation, which makes
// the time with Date. It gives an error before that for a text it cannot parse,
// and needs no location for one that names its zone, so it may also go on.
func (l *lowerer) parsesIn(call *ast.CallExpr, fn *types.Func) {
	stops := l.local("stops", types.Typ[types.Bool])
	location := l.value(call.Args[2], fn.Signature().Params().At(2).Type())
	l.emit(call.Pos(), tla.Choices(l.next(), "o", "(IF "+location+` = "" THEN BOOLEAN ELSE {FALSE})`, append(l.settled(), write(stops)+" = o")...))
	l.panics(call.Pos(), read(stops), "panic: time: missing Location in call to Date")
}

// ticks lowers a call that starts a ticker. Go stops the program on a period that
// is not positive, and gives no channel where Tick gets one.
func (l *lowerer) ticks(call *ast.CallExpr, fn *types.Func) {
	if fn.Name() == "Tick" && !l.discards(call, 0) {
		l.refuse(call.Pos(), "time.Tick gives a channel, which a scenario check does not make up: use time.NewTicker, or add a stub for it, \"time.Tick\", to the scenario's Stubs")
		return
	}
	d := l.carry(call.Args[0])
	period := l.local("period", types.Typ[types.Bool])
	if l.elapses() {
		l.answered(call.Pos(), period, "GoGapLess("+clockRead+", "+spanZero+", "+d+")", "o.v")
	} else {
		l.update(call.Pos(), write(period)+" = GoSpanLess("+spanZero+", "+d+")")
	}
	switch fn.Name() {
	case "Tick":
		l.halts(call.Pos(), "~"+read(period), "time.Tick gets a period that is not positive, and gives a nil channel, which the check does not follow,")
	case "NewTicker":
		l.panics(call.Pos(), "~"+read(period), "panic: non-positive interval for NewTicker")
	default:
		l.panics(call.Pos(), "~"+read(period), "panic: non-positive interval for Ticker.Reset")
	}
	l.choose(call, l.calledSig(call, fn).Results(), nil, nil)
}

// inUTC reports a method called on a time the expression itself puts in UTC,
// where the calendar has no gaps.
func (l *lowerer) inUTC(call *ast.CallExpr) bool {
	fun, _ := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if fun == nil {
		return false
	}
	on, _ := ast.Unparen(fun.X).(*ast.CallExpr)
	if on == nil {
		return false
	}
	switch timeName(l.functionOf(on.Fun)) {
	case "Time.UTC":
		return true
	case "Date":
		return len(on.Args) > 0 && l.isUTC(on.Args[len(on.Args)-1])
	}
	return false
}

// addDate lowers Time.AddDate. A shift by a constant of less than 1,000
// years cannot reach the zero time from a reading of the clock. Outside UTC even
// a shift by nothing may move a time, which the clocks went over twice.
func (l *lowerer) addDate(call *ast.CallExpr, _ *types.Func, t string) {
	if l.noShift(call) && l.inUTC(call) {
		l.give(call, l.resultType(call, 0), "GoTimeWall("+t+")")
		return
	}
	days := int64(0)
	for i, unit := range []int64{366, 31, 1} {
		v := l.info.value(call.Args[i]).Value
		if v == nil {
			l.give(call, l.resultType(call, 0), timeAny)
			return
		}
		n, _ := constant.Int64Val(v)
		if n < -1_000_000 || n > 1_000_000 {
			n = 1_000_000
		}
		days += max(n, -n) * unit
	}
	if days >= 366_000 {
		l.give(call, l.resultType(call, 0), timeAny)
		return
	}
	near := "(" + t + `).by[1] = "*" \/ ((` + t + ").by = GoYearOne /\\ (" + t + ").at[1] <= 366000)"
	l.give(call, l.resultType(call, 0), "(IF "+near+" THEN "+timeAny+" ELSE "+timeMade+")")
}

// sinceEpoch lowers a count of units since 1970, which Go rounds down. The
// check does not know it for a reading of the machine's clock, nor past the
// 32 bits the checker computes in.
func (l *lowerer) sinceEpoch(call *ast.CallExpr, name, t string) {
	unit, counted := time.Second, "86400, 1, 1000000000"
	switch name {
	case "UnixMilli":
		unit, counted = time.Millisecond, "86400000, 1000, 1000000"
	case "UnixMicro":
		// So few days fit that their microseconds never count.
		unit, counted = time.Microsecond, "0, 1000000, 1000"
	case "UnixNano":
		unit, counted = time.Nanosecond, "0, 1000000000, 1"
	}
	epoch := time.Unix(0, 0)
	first, last := epoch.Add(math.MinInt32*unit), epoch.Add(math.MaxInt32*unit+unit-1)
	known := "(" + t + ").by = GoYearOne /\\ ~GoSpanLess((" + t + ").at, " + timeText(first) + ".at) /\\ ~GoSpanLess(" + timeText(last) + ".at, (" + t + ").at)"
	what := "time.Time." + name
	l.give(call, l.resultType(call, 0), l.takenFrom(call.Pos(), what, "(IF "+known+" THEN GoTimeCount("+t+", "+counted+") ELSE "+l.unknown(call.Pos(), what)+")"))
}

// unknown writes a number or a text the check does not know, which what gave
// at pos. The code can keep it and pass it on. The checker stops at any sum,
// order or part of one, since it is a record and no number or text. It does
// not stop where two are compared or one is printed, so the model tests for
// those (see unknownIn).
//
// A known number or text has no label to tell it from this one, so the checker
// also stops where one path of a step has a known value in a place and another
// has this in it, and the check ends as at any other use. A constant of the
// checker's own, which it can order beside a number, would get past that. But
// it is also just unequal to every number, so a comparison that forgot to test
// for it would go on, and the check could pass wrongly.
func (l *lowerer) unknown(pos token.Pos, what string) string {
	if !l.receivers.unknowns {
		l.receivers.unknowns, l.retryDispatch = true, true
	}
	return "[unknown |-> " + quote(what+" at "+l.position(pos).String()) + "]"
}

// unknowns reports a scenario in which a number or a text may be unknown, or
// an integer past 32 bits, which the model holds as one (see wideints.go).
func (l *lowerer) unknowns() bool {
	return l.wides() || l.receivers != nil && l.receivers.unknowns || l.receivers == nil && l.p != nil && l.p.unknowns
}

// ifKnownScalar gives value, made from the numbers and texts given, or the
// first of them the check does not know.
func (l *lowerer) ifKnownScalar(value string, given ...string) string {
	if !l.unknowns() {
		return value
	}
	var out strings.Builder
	for _, v := range given {
		if !literal(v) {
			out.WriteString("IF GoUnknown(" + v + ") THEN " + v + " ELSE ")
		}
	}
	if out.Len() == 0 {
		return value
	}
	return "(" + out.String() + value + ")"
}

// literal reports a number or a text written out.
func literal(v string) bool {
	return tla.Atomic(v) && v != "" && strings.IndexByte(`-0123456789"`, v[0]) >= 0
}

// ifLength gives value, computed from the length of the duration d, or what
// the check does not know where d is the time between two clock readings.
func (l *lowerer) ifLength(pos token.Pos, what, d, value string) string {
	if l.numbersMadeUp() {
		return l.unknown(pos, what)
	}
	if !l.elapses() {
		return value
	}
	return "(IF GoGapKnown(" + d + ") THEN " + value + " ELSE " + l.unknown(pos, what) + ")"
}

// counted gives count, made from the length of the duration d, or a number
// the check does not know where d is of unknown length or fits does not hold.
func (l *lowerer) counted(pos token.Pos, what, d, fits, count string) string {
	return l.takenFrom(pos, what, "(IF "+l.whereKnown(d)+fits+" THEN "+count+" ELSE "+l.unknown(pos, what)+")")
}

// timeName is a function or method of package time as timeOpOf names it, or
// "" for any other.
func timeName(fn *types.Func) string {
	if fn == nil || packagePath(fn.Pkg()) != "time" {
		return ""
	}
	recv := fn.Signature().Recv()
	if recv == nil {
		return fn.Name()
	}
	of, _ := receiverOf(recv)
	named, ok := types.Unalias(of).(*types.Named)
	if !ok {
		return ""
	}
	return named.Obj().Name() + "." + fn.Name()
}

// computedType reports a type whose operations must not be sampled.
func computedType(t types.Type) bool { return isDuration(t) || isTime(t) }

// answersTime reports a method of package time whose result must not be
// sampled: one that reads such a value, or gives the text of another, as
// Month.String does.
func answersTime(fn *types.Func) bool { return computedMethod(fn) || timeUnknown[timeName(fn)] }

// computedMethod reports a method that reads such a value.
func computedMethod(fn *types.Func) bool {
	recv := fn.Signature().Recv()
	if recv == nil || packagePath(fn.Pkg()) != "time" {
		return false
	}
	of, pointer := receiverOf(recv)
	return !pointer && computedType(of)
}

// writesTime reports a method that decodes a text or bytes into the time it is
// called on, as UnmarshalText does.
func writesTime(fn *types.Func) bool {
	recv := fn.Signature().Recv()
	if recv == nil || packagePath(fn.Pkg()) != "time" {
		return false
	}
	of, pointer := receiverOf(recv)
	return pointer && isTime(of)
}

// decodeTime lowers a call of such a method: the time takes a value the policy
// makes up, as json.Unmarshal(raw, &t) gives it, or keeps its own beside an
// error. A call that does not name the time itself ends the check.
func (l *lowerer) decodeTime(call *ast.CallExpr, fn *types.Func) {
	l.makeArgs(call, nil)
	fun, _ := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	sel := l.selection(fun)
	_, deferred := l.temps[ast.Expr(fun)]
	if sel == nil || sel.Kind() != types.MethodVal || len(sel.Index()) > 1 || deferred {
		l.halts(call.Pos(), "TRUE", types.ExprString(call.Fun)+" writes a time the check does not follow: call it on a time.Time by its name,")
	} else {
		e, isPointer := fun.X, false
		if t := l.info.TypeOf(e); t != nil {
			_, isPointer = t.Underlying().(*types.Pointer)
		}
		if !isPointer {
			e = &ast.UnaryExpr{OpPos: e.Pos(), Op: token.AND, X: e}
		}
		p, pointer, ok := l.fillPlace(e)
		if !ok {
			return
		}
		if pointer != "" {
			l.checkNil(call.Pos(), pointer)
		}
		of, _ := receiverOf(fn.Signature().Recv())
		l.fillAt(call, of, p, "")
	}
	l.choose(call, l.calledSig(call, fn).Results(), nil, nil)
}

// exactTime reports a call of package time that gives what Go gives.
func (l *lowerer) exactTime(call *ast.CallExpr, fn *types.Func) bool {
	op, ok := timeOpOf(timeName(fn))
	return ok && (op.exact == nil || op.exact(l, call, fn))
}

// timeUnknown lists the operations of package time that only give a number or a
// text the model does not compute: an unknown one. What else an Append or a
// Marshal method gives ends the check (see endTime).
var timeUnknown = map[string]bool{
	"Time.Clock": true, "Time.Date": true, "Time.Day": true, "Time.Hour": true, "Time.ISOWeek": true,
	"Time.Minute": true, "Time.Month": true, "Time.Second": true, "Time.Weekday": true, "Time.Year": true, "Time.YearDay": true,
	"Time.Format": true, "Time.GoString": true, "Time.String": true, "Time.Zone": true,
	"Time.AppendBinary": true, "Time.AppendFormat": true, "Time.AppendText": true,
	"Time.GobEncode": true, "Time.MarshalBinary": true, "Time.MarshalJSON": true, "Time.MarshalText": true,
	"Location.String": true, "Month.String": true, "Weekday.String": true, "ParseError.Error": true,
}

// timeSampled lists those whose every answer the outside call policy gives: a
// boolean, a time that compares either way, an error, a float, whose every use
// ends the check, or an object of the package the code can only pass on.
var timeSampled = map[string]bool{
	"Duration.Hours": true, "Duration.Minutes": true, "Duration.Seconds": true,
	"After": true, "AfterFunc": true, "FixedZone": true, "LoadLocation": true, "LoadLocationFromTZData": true, "NewTimer": true,
	"Parse": true, "ParseInLocation": true, "Time.IsDST": true, "Time.Location": true, "Time.ZoneBounds": true,
	"Ticker.Stop": true, "Timer.Reset": true, "Timer.Stop": true,
}

// timeCall lowers a call of package time, and reports whether it was one it
// need not leave to the outside call policy. A function none of the lists names
// is refused, so one that a later Go adds is not sampled.
func (l *lowerer) timeCall(call *ast.CallExpr, fn *types.Func) bool {
	name := timeName(fn)
	if name == "" {
		return false
	}
	if len(call.Args) < fn.Signature().Params().Len() {
		l.refuse(call.Pos(), "%s gets what one call returns as its arguments, which a scenario check does not read: give each result a name first", l.called(call, fn))
		return true
	}
	if writesTime(fn) {
		l.decodeTime(call, fn)
		return true
	}
	op, listed := timeOpOf(name)
	fun, _ := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if name == "ParseInLocation" {
		l.parsesIn(call, fn)
	}
	if timeSampled[name] {
		// The policy reads any other receiver.
		return !l.madeOrPromoted(call, fn, fun)
	}
	if !listed && !timeUnknown[name] {
		l.refuse(call.Pos(), "%s is not among the functions of package time a scenario check reads: add a stub for it, %q, to the scenario's Stubs", l.called(call, fn), l.calleeName(fn))
		return true
	}
	on := ""
	switch {
	case fn.Signature().Recv() == nil:
	case listed && op.object || !computedMethod(fn):
		if fun == nil {
			break
		}
		if !l.madeOrPromoted(call, fn, fun) {
			return true
		}
		if !promoted(l.selection(fun)) {
			l.outsideReceiver(call, fn, fun)
		}
	default:
		if key, ok := l.temps[fun]; ok && fun != nil {
			// A deferred call saved it at the defer statement.
			on = read(key)
		} else if on, _, ok = l.receive(fun); !ok {
			return true
		}
	}
	if !listed || op.drops {
		l.makeArgs(call, nil)
	}
	if listed {
		op.lower(l, call, fn, on)
		return true
	}
	l.endTime(call, fn)
	return true
}

// madeOrPromoted reads the receivers the outside call policy does not, for the
// checks Go makes there, and reports whether it could: the embedded field a
// promoted method is called on, and a value made in the call, as []T{x}[i].
func (l *lowerer) madeOrPromoted(call *ast.CallExpr, fn *types.Func, fun *ast.SelectorExpr) bool {
	sel := l.selection(fun)
	if promoted(sel) {
		return l.promotedReceiver(call, fn, fun)
	}
	if _, saved := l.temps[fun]; !saved && sel != nil && sel.Kind() == types.MethodVal && makes(l, fun.X) {
		if _, pointer := l.info.TypeOf(fun.X).Underlying().(*types.Pointer); !pointer {
			l.carry(fun.X)
		}
	}
	return true
}

// promoted reports a method of an embedded field.
func promoted(sel *types.Selection) bool {
	return sel != nil && sel.Kind() == types.MethodVal && len(sel.Index()) > 1
}

// promotedReceiver reads the embedded field such a method is called on, which
// may be or lie behind a nil pointer, and reports whether it could.
func (l *lowerer) promotedReceiver(call *ast.CallExpr, fn *types.Func, fun *ast.SelectorExpr) bool {
	recv := fn.Signature().Recv().Type()
	var on string
	if key, saved := l.temps[fun]; saved {
		// A deferred call saved it at the defer statement.
		on = read(key)
	} else if value, _, ok := l.receive(fun); ok {
		on = value
	} else {
		return false
	}
	if _, pointer := recv.Underlying().(*types.Pointer); pointer {
		l.halts(call.Pos(), on+` = ""`, l.called(call, fn)+" is called on a nil "+types.TypeString(recv, l.qualify)+", which the check does not follow,")
		if panics := zeroTimer(fn); panics != "" {
			l.panics(call.Pos(), notStarted(fn, on), panics)
		}
	}
	return true
}

// covered reports a call through an interface each of whose results is of a
// type the outside call policy gives every value of, or one whose every use the
// check stops at.
func (l *lowerer) covered(call *ast.CallExpr, fn *types.Func) bool {
	for v := range l.calledSig(call, fn).Results().Variables() {
		k, _ := l.kindOf(v.Type())
		if k != boolean && !isFloat(v.Type()) && !l.handle(v.Type()) && !isError(v.Type()) && !isTime(v.Type()) {
			return false
		}
	}
	return true
}

// endTime gives a number or a text the check does not know for each result of
// an operation the model does not compute. A result of any other type that
// the code keeps ends the check.
func (l *lowerer) endTime(call *ast.CallExpr, fn *types.Func) {
	name := l.calleeName(fn)
	results := l.calledSig(call, fn).Results()
	keys, writes := make([]string, results.Len()), make([]string, results.Len())
	for i := range keys {
		t := results.At(i).Type()
		value := l.zero(t)
		if k, _ := l.kindOf(t); k == integer || k == text {
			value = l.unknown(call.Pos(), name)
		} else if !l.discards(call, i) || strings.HasPrefix(fn.Name(), "Append") {
			// An Append method writes into its argument, also where Go
			// drops what it returns.
			l.halts(call.Pos(), "TRUE", name+" gives what the model does not compute: add a stub for it, "+quote(name)+", to the scenario's Stubs,")
		}
		keys[i] = l.local("result", t)
		writes[i] = write(keys[i]) + " = " + value
	}
	l.update(call.Pos(), writes...)
	l.setResults(call, keys...)
}

// constantDuration parses the constant text time.ParseDuration is given.
func (l *lowerer) constantDuration(call *ast.CallExpr) (string, error) {
	v := l.info.value(call.Args[0]).Value
	if v == nil {
		return "", fmt.Errorf("the text is not a constant")
	}
	d, err := time.ParseDuration(constant.StringVal(v))
	return spanText(int64(d)), err
}

func (l *lowerer) parseDuration(call *ast.CallExpr, _ *types.Func, _ string) {
	l.madeError()
	d, err := l.constantDuration(call)
	if err != nil && l.info.value(call.Args[0]).Value == nil {
		// The text may be a duration, which then compares either way, or
		// none, for which Go gives zero and an error.
		l.gap()
		results := l.info.TypeOf(call).(*types.Tuple)
		value, problem := l.local("result", results.At(0).Type()), l.local("result", results.At(1).Type())
		l.emit(call.Pos(), tla.Choices(l.next(), "o", "{<<"+l.ownLengths("GoGapAny")+", "+nilBox+">>, <<"+spanZero+", "+l.madeUpBox(outsideErrorTag)+">>}",
			append(l.settled(), write(value)+" = o[1]", write(problem)+" = o[2]")...))
		l.setResults(call, value, problem)
		return
	}
	failed := nilBox
	if err != nil {
		// Go gives zero and an error.
		d, failed = spanZero, l.madeUpBox(outsideErrorTag)
	}
	results := l.info.TypeOf(call).(*types.Tuple)
	value, problem := l.local("result", results.At(0).Type()), l.local("result", results.At(1).Type())
	l.update(call.Pos(), write(value)+" = "+d, write(problem)+" = "+failed)
	l.setResults(call, value, problem)
}

// printedTime gives the text fmt prints for a duration or a time with %v, %s
// or %q. The text of a time depends on a time zone.
func (l *lowerer) printedTime(arg ast.Expr, t types.Type) string {
	value := l.carried(arg, t)
	if isTime(t) {
		return l.unknown(arg.Pos(), "the text of a time.Time")
	}
	return l.ifLength(arg.Pos(), "the text of a time.Duration", value, "GoSpanText("+value+")")
}

// timeInInterface ends the check where a method called on the interface box
// runs a method of a time or a duration, also one a type embeds, whose
// result must not be sampled.
//
// A method that gives only numbers and texts goes on with unknown ones, in the
// slots outs, at end.
func (l *lowerer) timeInInterface(call *ast.CallExpr, fn *types.Func, box string, outs []string, end int) {
	l.receivers.guessing = true
	for _, held := range l.receivers.timeBoxes {
		of := timeBox{l.p.types.of(held.key()), held.typ}
		sel := methodSelection(of.typ, nil, fn.Name())
		if sel == nil {
			continue
		}
		method := sel.Obj().(*types.Func)
		if !writesTime(method) && (!answersTime(method) || method.Name() != "In" && l.covered(call, fn) || l.dropsAll(call, fn) && method.Name() != "In" && !strings.HasPrefix(method.Name(), "Append")) {
			continue
		}
		if !sel.Indirect() && !writesTime(method) && !strings.HasPrefix(method.Name(), "Append") && l.givesScalars(call, fn) {
			next := l.when(call.Pos(), boxedType(box)+" = "+quote(of.tag))
			writes := make([]string, len(outs))
			l.makeArgs(call, nil)
			for i, key := range outs {
				writes[i] = write(key) + " = " + l.unknown(call.Pos(), l.calleeName(fn))
			}
			l.update(call.Pos(), writes...)
			l.jump(call.Pos(), end)
			l.mark(next)
			continue
		}
		l.halts(call.Pos(), boxedType(box)+" = "+quote(of.tag), "the interface holds a "+of.printed+", whose "+fn.Name()+" a check does not follow through an interface: call it on the value itself,")
	}
}

// givesScalars reports a call that gives only numbers and texts.
func (l *lowerer) givesScalars(call *ast.CallExpr, fn *types.Func) bool {
	for v := range l.calledSig(call, fn).Results().Variables() {
		if k, _ := l.kindOf(v.Type()); k != integer && k != text {
			return false
		}
	}
	return true
}

// dropsAll reports a call whose every result Go drops.
func (l *lowerer) dropsAll(call *ast.CallExpr, fn *types.Func) bool {
	for i := range l.calledSig(call, fn).Results().Len() {
		if !l.discards(call, i) {
			return false
		}
	}
	return true
}

// boxesTime records a type the scenario puts in an interface that has a
// method whose result must not be sampled, and reads the scenario again where a call
// of an interface may have run one.
func (l *lowerer) boxesTime(of typeTag, t types.Type) {
	if slices.ContainsFunc(l.receivers.timeBoxes, func(b timeBox) bool { return b.key() == of.key() }) {
		return
	}
	for sel := range types.NewMethodSet(t).Methods() {
		if fn, ok := sel.Obj().(*types.Func); ok && answersTime(fn) {
			l.receivers.timeBoxes = append(l.receivers.timeBoxes, timeBox{of, t})
			slices.SortFunc(l.receivers.timeBoxes, func(a, b timeBox) int { return strings.Compare(a.identity, b.identity) })
			l.retryDispatch = l.retryDispatch || l.receivers.guessing
			return
		}
	}
}

// A timeBox is a type in an interface that has such a method.
type timeBox struct {
	typeTag
	typ types.Type
}
