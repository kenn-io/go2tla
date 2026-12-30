package extract

import (
	"fmt"
	"go/ast"
	"go/types"
	"strconv"
	"strings"
)

// time.AfterFunc(d, f) runs f on a goroutine of its own once d has passed,
// unless the timer it gives is stopped first. The check reads f as a go
// statement's function and starts its goroutine where AfterFunc is called,
// so f may run at any later step, as no clock says when d has passed. The
// timer is an object of its own,
//
//	[armed |-> TRUE, run |-> <<n, what the goroutine is given ...>>]
//
// where n is the routine, which says what kinds the rest are (see boxes.go).
//
// The goroutine runs f only where the timer is armed when it starts, and
// disarms it. Stop disarms it and reports whether it was armed: true where
// f will not run. Reset reports the same, and arms it again; where it was
// not armed it starts another goroutine of the same routine, with what the
// first was given.

// timerSite is the name of a place that makes such timers, in an object's
// identity. It is no Go identifier, so no type of the package can share it.
const timerSite = "after-func"

// timerSpawn is the routine of an AfterFunc call, and how many values its
// goroutines are given before the timer.
type timerSpawn struct {
	sp    *spawn
	arity int
	// at is where the AfterFunc call is.
	at string
}

// afterFunc lowers a call of time.AfterFunc, and reports whether it did.
func (l *lowerer) afterFunc(call *ast.CallExpr, fn *types.Func) bool {
	if writerKey(fn) != "time.AfterFunc" || l.stubFor(fn) != nil || len(call.Args) != 2 {
		return false
	}
	results := fn.Signature().Results()
	key := l.local("timer", results.At(0).Type())
	l.evaluate(call.Args[0])
	// C, the channel time.NewTimer's timers send on, is nil in one
	// AfterFunc makes.
	l.objectAt(call.Pos(), key, "[armed |-> TRUE, run |-> <<0>>, C |-> \"\"]", timerSite, nil)
	// f, read as the function of a go statement that calls it.
	run := &ast.CallExpr{Fun: call.Args[1], Lparen: call.Args[1].End(), Rparen: call.Args[1].End()}
	sp, given := l.launchWith(call, run, nil, read(key))
	if sp == nil {
		return true
	}
	l.update(call.Pos(), "!.h["+read(key)+"].run = <<"+strings.Join(append([]string{strconv.Itoa(sp.index)}, given...), ", ")+">>")
	known := false
	for _, t := range l.p.timerSpawns {
		known = known || t.sp == sp
	}
	if !known {
		l.p.timerSpawns = append(l.p.timerSpawns, timerSpawn{sp: sp, arity: len(given), at: l.position(call.Pos()).String()})
	}
	l.setResults(call, key)
	return true
}

// makesAfterFunc reports a package that calls time.AfterFunc anywhere. Only
// in one does a timer's Stop or Reset read what AfterFunc made; in any
// other they stay calls outside the package, and its models as they were.
func (pkg Package) makesAfterFunc() bool {
	// The type checker resolves both qualified and dot imports.
	for id, obj := range pkg.Info.Uses {
		if id.Name == "AfterFunc" {
			if fn, ok := obj.(*types.Func); ok && fn.Pkg() != nil && fn.Pkg().Path() == "time" {
				return true
			}
		}
	}
	return false
}

// isTimer reports a time.Timer or a time.Ticker.
func isTimer(t types.Type) bool {
	return isNamed(t, "time", "Timer") || isNamed(t, "time", "Ticker")
}

// notStarted holds for a pointer to a timer or a ticker no function of package
// time started, as a zero one, by the field Go tells it by. The outside call
// policy sets that field, as any, in what it makes up.
func notStarted(fn *types.Func, pointer string) string {
	of, _ := receiverOf(fn.Signature().Recv())
	return "~s.h[" + pointer + "].init" + types.Unalias(of).(*types.Named).Obj().Name()
}

// zeroTimer is the panic of a method called on one, or "" for a method that has
// none: the Stop of a zero Ticker does nothing.
func zeroTimer(fn *types.Func) string {
	switch timeName(fn) {
	case "Timer.Stop", "Timer.Reset":
		return "panic: time: " + fn.Name() + " called on uninitialized Timer"
	case "Ticker.Reset":
		return "panic: time: Reset called on uninitialized Ticker"
	}
	return ""
}

// timerMethod lowers Stop or Reset on a *time.Timer in a package that
// calls time.AfterFunc, and reports whether it did. A timer AfterFunc did
// not make, as one time.NewTimer made, reports either, as the policy has
// it.
func (l *lowerer) timerMethod(call *ast.CallExpr, fn *types.Func, receiver ast.Expr) bool {
	name := writerKey(fn)
	if name != "time.Timer.Stop" && name != "time.Timer.Reset" || l.stubFor(fn) != nil || !l.pkg.afterFunc() {
		return false
	}
	if receiver != nil && isTimer(l.info.TypeOf(receiver)) {
		// One held by value is none AfterFunc made (see outsideReceiver).
		return false
	}
	// A Stop or a Reset a type gets from a *time.Timer it embeds acts on
	// the timer the field holds, which the check does not follow here.
	if fun, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr); ok {
		if sel := l.selection(fun); sel != nil && len(sel.Index()) > 1 {
			l.refuse(call.Pos(), "%s is a method a type gets from a *time.Timer it embeds, which a scenario check does not follow in a package that calls time.AfterFunc: call it on the timer itself", l.called(call, fn))
			return true
		}
	}
	outs := l.resultSlots(fn.Signature().Results())
	t := l.heldCallee(call, receiver)
	next := l.next()
	settled := strings.Join(append(l.settled(), "!.pc = "+next), ", ")
	out := write(outs[0])
	other := "{[s EXCEPT " + out + " = b, " + settled + "] : b \\in BOOLEAN}"
	var ours string
	if name == "time.Timer.Stop" {
		ours = "{[s EXCEPT !.h[" + t + "].armed = FALSE, " + out + " = s.h[" + t + "].armed, " + settled + "]}"
	} else {
		ours = "IF s.h[" + t + "].armed THEN {[s EXCEPT " + out + " = TRUE, " + settled + "]} ELSE GoTimerRestart([s EXCEPT !.h[" + t + "].armed = TRUE, " + out + " = FALSE, " + settled + "], " + t + ")"
	}
	// A timer's runtime takes a lock, so its goroutine may start just
	// before: the call is a step of its own, as a channel operation is.
	// A nil timer stops the program, in the step itself, as close does.
	effect := "IF " + t + ` = "" THEN ` + l.syncPanic(call, nilPointerPanic) + " ELSE IF " + t + " \\in GoTimers THEN " + ours + " ELSE IF " + notStarted(fn, t) + " THEN " + l.syncPanic(call, zeroTimer(fn)) + " ELSE " + other
	stop := l.stopAt(call, "Timer."+fn.Name(), types.ExprString(call))
	l.syncStep(call.Pos(), stop, "", effect)
	l.setResults(call, outs...)
	return true
}

// timerRestart is GoTimerRestart, which starts another goroutine of the
// routine of the AfterFunc call that made timer t, with what the first was
// given, as Reset does where the timer had fired or been stopped. Where the
// routine has started as many goroutines as a go statement may, the check
// ends there.
func (p *Program) timerRestart() string {
	var cases []string
	for _, t := range p.timerSpawns {
		var instances, args []string
		for _, g := range t.sp.goroutines {
			instances = append(instances, quote(g))
		}
		for n := range t.arity {
			args = append(args, "s.h[t].run["+strconv.Itoa(n+2)+"]")
		}
		args = append(args, "t")
		halt := "GoHalt(s, " + quote(fmt.Sprintf("this timer's Reset would start more than %d goroutines, the most one AfterFunc may start in a check, at %s", goroutinesPerGo, t.at)) + ")"
		cases = append(cases, "s.h[t].run[1] = "+strconv.Itoa(t.sp.index)+" -> LET free == {"+strings.Join(instances, ", ")+"} \\ (s.y \\cup DOMAIN s.n) IN IF free = {} THEN "+halt+
			" ELSE LET id == CHOOSE g \\in free : TRUE IN {[s EXCEPT !.n = (id :> GoStart"+strconv.Itoa(t.sp.index)+"("+strings.Join(args, ", ")+")) @@ @]}")
	}
	if len(cases) == 0 {
		return "GoTimerRestart(s, t) == {s}\n"
	}
	return "GoTimerRestart(s, t) == CASE " + strings.Join(cases, "\n  [] ") + "\n"
}

// timerGiven says why a call outside the package may not be given e, which
// holds a *time.Timer, at any depth, in a package that calls
// time.AfterFunc: the call may stop or reset a timer AfterFunc made,
// which the check would not see. "" otherwise.
func (l *lowerer) timerGiven(e ast.Expr) string {
	if !l.pkg.afterFunc() || !l.holdsTimer(l.info.TypeOf(e), map[types.Type]bool{}) {
		return ""
	}
	return "which may hold a timer time.AfterFunc made, whose Stop or Reset the call may run, and the check does not follow"
}

// holdsTimer reports a type that is or holds a *time.Timer. A type of a
// library outside the module is looked into only through its exported
// fields: what it holds unexported, as a pool's own timers, the package
// cannot have put there.
func (l *lowerer) holdsTimer(t types.Type, seen map[types.Type]bool) bool {
	if t == nil || seen[t] {
		return false
	}
	seen[t] = true
	if path, name := pointerName(t); path == "time" && name == "Timer" {
		return true
	}
	var field func(*types.Var) bool
	if named, ok := types.Unalias(t).(*types.Named); ok && named.Obj().Pkg() != nil && !l.inModule(named.Obj().Pkg().Path()) {
		field = (*types.Var).Exported
	}
	return anyComponent(t.Underlying(), field, func(part types.Type) bool {
		return l.holdsTimer(part, seen)
	})
}
