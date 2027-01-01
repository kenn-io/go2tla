package extract

import (
	"go/ast"
	"go/types"
	"slices"
	"strconv"
	"strings"

	"go.kenn.io/go2tla/internal/process"
)

// A function of another package of the module may give back an interface
// that keeps what it was given, as Wrap(&s.n) any may hold a struct with
// the pointer in it. The policy makes the value up, so the model knows
// neither its type nor what it keeps, and a library that then calls its
// String may write where the scenario looks. The value therefore says
// whether it may keep something: its v is keptValue where it may.
//
// The function's body decides, read as the write test reads it: a result
// keeps an operand where it carries a part of it (see body.carries).

// keptValue is what an interface the policy makes up holds where the value
// may keep something the call was given.
const keptValue = "{kept}"

// keptTest is the operator that tells such a value.
const keptTest = "GoKept"

// givesTest is the operator that says whether the scenario gives a library
// an interface at all, or recovers one (see judgeRecovered): where it does neither,
// no code the model does not see runs a method of one.
const givesTest = "GoGives"

// madeUpBox gives an interface the policy makes up, of the type kind names.
func (l *lowerer) madeUpBox(kind typeTag) string {
	l.boxKind(kind)
	switch l.keeping {
	case "", "FALSE":
		return boxValue(kind, `""`)
	case "TRUE":
		return boxValue(kind, quote(keptValue))
	}
	return boxValue(kind, "(IF "+l.keeping+" THEN "+quote(keptValue)+` ELSE "")`)
}

// keeper is a method a call runs on a value of another package an
// interface holds: the operator name lists the types whose method gives
// back, in the result at index, a part of what it is called on or given.
type keeper struct {
	name   string
	method *types.Func
	index  int
	// given lists the arguments that reach what the scenario shares.
	given []int
}

// keptResults gives, for each result of a call of fn the policy stands in for,
// the condition under which it may keep something of what the call is made
// on or given. box is the interface the method is called on, or "".
func (l *lowerer) keptResults(call *ast.CallExpr, fn *types.Func, receiver ast.Expr, box string) []string {
	results := l.calledSig(call, fn).Results()
	conds := make([]string, results.Len())
	if fn.Pkg() == nil || box == "" && !l.inModule(fn.Pkg().Path()) {
		return conds
	}
	for i := range results.Len() {
		v := results.At(i)
		if isContext(v.Type()) || !canKeep(v.Type()) {
			continue
		}
		var kept []string
		if box != "" {
			k := keeper{name: "GoKeeps" + strconv.Itoa(len(l.keepers)+1), method: fn, index: i}
			for n, arg := range call.Args {
				if l.mayKeep(arg) != "FALSE" {
					k.given = append(k.given, n)
				}
			}
			l.keepers = append(l.keepers, k)
			kept = append(kept, boxedType(box)+" \\in "+k.name)
			if !isError(v.Type()) {
				kept = append(kept, keptTest+"("+box+")")
			}
		} else {
			if receiver != nil && l.carriesOut(fn, -1, i) {
				_, pointer := receiverOf(fn.Signature().Recv())
				if pointer || !valueOnly(l.info.TypeOf(receiver)) {
					kept = append(kept, "TRUE")
				}
			}
			for n, arg := range call.Args {
				if cond := l.mayKeep(arg); cond != "FALSE" && l.carriesOut(fn, n, i) {
					kept = append(kept, cond)
				}
			}
		}
		if slices.Contains(kept, "TRUE") {
			kept = []string{"TRUE"}
		}
		conds[i] = strings.Join(kept, " \\/ ")
		if left := l.leavesOut(v.Type(), "what it gives back"); conds[i] != "" && left != "" && !l.discards(call, i) {
			callee := l.calleeName(fn)
			l.halts(call.Pos(), givesTest+" /\\ ("+conds[i]+")", callee+" may keep a pointer it was given in "+left+", which the check does not make up, and a library may run a method that writes through it. Give "+callee+" a stub,")
		}
	}
	return conds
}

// A result may keep the operand in an interface or closure. Errors
// count here when held by value, even though anyReference excludes them.
func canKeep(t types.Type) bool {
	return anyReference(t, func(ref types.Type) bool { return ref == nil }) || holdsError(t, nil)
}

// leavesOut names a part of a result of type t that may hold an interface
// and that the policy's values leave out (see anyValues), or "". What holds
// the interface is then nowhere the model can say it keeps something.
func (l *lowerer) leavesOut(t types.Type, name string) string {
	if !canKeep(t) {
		return ""
	}
	switch u := t.Underlying().(type) {
	case *types.Map:
		return "an entry of " + name
	case *types.Slice:
		if _, ok := l.sliceElement(t); !ok {
			return "an element of " + name
		}
		return l.leavesOut(u.Elem(), "an element of "+name)
	case *types.Pointer:
		if l.freshPointer(t) {
			return l.leavesOut(u.Elem(), name)
		}
	case *types.Struct:
		for field := range u.Fields() {
			if !field.Exported() && !field.Embedded() {
				continue
			}
			in := "the " + field.Name() + " of " + name
			if k, _ := l.kindOf(field.Type()); k == unheld {
				continue
			} else if k == record {
				if left := l.leavesOut(field.Type(), in); left != "" {
					return left
				}
			} else if canKeep(field.Type()) && l.anyValues(field.Type()) == nil {
				return in
			}
		}
	}
	return ""
}

// mayKeep gives the condition under which an operand reaches what the
// scenario shares, so that a value that keeps it does too. What an
// interface holds is known as the model runs. A pointer to a struct of the
// module whose fields no other package sees may hold anything it was made
// from.
func (l *lowerer) mayKeep(e ast.Expr) string {
	tv := l.info.value(e)
	if tv.IsNil() || tv.Value != nil || tv.Type == nil || isContext(tv.Type) || valueOnly(tv.Type) {
		return "FALSE"
	}
	if types.IsInterface(tv.Type) && !makes(l, e) {
		value := l.expr(e)
		return boxedType(value) + " \\in GoReaches \\/ " + keptTest + "(" + value + ")"
	}
	if l.reaches(tv.Type, nil) != "" || l.moduleHandle(tv.Type) {
		return "TRUE"
	}
	return "FALSE"
}

// moduleHandle reports a pointer to a struct another package of the module
// declares, which the model does not look into.
func (l *lowerer) moduleHandle(t types.Type) bool {
	if !l.handle(t) {
		return false
	}
	named := types.Unalias(types.Unalias(t).(*types.Pointer).Elem()).(*types.Named)
	return l.inModule(named.Obj().Pkg().Path())
}

// carriesOut reports a function of the module whose result at index may
// hold a part of its parameter at operand (-1 for its receiver). A body the
// check cannot read may.
func (l *lowerer) carriesOut(fn *types.Func, operand, index int) bool {
	b, _ := l.bodyOf(fn.Origin())
	if b == nil {
		return true
	}
	// Extra variadic arguments all reach the last parameter.
	if n := fn.Signature().Params().Len(); operand >= n {
		operand = n - 1
	}
	id, _ := paramAt(b.decl, operand)
	if id == nil || id.Name == "_" {
		return false
	}
	root, _ := b.info.def(id).(*types.Var)
	if root == nil {
		return true
	}
	held := b.rootsFrom(root, 1)
	carried := false
	// A result with a name is what a bare return gives, and what a deferred
	// function may change.
	for n, name := range process.NamedFields(b.decl.Type.Results) {
		if v, ok := b.info.def(name).(*types.Var); ok && n == index {
			carried = held[v].ok
		}
	}
	ast.Inspect(b.decl.Body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.ReturnStmt:
			var from reach
			switch {
			case index < len(x.Results) && (len(x.Results) > 1 || b.decl.Type.Results.NumFields() == 1):
				from = b.carries(x.Results[index], held)
			case len(x.Results) == 1:
				from = b.carriesAt(x.Results[0], index, held)
			}
			if from.ok {
				carried = true
			}
		}
		return !carried
	})
	return carried
}

// judgeKeepers writes the operators keptResults named, and the types whose
// values reach what the scenario shares.
func (l *lowerer) judgeKeepers() {
	var reaches []string
	for _, box := range l.p.boxes {
		if !box.library && (box.shares || l.moduleHandle(box.typ)) {
			reaches = append(reaches, quote(box.tag))
		}
	}
	l.p.runs = append(l.p.runs,
		keptTest+"(x) == GoTypeOf(x) \\in {"+quote(outsideValueTag.tag)+", "+quote(outsideErrorTag.tag)+"} /\\ GoValueOf(x) = "+quote(keptValue),
		"GoReaches == {"+strings.Join(reaches, ", ")+"}",
		givesTest+" == "+strings.ToUpper(strconv.FormatBool(len(l.runs) > 0 || l.recovers)))
	for _, k := range l.keepers {
		var names []string
		for _, box := range l.p.boxes {
			if box.library {
				continue
			}
			obj, _, _ := types.LookupFieldOrMethod(box.typ, true, k.method.Pkg(), k.method.Name())
			method, ok := obj.(*types.Func)
			if !ok || method.Pkg() == nil || !l.inModule(method.Pkg().Path()) || k.index >= method.Signature().Results().Len() {
				continue
			}
			if !valueOnly(box.typ) && l.carriesOut(method, -1, k.index) || slices.ContainsFunc(k.given, func(n int) bool { return l.carriesOut(method, n, k.index) }) {
				names = append(names, quote(box.tag))
			}
		}
		l.p.runs = append(l.p.runs, k.name+" == {"+strings.Join(names, ", ")+"}")
	}
}
