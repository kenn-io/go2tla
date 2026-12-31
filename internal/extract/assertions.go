package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"strconv"
	"strings"
)

// A type assertion to an interface type, v, ok := x.(I), and a type switch
// case of one ask whether the type the interface holds has I's methods.
// The model holds that type's name, so each interface asked about gets an
// operator, GoImplN, true for the names of the types that implement it.
// Which types the program puts in an interface is known only once all of
// it is read, so the operators are written with the module.
//
// A name the check cannot answer for, as an error a call outside the
// package returned, ends the check with an *Unfinished where it is asked:
// GoAskN is true for it. That is so unless every value of its kind answers
// the same way, as every error is an error.

// libraryErrors reports which modeled errors implement iface. All have
// Error() string. Only the last two have Unwrap, with distinct results.
type libraryErrors struct{ plain, wrapped, joined bool }

func errorsImplementing(iface *types.Interface) libraryErrors {
	matches := libraryErrors{plain: true, wrapped: true, joined: true}
	for m := range iface.Methods() {
		sig := m.Signature()
		if sig.Params().Len() != 0 || sig.Results().Len() != 1 {
			return libraryErrors{}
		}
		result := sig.Results().At(0).Type()
		switch m.Name() {
		case "Error":
			if !types.Identical(result, types.Typ[types.String]) {
				return libraryErrors{}
			}
		case "Unwrap":
			list, _ := types.Unalias(result).(*types.Slice)
			matches = libraryErrors{wrapped: isError(result), joined: list != nil && isError(list.Elem())}
		default:
			return libraryErrors{}
		}
	}
	return matches
}

// implementer gives the condition that box, an interface value, holds a
// type that implements the interface type t. Where the check cannot know
// whether it does, the check ends there with the reason, which names what
// asks.
func (l *lowerer) implementer(pos token.Pos, box string, t types.Type, asks string) string {
	iface, _ := t.Underlying().(*types.Interface)
	k := -1
	for i, other := range l.p.asserted {
		if types.Identical(other, iface) {
			k = i
		}
	}
	if k < 0 {
		k = len(l.p.asserted)
		l.p.asserted = append(l.p.asserted, iface)
	}
	n := strconv.Itoa(k + 1)
	name := types.TypeString(t, l.qualify)
	l.halts(pos, "GoAsk"+n+"("+boxedType(box)+")", asks+" whether a value of another package has the methods of "+name+", and the check does not know its type: give the call that made it a stub,")
	// The model makes fmt.Errorf's error of one kind, where Go gives an
	// error with no Unwrap method for a format with no %w. The kind keeps
	// what it wraps, nil there, and also for a %w given nil, which Go's
	// Unwrap gives back. Where the two answer differently, a nil there
	// ends the check.
	if errors := errorsImplementing(iface); errors.wrapped && !errors.plain {
		l.halts(pos, boxedType(box)+" = "+quote(wrapTag.tag)+" /\\ s.h["+boxedValue(box)+"].w = "+nilBox, asks+" whether an error fmt.Errorf made with no %w, or with a nil one, has the methods of "+name+", and the check does not tell the two apart,")
	}
	return "GoImpl" + n + "(" + boxedType(box) + ")"
}

// assertedInterface reads v, ok := x.(I) for an interface type I: the
// value as it is where it holds a type that implements I, and nil and
// false where it holds another or none.
func (l *lowerer) assertedInterface(pos token.Pos, box string, t types.Type, want []types.Type) []string {
	holds := "(" + l.implementer(pos, box, t, "this type assertion asks") + ")"
	value := "(IF " + holds + " THEN " + box + " ELSE " + nilBox + ")"
	return []string{l.box(pos, value, t, want[0]), l.box(pos, holds, types.Typ[types.Bool], want[1])}
}

// implementations writes the operators of the interfaces asserted, as the
// comment at the top of this file says.
func (p *Program) implementations() string {
	var b strings.Builder
	b.WriteString("\\* For each interface a type assertion or a type switch asks about: the\n\\* types that implement it, and those the check cannot answer for.\n")
	errorType := types.Universe.Lookup("error").Type()
	for i, iface := range p.asserted {
		n := strconv.Itoa(i + 1)
		if iface.Empty() {
			// Every value but nil is an any.
			b.WriteString("GoImpl" + n + "(t) == t # \"\"\nGoAsk" + n + "(t) == FALSE\n")
			continue
		}
		known, yes := []string{quote("")}, []string{}
		add := func(of typeTag, implements bool) {
			known = append(known, quote(of.tag))
			if implements {
				yes = append(yes, quote(of.tag))
			}
		}
		for _, box := range p.boxes {
			if !box.library {
				add(box.typeTag, types.Implements(box.typ, iface))
			}
		}
		errors := errorsImplementing(iface)
		add(errorTag, errors.plain)
		add(wrapTag, errors.wrapped)
		add(joinTag, errors.joined)
		// Every error is an error.
		if types.Implements(errorType, iface) {
			add(outsideErrorTag, true)
		}
		b.WriteString("GoImpl" + n + "(t) == t \\in {" + strings.Join(yes, ", ") + "}\n")
		b.WriteString("GoAsk" + n + "(t) == t \\notin {" + strings.Join(known, ", ") + "}\n")
	}
	return b.String()
}

// libraryErrorMethod handles Error and single-error Unwrap. A joined
// error's Unwrap returns a slice the model does not construct.
func (l *lowerer) libraryErrorMethod(call *ast.CallExpr, fn *types.Func, iface *types.Interface, box string, outs []string, end int) {
	errors := errorsImplementing(iface)
	if !errors.wrapped && !errors.joined {
		return
	}
	pos := call.Pos()
	l.approximate(call)
	next := l.when(pos, boxedType(box)+" \\in {"+quote(errorTag.tag)+", "+quote(wrapTag.tag)+", "+quote(joinTag.tag)+"}")
	switch {
	case fn.Name() == "Error":
		l.halts(pos, boxedType(box)+" # "+quote(errorTag.tag)+" /\\ ~s.h["+boxedValue(box)+"].k", "the text of this error comes from an error whose Error the check does not run,")
		l.update(pos, write(outs[0])+" = s.h["+boxedValue(box)+"][\"s\"]")
		l.jump(pos, end)
	case fn.Name() == "Unwrap" && errors.wrapped:
		l.halts(pos, boxedType(box)+" # "+quote(wrapTag.tag), "Unwrap is called on an error of the library that has none,")
		l.update(pos, write(outs[0])+" = s.h["+boxedValue(box)+"].w")
		l.jump(pos, end)
	default:
		l.emit(pos, "GoHalt(s, "+quote(l.called(call, fn)+" is called on an error errors.New, fmt.Errorf or errors.Join made, which the check does not run, at "+l.position(pos).String())+")")
	}
	l.mark(next)
}
