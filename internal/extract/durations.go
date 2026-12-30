package extract

import (
	"go/ast"
	"go/types"
)

// The Seconds method of a time.Duration (see spans.go) gives a
// float64, which the model does not hold, but code most often turns it
// straight back into an integer, as int64(retryAfter.Seconds()) does for a
// Retry-After header. Go drops the fraction toward zero there, which counts
// the whole seconds. The call stays in the order of the
// statement: it keeps the duration where Go calls it, and the conversion
// counts what it kept.

// durationOf gives d of d.Seconds() of a time.Duration, read with info, or
// nil.
func durationOf(info typeView, e ast.Expr) ast.Expr {
	call, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok || len(call.Args) != 0 {
		return nil
	}
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Seconds" || !isNamed(info.TypeOf(sel.X), "time", "Duration") {
		return nil
	}
	return sel.X
}

// convertedSeconds reports d.Seconds() that an integer conversion is
// given, as int64(d.Seconds()).
func (l *lowerer) convertedSeconds(call *ast.CallExpr) bool {
	if l.secondsConverted == nil {
		l.secondsConverted = secondsConverted(l.info, l.pkg.Files)
	}
	return l.secondsConverted[call]
}

// secondsConverted finds each d.Seconds() in files that an integer
// conversion is given. A conversion whose type the type check did not
// resolve, as where an import is missing, is none.
func secondsConverted(info typeView, files []*ast.File) map[*ast.CallExpr]bool {
	found := map[*ast.CallExpr]bool{}
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			conv, ok := n.(*ast.CallExpr)
			if !ok || len(conv.Args) != 1 || !info.value(conv.Fun).IsType() {
				return true
			}
			if t := info.TypeOf(conv); t == nil || !isInteger(t) {
				return true
			}
			if inner, ok := ast.Unparen(conv.Args[0]).(*ast.CallExpr); ok && durationOf(info, inner) != nil {
				found[inner] = true
			}
			return true
		})
	}
	return found
}

// keepSeconds lowers d.Seconds() that an integer conversion is given: it
// keeps d in a slot of its own, where Go calls the method.
func (l *lowerer) keepSeconds(call *ast.CallExpr) {
	d := durationOf(l.info, call)
	t, value := l.info.TypeOf(d), l.carry(d)
	key := l.local("seconds", t)
	l.update(call.Pos(), write(key)+" = "+value)
	l.setResults(call, key)
}

// wholeSeconds reads int(d.Seconds()) of a duration d, converted to the
// integer type to: the whole seconds of d, toward zero.
func (l *lowerer) wholeSeconds(x *ast.CallExpr, to types.Type) string {
	inner := ast.Unparen(x.Args[0]).(*ast.CallExpr)
	keys, kept := l.results[inner]
	if !kept || len(keys) != 1 {
		l.refuse(x.Pos(), "a scenario check does not read %s where it is written yet", types.ExprString(x))
		return "0"
	}
	d := read(keys[0])
	// Go adds the seconds and the fraction as float64s. From 194 days on, a
	// fraction just below a second can round up to a whole one.
	size := "GoSpanSize(" + d + ")"
	l.halts(x.Pos(), l.whereKnown(d)+"~GoSpanLess("+size+", "+spanText(1<<24*nanosPerSecond)+") /\\ "+size+"[3] > 999999000", "the float64 time.Duration.Seconds gives may round up to the next second, which the model does not follow: divide by time.Second,")
	value := l.wholeUnits(x.Pos(), "Seconds", d)
	if isDuration(to) {
		l.gap()
		return "(IF GoUnknown(" + value + ") THEN GoGapAny ELSE GoSpanOf(" + value + "))"
	}
	l.within(x.Pos(), to, value)
	return value
}
