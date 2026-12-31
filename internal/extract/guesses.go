package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"maps"
	"slices"
	"strings"
)

// The outside call policy gives an integer it makes up one of three values
// (see anyValues), and a text one of two. Times and durations are exact, so
// the two must not meet. A lifetime of -1, 0 or 1 seconds never reaches a
// deadline an hour away, and the seconds since 1970 are always past an expiry
// of -1, 0 or 1. A made-up number looks like any other in the model, and goes
// wherever the code takes it: through an alias, a key of a map, a stub or a
// deferred call. So the check does not follow it. Once the policy makes up
// anything a number or a text can come from, no conversion between the two
// is known, in either direction. A time or a duration made from an integer
// that is not a constant compares either way (see guessed), and a number or a
// text taken from a time or a duration is unknown (see takenFrom).

// makesNumbers records that the policy gives the code a value of the type t
// at the call. Each place that gives one says so, and what only asks whether
// a type can be made up does not. What the call is given must be known where it
// gives a number or a text of it back, since nothing would say that it was not.
func (l *lowerer) makesNumbers(call *ast.CallExpr, t types.Type) {
	if l.ownMethod {
		return
	}
	// An interface anywhere in the value has methods of its own, which are the
	// library's (see mayRunLibrary).
	hides := false
	anyPart(t, func(part types.Type) (bool, bool) {
		if isError(part) {
			l.madeError()
		} else if isInterface(part) {
			l.madeValue()
		} else if m, ok := part.Underlying().(*types.Map); ok {
			l.madeMapOf(m)
		}
		hides = hides || isInterface(part)
		return false, l.handle(part)
	})
	gives := l.givesNumbers(t)
	if (gives || hides) && !isInterface(t) {
		// An error or an interface given back is no reading of what the call
		// was given, as those of a database call.
		l.knownArguments(call)
	}
	if !gives {
		return
	}
	l.madeBy(l.supplierName(call))
}

// supplierName names the function whose results the policy makes up at a call.
func (l *lowerer) supplierName(call *ast.CallExpr) string {
	if l.supplier != nil {
		return l.calleeName(l.supplier)
	} else if fn := l.functionOf(call.Fun); fn != nil {
		return l.calleeName(fn)
	}
	return types.ExprString(call.Fun)
}

// givesNumbers reports a type the code may get a made-up number or text from
// without a call of a method. It cannot where every part of its values is a
// boolean, a time or a duration, whose length the check does not know then, or
// one whose methods are judged where they are called: an error, another
// interface, or a pointer to an object of another package it cannot look into.
// Any other part counts, and so does a context, in which Go may find a number
// (see contextMethod).
func (l *lowerer) givesNumbers(t types.Type) bool {
	return anyPart(t, func(part types.Type) (bool, bool) {
		if k, _ := l.kindOf(part); k == boolean || k == duration || isTime(part) || isInterface(part) && !isContext(part) || l.handle(part) {
			return false, true
		}
		switch part.Underlying().(type) {
		case *types.Struct, *types.Pointer, *types.Array:
			return false, false
		}
		return true, true
	})
}

// knownArguments ends the check where a call the policy stands in for gets a
// value the check does not know, itself or in what it can reach.
func (l *lowerer) knownArguments(call *ast.CallExpr) {
	if !l.unknowns() && !l.elapses() {
		return
	}
	given := slices.Clone(call.Args)
	if fun, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr); ok && l.selection(fun) != nil && l.temps[fun] == "" {
		given = append(given, fun.X)
	}
	for _, e := range given {
		l.knownArgument(e)
	}
}

func (l *lowerer) knownArgument(e ast.Expr) {
	e = ast.Unparen(e)
	tv := l.info.value(e)
	if tv.Value != nil || tv.IsNil() || tv.Type == nil || tv.IsType() {
		return
	}
	switch x := e.(type) {
	case *ast.UnaryExpr:
		if x.Op == token.AND {
			// What the call finds behind &x is x.
			l.knownArgument(x.X)
			return
		}
	case *ast.CompositeLit:
		// It was made ahead of the call, and is read here by its parts.
		for _, element := range x.Elts {
			if pair, ok := element.(*ast.KeyValueExpr); ok {
				element = pair.Value
			}
			l.knownArgument(element)
		}
		return
	case *ast.CallExpr:
		if _, called := l.results[x]; !called && makes(l, x) {
			// A conversion, or make, append and the like, of what it is given.
			for _, arg := range x.Args {
				l.knownArgument(arg)
			}
			return
		}
	default:
		if makes(l, x) {
			// To read it again would make it again.
			l.halts(e.Pos(), "TRUE", "a call of another package gets a part of what is made in its argument, which the check does not follow: make it on a line of its own,")
			return
		}
	}
	k, _ := l.kindOf(tv.Type)
	switch k {
	case callable, channel, unheld, mutex, waitGroup, atomicKind:
		return
	case record:
		if l.fieldIssue(tv.Type, forCopy) != "" {
			return
		}
		l.knownInside(e, tv.Type)
		return
	case pointer, mapping, sequence, boxed, opaque:
		if l.handle(tv.Type) || isContext(tv.Type) {
			return
		}
		if k == sequence {
			elem := tv.Type.Underlying().(*types.Slice).Elem()
			if ek, _ := l.kindOf(elem); ek == boolean || ek == integer || ek == duration || ek == text {
				l.knownElements(e.Pos(), elem, l.carry(e))
				return
			}
		}
		l.knownInside(e, tv.Type)
		return
	}
	l.knownSpans(e.Pos(), tv.Type, l.carry(e))
}

// knownInside ends the check where the value of e holds one the check does not
// know. Where it holds a reference, any object may be what it reaches: a field
// whose address the code keeps has an object of its own, which nothing in the
// struct names.
func (l *lowerer) knownInside(e ast.Expr, t types.Type) {
	value := l.carry(e)
	if l.refers(t) {
		value = "<<" + value + ", [o \\in DOMAIN s.h \\ {" + clockObject + "} |-> s.h[o]]>>"
	}
	l.haltsLength(e.Pos(), "GoHoldsUnknown("+value+")")
}

// refers reports a type whose values may lead to an object of the heap.
func (l *lowerer) refers(t types.Type) bool {
	switch k, _ := l.kindOf(t); k {
	case boolean, integer, duration, text:
		return false
	case opaque:
		array, ok := t.Underlying().(*types.Array)
		return ok && l.refers(array.Elem())
	case record:
		for field := range t.Underlying().(*types.Struct).Fields() {
			if l.refers(field.Type()) {
				return true
			}
		}
		return false
	}
	return !isTime(t) && !isFloat(t)
}

// madeBy records what made up a value a number can come from.
func (l *lowerer) madeBy(name string) {
	// A stub for the function of the package around the call is often the
	// easier one to write.
	if decl, ok := l.f.node.(*ast.FuncDecl); ok && l.f.parent != nil && decl.Name != nil {
		name += " in " + l.f.name
	}
	l.retryDispatch = l.retryDispatch || l.receivers.asked && len(l.receivers.makers) == 0
	l.receivers.makers[name] = true
}

// mayRunLibrary reports a call of the interface method fn that may run one of
// another package, whose results the policy makes up: where an interface of the
// scenario may hold a value whose method fn is not one the check reads, or one
// the policy made up. Where it learns of one later, the scenario is read again.
func (l *lowerer) mayRunLibrary(iface *types.Interface, fn *types.Func) bool {
	asked := interfaceMethod{iface, fn.Name()}
	for _, t := range l.receivers.boxed {
		if l.runsLibrary(t, asked) {
			return true
		}
	}
	l.receivers.ownOnly = append(l.receivers.ownOnly, asked)
	return false
}

// runsLibrary reports a type, nil for a value that may have any method, whose
// method of the interface asked for has no body the check reads.
func (l *lowerer) runsLibrary(t types.Type, asked interfaceMethod) bool {
	if t == nil {
		return true
	}
	if !types.Implements(t, asked.iface) {
		return false
	}
	sel := methodSelection(t, l.home.Pkg, asked.name)
	if sel == nil {
		return true
	}
	fn, ok := sel.Obj().(*types.Func)
	return !ok || fn.Pkg() != l.home.Pkg || !l.home.hasBody(fn)
}

// madeMapOf records a type of map a library may give, itself or in a field. The
// policy makes up one entry of such a map, or none.
func (l *lowerer) madeMapOf(m *types.Map) {
	if !compares(m.Elem(), computedType) || holdsMap(l.receivers.madeMaps, m) {
		return
	}
	l.receivers.madeMaps = append(l.receivers.madeMaps, m)
	l.retryDispatch = l.retryDispatch || holdsMap(l.receivers.missed, m)
}

func holdsMap(all []*types.Map, m *types.Map) bool {
	return slices.ContainsFunc(all, func(have *types.Map) bool { return types.Identical(have, m) })
}

// knownEntry ends the check where m[k] misses in a map of a type a library gave
// the scenario. The library's map may hold the key, and the zero time or
// duration a miss gives would be exact.
func (l *lowerer) knownEntry(pos token.Pos, t *types.Map, m, k string) {
	if !compares(t.Elem(), computedType) {
		return
	}
	if !holdsMap(l.receivers.madeMaps, t) {
		l.receivers.missed = append(l.receivers.missed, t)
		return
	}
	l.halts(pos, "~"+l.mapHolds(t, m, k), "this reads a time or a duration under a key a map does not hold, and a call of another package gives such a map, whose other keys the check does not know: read it as v, ok := m[k], or give the call a stub,")
}

// knownPlace does so for x op= y, which reads the entry p names too.
func (l *lowerer) knownPlace(pos token.Pos, p place) {
	if p.mapOf != "" {
		l.knownEntry(pos, types.NewMap(p.keyType, p.typ), p.mapOf, p.key)
	}
}

// madeError and madeValue record that an interface may hold an error, or a
// value, the policy made up. The value may have any method.
func (l *lowerer) madeError() { l.mayHold(outsideError, types.Universe.Lookup("error").Type()) }
func (l *lowerer) madeValue() { l.mayHold(outsideValue, nil) }

// mayHold records that an interface of the scenario may hold a value of the
// type t, by its name in the model.
func (l *lowerer) mayHold(name string, t types.Type) {
	if _, seen := l.receivers.boxed[name]; seen {
		return
	}
	l.receivers.boxed[name] = t
	l.retryDispatch = l.retryDispatch || slices.ContainsFunc(l.receivers.ownOnly, func(asked interfaceMethod) bool {
		return l.runsLibrary(t, asked)
	})
}

// numbersMadeUp reports a scenario in which any number may be made up. Where
// it learns so after it was asked, the scenario is read again.
func (l *lowerer) numbersMadeUp() bool {
	l.receivers.asked = true
	return len(l.receivers.makers) > 0
}

// Two operators hold what a check that stops says of the calls that made values
// up. Every one is known once the whole scenario is read, and the messages in
// the model refer to them by these names: lengthReason says what a use that needs
// a duration's length depends on, and readReason follows a number or a text the
// check does not know.
const (
	lengthReason = "GoLengthReason"
	readReason   = "GoReadReason"
)

// haltsLength ends the check where cond holds, for a use that needs the length
// of a duration.
func (l *lowerer) haltsLength(pos token.Pos, cond string) {
	l.check(cond, "GoHalt(s, "+lengthReason+" \\o "+quote(" at "+l.position(pos).String())+")")
}

func (p *Program) unknownLength() string {
	const clock = "how much time passes between two readings of the clock, or on a duration another package gives, which the check does not know: give time.Now a stub that returns a time of your own, as time.Unix(1000, 0), or the call that gives the duration one,"
	if !p.numberGaps {
		return "this depends on " + clock
	}
	return "this depends on a duration made from a number the check may have made up, since it makes up what a call outside the package gives (" + p.madeUpBy() + "): add a stub for each of those calls, or for the function it is in, to the scenario's Stubs. Or it depends on " + clock
}

// guessed reports an integer expression that may hold a number the outside
// call policy made up.
func (l *lowerer) guessed(e ast.Expr) bool {
	// A followed library body keeps to values the check computes.
	if l.info.value(e).Value != nil || l.info.base != l.home.Info {
		return false
	}
	madeUp := l.numbersMadeUp()
	l.p.numberGaps = l.p.numberGaps || madeUp
	return madeUp
}

// takenFrom gives the number or the text value, which the code takes from a
// time or a duration by the operation what, or an unknown one where it may
// meet one the policy made up.
func (l *lowerer) takenFrom(pos token.Pos, what, value string) string {
	if l.numbersMadeUp() {
		return l.unknown(pos, what)
	}
	return value
}

// madeUpBy names the calls that made values up, for a message.
func (p *Program) madeUpBy() string {
	return strings.Join(slices.Sorted(maps.Keys(p.makers)), ", ")
}

// UnknownRead ends the message of a check that stops at a number or a text it
// does not know, after what gave it.
func (p *Program) UnknownRead() string {
	const stubbed = "give time.Now a stub that returns a time of your own, as time.Unix(1000, 0), or give that call a stub"
	if len(p.makers) == 0 {
		return ", which the check does not know: " + stubbed
	}
	return ", which the check does not know beside numbers or texts it made up, since it makes up what a call outside the package gives (" + p.madeUpBy() + "): add a stub for each of those calls, or for the function it is in, to the scenario's Stubs. Where it depends on the machine's clock too, " + stubbed
}
