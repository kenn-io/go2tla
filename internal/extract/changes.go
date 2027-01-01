package extract

import (
	"go/ast"
	"go/types"
	"maps"
	"slices"
	"strconv"
	"strings"

	"go.kenn.io/go2tla/internal/effects"
)

// What a call may do with a value an interface holds depends on the type of
// the value, which only the model knows. The operators here say, for each type
// the program puts in an interface, what the call may change through it. A
// context leads to the values it carries, and an error to those it wraps, at
// any depth.

// changeRun is an interface given to a call outside the package.
type changeRun struct {
	name, callee, remedy string
	// fn is the function called, whose name another package may use too.
	fn *types.Func
	// sum and operand are nil for a method of an interface, whose effect
	// depends on the type that holds the method.
	sum     *effects.Summary
	operand int
	method  *types.Func
	index   int
	// printed is set where the model writes the text of a value itself. Only
	// the methods of a library count there.
	printed bool
}

// guardChanges ends the check where the call may change what an interface it
// is given holds or leads to.
func (l *lowerer) guardChanges(call *ast.CallExpr, fn *types.Func) {
	for i, e := range call.Args {
		if !l.judges(fn, e) {
			continue
		}
		held, expanded := argumentType(call, i, l.info.TypeOf(e))
		if !types.IsInterface(held) {
			continue
		}
		if isContext(held) && !l.pkg.carries() {
			continue
		}
		run := changeRun{callee: l.calleeName(fn), fn: fn.Origin(), index: i}
		run.sum, run.operand = l.summaryOf(call, fn, i)
		receiver := `""`
		if run.sum == nil {
			if effects.Promised(fn) || l.heldBox == "" {
				continue
			}
			run.method, receiver = fn, boxedType(l.heldBox)
		} else if !touchesHeld(run.sum, run.operand) && !runsMethods(run.sum, run.operand) {
			continue
		}
		run.name = l.changeOperatorOf(call, run)
		value, at := l.readOnce(e), "at "+l.position(call.Pos()).String()+", "+types.ExprString(e)
		says := func(x string) string { return run.name + "(s.h, " + receiver + ", " + x + ")" }
		if !expanded {
			l.check(says(value)+` # ""`, "GoHalt(s, "+quote(at+" holds ")+" \\o "+says(value)+")")
			continue
		}
		given := "LET given == " + elementsOf(value) + " IN "
		l.check("("+given+"\\E k \\in DOMAIN given : "+says("given[k]")+` # "")`,
			"("+given+"LET first == CHOOSE k \\in DOMAIN given : "+says("given[k]")+` # "" /\ \A j \in 1..(k - 1) : `+says("given[j]")+` = ""`+
				" IN GoHalt(s, "+quote(at+"[")+" \\o ToString(first - 1) \\o "+quote("] holds ")+" \\o "+says("given[first]")+"))")
	}
}

// changeOperatorOf names the operator of a run. Every call of one function shares
// its operator, but for a generic one, which writes what its type arguments say.
func (l *lowerer) changeOperatorOf(call *ast.CallExpr, run changeRun) string {
	if i := slices.IndexFunc(l.changeRuns, func(r changeRun) bool { return r.fn == run.fn && r.operand == run.operand }); i >= 0 && !generic(run.fn) {
		return l.changeRuns[i].name
	}
	run.name = "GoChanges" + strconv.Itoa(len(l.changeRuns)+1)
	run.remedy = l.advice(call, run.fn)
	run.remedy = strings.ToUpper(run.remedy[:1]) + run.remedy[1:]
	l.changeRuns = append(l.changeRuns, run)
	return run.name
}

// guardPrinted does what guardChanges does for the argument at index i that
// fmt.Errorf or fmt.Sprintf prints. It reports false where it refused the call.
func (l *lowerer) guardPrinted(call *ast.CallExpr, i int) bool {
	fn, arg := l.functionOf(call.Fun), call.Args[i]
	if !l.judges(fn, arg) {
		return true
	}
	t := l.info.TypeOf(arg)
	run := changeRun{callee: l.calleeName(fn), fn: fn, index: i, printed: true}
	run.sum, run.operand = l.summaryOf(call, fn, i)
	if !types.IsInterface(t) {
		mem := l.memory(arg, false)
		l.memoryUse().narrow(&mem)
		if why := l.runChange(t, mem, run.sum, run.operand, run.callee, true, true); why != "" {
			l.refuse(call.Pos(), "%s is given %s, a %s, %s: %s", run.callee, types.ExprString(arg), types.TypeString(t, l.qualify), why, l.advice(call, fn))
			return false
		}
		return true
	}
	says := l.changeOperatorOf(call, run) + `(s.h, "", ` + l.readOnce(arg) + ")"
	l.check(says+` # ""`, "GoHalt(s, "+quote("at "+l.position(arg.Pos()).String()+", "+types.ExprString(arg)+" holds ")+" \\o "+says+")")
	return true
}

// touchesHeld reports a call that may change what the operand leads to.
func touchesHeld(s *effects.Summary, o int) bool {
	_, unknown := s.Unknown(o)
	_, passed := s.Passed(o)
	return unknown || passed || len(s.Writes(o)) > 0
}

// runsMethods reports a call that runs a method of what the operand leads to.
func runsMethods(s *effects.Summary, o int) bool {
	itself, inside := s.Runs(o)
	return len(itself) > 0 || len(inside) > 0
}

// carriesValues reports a package that puts a value in a context. In any other
// a context leads to nothing the scenario holds.
func (pkg Package) carriesValues() bool {
	for _, obj := range pkg.Info.Uses {
		if fn, ok := obj.(*types.Func); ok && fn.Name() == "WithValue" && packagePath(fn.Pkg()) == "context" {
			return true
		}
	}
	return false
}

// judgeChanges writes the operators guardChanges named.
func (l *lowerer) judgeChanges() {
	for _, run := range l.changeRuns {
		if run.method == nil {
			l.p.runs = append(l.p.runs, l.changeOperator(run.name+"Held", run, run.sum, run.operand), run.name+"(h, r, x) == "+run.name+"Held(h, x)")
			continue
		}
		// The method that runs is the one of the type that holds it. A type of
		// the package runs its own, which the model reads.
		var ops []string
		var cases strings.Builder
		for i, box := range l.p.boxes {
			fn := l.methodElsewhere(box, run.method)
			if fn == nil {
				continue
			}
			sum, o := l.summaryOf(nil, fn, run.index)
			name := run.name + "By" + strconv.Itoa(i+1)
			ops = append(ops, l.changeOperator(name, run, sum, o))
			cases.WriteString("IF r = " + quote(box.name) + " THEN " + name + "(h, x) ELSE ")
		}
		ops = append(ops, l.changeOperator(run.name+"Unknown", run, effects.Lost(run.method), run.operand))
		l.p.runs = append(l.p.runs, append(ops, run.name+"(h, r, x) == "+cases.String()+run.name+"Unknown(h, x)")...)
	}
}

// methodElsewhere gives the method of a type the program puts in an interface
// that a call of m runs, where another package declares it.
func (l *lowerer) methodElsewhere(box *boxType, m *types.Func) *types.Func {
	iface, _ := m.Signature().Recv().Type().Underlying().(*types.Interface)
	if box.library || iface == nil || !types.Implements(box.typ, iface) {
		return nil
	}
	obj, _, _ := types.LookupFieldOrMethod(box.typ, true, m.Pkg(), m.Name())
	fn, _ := obj.(*types.Func)
	if fn == nil || fn.Pkg() == nil || fn.Pkg() == l.home.Pkg || types.IsInterface(fn.Signature().Recv().Type()) {
		return nil
	}
	return fn
}

func (l *lowerer) changeOperator(name string, run changeRun, s *effects.Summary, o int) string {
	var says []string
	for _, box := range l.p.boxes {
		if box.library {
			continue
		}
		if why := l.boxChange(box, run, s, o); why != "" {
			says = append(says, "GoTypeOf(x) = "+quote(box.name)+" -> "+quote("a value of type "+types.TypeString(box.typ, l.qualify)+", "+why+". "+run.remedy))
		}
	}
	if !run.printed && (touchesHeld(s, o) || runsMethods(s, o)) {
		says = append(says, keptTest+"(x) -> "+quote("a value another package of the module made, which may keep a pointer it was given, and "+run.callee+" may change what that points to. Give the function that made it a stub. "+run.remedy))
	}
	if len(says) == 0 {
		return name + `(h, x) == ""`
	}
	// The values an object leads to, and what to call it.
	inner := func(seq, item, what string) string {
		return "LET bad == {i \\in DOMAIN " + seq + " : " + name + "(h, " + item + `) # ""} IN IF bad = {} THEN "" ELSE ` + quote(what) + " \\o " + name + "(h, " + strings.ReplaceAll(item, "[i]", "[CHOOSE i \\in bad : \\A j \\in bad : i <= j]") + ")"
	}
	for _, box := range l.p.boxes {
		switch box.name {
		case backgroundContext, todoContext, valueContext, cancelContext, timerContext, outsideContext:
			says = append(says, "GoTypeOf(x) = "+quote(box.name)+" -> ("+inner("GoValueOf(x)", "GoValueOf(x)[i].value", "a context that carries ")+")")
		case wrapSite:
			says = append(says, "GoTypeOf(x) = "+quote(wrapSite)+" -> (LET w == "+name+`(h, h[GoValueOf(x)].w) IN IF w = "" THEN "" ELSE `+quote("an error that wraps ")+" \\o w)")
		case joinSite, wrapsSite:
			says = append(says, "GoTypeOf(x) = "+quote(box.name)+" -> ("+inner("h[GoValueOf(x)].es", "h[GoValueOf(x)].es[i]", "an error that wraps ")+")")
		}
	}
	return "RECURSIVE " + name + "(_, _)\n" + name + "(h, x) == CASE " + strings.Join(append(says, `OTHER -> ""`), " [] ")
}

// boxChange says what the call may do through a value of a type an interface
// holds, or "".
func (l *lowerer) boxChange(box *boxType, run changeRun, s *effects.Summary, o int) string {
	mem := l.behind(box.typ)
	l.memoryUse().narrow(&mem)
	// A context or a wrapping error may hold the box.
	maps.Copy(mem.Beyond, mem.Cells)
	if why := memoryChange(mem, s, o, run.callee, false); why != "" {
		return why
	}
	if mem.Hidden && touchesHeld(s, o) {
		if why := memoryChange(l.boxedMemory(), s, o, run.callee, false); why != "" {
			return "which holds an interface, " + why
		}
	}
	return l.runChange(box.typ, mem, s, o, run.callee, true, run.printed)
}

// memoryChange says what a call may do with memory an operand leads to.
func memoryChange(mem effects.Memory, s *effects.Summary, o int, name string, callback bool) string {
	if _, w, ok := effects.Touches(s.Writes(o), mem.Cells); ok {
		return "which " + name + " may write: " + w.String()
	}
	if w, ok := s.Loses(o, mem, !callback); ok {
		return "which " + name + " may change: " + w.String()
	}
	return ""
}
