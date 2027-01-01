package extract

import (
	"go/ast"
	"go/types"
	"slices"
	"strings"
)

// The types of the errors the library makes, as an object's identity and
// a value in an interface name them.
const (
	errorSite = "*errors.errorString"
	wrapSite  = "*fmt.wrapError"
	wrapsSite = "*fmt.wrapErrors"
	joinSite  = "*errors.joinError"
)

// The interface tag and the heap record must agree whether an error
// comes from a package variable or a call at run time.
type errorObject struct {
	kind, fields string
}

// Each has its text s, and in k whether the check knows that text.
func plainError(text, known string) errorObject {
	return errorObject{errorSite, "[s |-> " + text + ", k |-> " + known + "]"}
}

func wrappedError(text, inner, known string) errorObject {
	return errorObject{wrapSite, "[s |-> " + text + ", w |-> " + inner + ", k |-> " + known + "]"}
}

// wrappingErrors are the types of an error that wraps several, as errors.Join
// makes one and fmt.Errorf with several %w.
var wrappingErrors = "{" + quote(joinSite) + ", " + quote(wrapsSite) + "}"

// madeErrors are the types of the errors the model looks into.
var madeErrors = "{" + quote(errorSite) + ", " + quote(wrapSite) + ", " + quote(joinSite) + ", " + quote(wrapsSite) + "}"

func severalErrors(kind, text, errs, known string) errorObject {
	return errorObject{kind, "[s |-> " + text + ", es |-> " + errs + ", k |-> " + known + "]"}
}

// makeError gives the call a fresh error. Where none holds, errors.Join
// returns nil without allocating an object.
func (l *lowerer) makeError(call *ast.CallExpr, e errorObject, none string) {
	key := l.local("error", types.Universe.Lookup("error").Type())
	l.makeObject(call.Pos(), key, allocation{
		kind: e.kind, object: e.fields, result: boxValue(e.kind, "new"),
		isNil: none, nilValue: nilBox,
	})
	l.boxKind(e.kind)
	l.setResults(call, key)
}

func (l *lowerer) errorsFunction(call *ast.CallExpr, name string) bool {
	errType := types.Universe.Lookup("error").Type()
	switch name {
	case "New":
		if len(l.guards) > 0 {
			l.refuse(call.Pos(), "errors.New makes an object on the right of && or ||, which a scenario check does not read yet: call it on a line of its own")
			return true
		}
		text := l.carried(call.Args[0], types.Typ[types.String])
		l.makeError(call, plainError(text, "TRUE"), "")
	case "Is":
		if len(call.Args) != 2 {
			return false
		}
		walk := "GoIs(s.h, " + l.value(call.Args[0], errType) + ", " + l.value(call.Args[1], errType) + ")"
		l.checkComparison(call.Pos(), comparisonAt(walk), "errors.Is compares values whose identity the check does not know,")
		l.halts(call.Pos(), walk+`.r = "own"`, "errors.Is meets an error with an Is or Unwrap method of its own, which the check does not run,")
		l.guessIf(call, types.Typ[types.Bool], walk+`.r = "outside"`, []string{"TRUE", "FALSE"}, "("+walk+`.r = "yes")`)
	case "Unwrap":
		if len(call.Args) != 1 {
			return false
		}
		e := l.value(call.Args[0], errType)
		l.halts(call.Pos(), boxedType(e)+" \\in GoOwnUnwrap", "errors.Unwrap meets an error with an Unwrap method of its own, which the check does not run,")
		l.boxKind(outsideError)
		l.guessIf(call, errType, boxedType(e)+" = "+quote(outsideError), []string{nilBox, outsideErrorBox}, "(IF "+boxedType(e)+" = "+quote(wrapSite)+" THEN s.h["+boxedValue(e)+"].w ELSE "+nilBox+")")
	case "As":
		return l.errorsAs(call)
	case "AsType":
		return l.errorsAsType(call)
	case "Join":
		return l.join(call)
	default:
		return false
	}
	return true
}

// guessIf gives a value of type t: one of choices where cond holds, as the
// outside call policy would, and value otherwise.
func (l *lowerer) guessIf(call *ast.CallExpr, t types.Type, cond string, choices []string, value string) {
	key := l.local("result", t)
	clauses := l.settled()
	next := l.next()
	state := func(v string) string {
		return "[s EXCEPT " + strings.Join(append(slices.Clone(clauses), write(key)+" = "+v, "!.pc = "+next), ", ") + "]"
	}
	var guessed []string
	for _, v := range choices {
		guessed = append(guessed, state(v))
	}
	l.emit(call.Pos(), "IF "+cond+" THEN {"+strings.Join(guessed, ", ")+"} ELSE {"+state(value)+"}")
	l.setResults(call, key)
}

// errorsAs reads errors.As(err, &target) where target is a variable of a
// named type: the first error along the chain that holds that type is put
// in it. A type of another package is read as errors.AsType reads it.
func (l *lowerer) errorsAs(call *ast.CallExpr) bool {
	if len(call.Args) != 2 {
		return false
	}
	address, ok := ast.Unparen(call.Args[1]).(*ast.UnaryExpr)
	if !ok || address.Op.String() != "&" {
		l.refuse(call.Pos(), "a scenario check reads errors.As with &x as its target")
		return true
	}
	target, ok := l.place(address.X)
	if !ok {
		return true
	}
	name, ok := spelled(target.typ)
	if !ok || types.IsInterface(target.typ) {
		l.refuse(call.Pos(), "a scenario check reads errors.As into a variable of a named type, and this is a %s", types.TypeString(target.typ, l.qualify))
		return true
	}
	e := l.value(call.Args[0], types.Universe.Lookup("error").Type())
	found := l.local("found", types.Universe.Lookup("error").Type())
	key := l.local("result", types.Typ[types.Bool])
	if !l.findError(call, "errors.As", target.typ, name, e, found) {
		return true
	}
	l.update(call.Pos(), append(target.storeIf(boxedType(read(found))+" # \"\"", boxedValue(read(found))), write(key)+" = ("+boxedType(read(found))+` # "")`, write(found)+" = "+nilBox)...)
	l.setResults(call, key)
	return true
}

// errorsAsType reads errors.AsType[T](err): the first error along the
// chain that holds a T, and whether there is one. Where the walk meets an
// error another package returned and T is a type of another package, that
// error may hold a T or not, a free choice as the outside call policy makes:
// a pointer to a struct is a new object made as the policy makes one.
func (l *lowerer) errorsAsType(call *ast.CallExpr) bool {
	if len(call.Args) != 1 {
		return false
	}
	t := l.resultType(call, 0)
	name, ok := spelled(t)
	if !ok || types.IsInterface(t) {
		l.refuse(call.Pos(), "a scenario check reads errors.AsType of a named type that is not an interface, and this is a %s", types.TypeString(t, l.qualify))
		return true
	}
	errType := types.Universe.Lookup("error").Type()
	e := l.value(call.Args[0], errType)
	found := l.local("found", errType)
	if !l.findError(call, "errors.AsType", t, name, e, found) {
		return true
	}
	value, has := l.local("result", t), l.local("result", types.Typ[types.Bool])
	l.update(call.Pos(), write(value)+" = IF "+boxedType(read(found))+` # "" THEN `+boxedValue(read(found))+" ELSE "+l.zero(t), write(has)+" = ("+boxedType(read(found))+` # "")`, write(found)+" = "+nilBox)
	l.setResults(call, value, has)
	return true
}

// findError puts the first match for errors.As or errors.AsType in found.
// Both calls follow the same chain and use the same policy for an error
// from another package.
func (l *lowerer) findError(call *ast.CallExpr, op string, t types.Type, name, e, found string) bool {
	walk := "GoAsWalk(s.h, " + e + ", " + quote(name) + ")"
	l.halts(call.Pos(), walk+`.r = "own"`, op+" meets an error with an As or Unwrap method of its own, which the check does not run,")
	if l.ownType(t) {
		l.halts(call.Pos(), walk+`.r = "outside"`, op+" meets an error a call outside the package returned, whose chain the check cannot follow,")
		l.update(call.Pos(), write(found)+" = "+walk+".e")
		return true
	}
	return l.outsideAs(call, t, name, walk, found)
}

// ownType reports a type the package declares, or a pointer to one.
func (l *lowerer) ownType(t types.Type) bool {
	if p, ok := types.Unalias(t).(*types.Pointer); ok {
		t = p.Elem()
	}
	named, ok := types.Unalias(t).(*types.Named)
	return ok && named.Obj().Pkg() == l.home.Pkg
}

// outsideAs puts in found the error the walk finds, and where it meets an
// error another package returned, nil or a made-up T. A T the policy
// cannot make up is refused. It reports false where it refused.
func (l *lowerer) outsideAs(call *ast.CallExpr, t types.Type, name, walk, found string) bool {
	clauses := l.settled()
	next := l.next()
	state := func(extra ...string) string {
		return "[s EXCEPT " + strings.Join(append(append(slices.Clone(clauses), extra...), "!.pc = "+next), ", ") + "]"
	}
	choices := []string{state(write(found) + " = " + nilBox)}
	l.makesNumbers(call, t)
	if l.freshPointer(t) {
		named := types.Unalias(t.Underlying().(*types.Pointer).Elem()).(*types.Named)
		full, _ := l.filled(named)
		pool := l.pool(call.Pos(), l.objectName(named), named)
		l.check(walk+`.r = "outside" /\ `+pool.full, pool.halt)
		choices = append(choices, "(LET new == "+pool.next+" IN "+state(pool.put(full, "@"), write(found)+" = "+boxValue(name, "new"))+")")
	} else if values := l.anyValues(t); values != nil {
		zero := l.zero(t)
		for _, v := range values {
			if v != zero {
				choices = append(choices, state(write(found)+" = "+boxValue(name, v)))
			}
		}
	} else {
		l.refuse(call.Pos(), "%s asks for a %s, which the check cannot make up where an error another package returned may hold one: it reads a type of another package it can make up, as a pointer to a struct", types.ExprString(call.Fun), types.TypeString(t, l.qualify))
		return false
	}
	l.emit(call.Pos(), "IF "+walk+`.r = "outside" THEN {`+strings.Join(choices, ", ")+"} ELSE {"+state(write(found)+" = "+walk+".e")+"}")
	return true
}

// storeIf gives the clauses that put value in the place where cond holds,
// and leave it otherwise.
func (p place) storeIf(cond, value string) []string {
	return p.store("IF " + cond + " THEN " + value + " ELSE " + p.read())
}

// join reads errors.Join: nil where every error is nil, and otherwise an
// error that wraps those that are not.
func (l *lowerer) join(call *ast.CallExpr) bool {
	errType := types.Universe.Lookup("error").Type()
	var errs string
	if call.Ellipsis.IsValid() {
		if len(call.Args) != 1 || l.sliceOf(call.Args[0]) == nil {
			return false
		}
		s := l.read(call.Args[0])
		errs = "SelectSeq(" + elementsOf(s) + ", LAMBDA x : GoTypeOf(x) # \"\")"
	} else {
		var each []string
		for _, arg := range call.Args {
			each = append(each, l.value(arg, errType))
		}
		errs = "SelectSeq(<<" + strings.Join(each, ", ") + ">>, LAMBDA x : GoTypeOf(x) # \"\")"
	}
	kept := l.temporary("joined", "<<>>")
	l.update(call.Pos(), write(kept)+" = "+errs)
	text := "GoJoinText(s.h, " + read(kept) + ")"
	known := "\\A i \\in DOMAIN " + read(kept) + " : GoKnown(s.h, " + read(kept) + "[i])"
	// Every error nil: Go gives nil and makes nothing.
	l.makeError(call, severalErrors(joinSite, text, read(kept), known), read(kept)+" = <<>>")
	l.update(call.Pos(), write(kept)+" = <<>>")
	return true
}

// errorf reads fmt.Errorf with a constant format: an error whose text is
// the format's, which wraps the errors %w names.
func (l *lowerer) errorf(call *ast.CallExpr) bool {
	text, wrapped, printed, ok := l.format(call, true)
	if !ok {
		return true
	}
	// The text is known where each error it prints has a text the model
	// keeps.
	known := []string{"TRUE"}
	known = append(known, printed...)
	knownText := strings.Join(known, " /\\ ")
	switch {
	case len(wrapped) == 0:
		// The text may depend on a printed error.
		l.makeError(call, plainError(text, knownText), "")
	case len(wrapped) == 1:
		l.makeError(call, wrappedError(text, wrapped[0], knownText), "")
	default:
		// Several %w: Go's error wraps each one that is not nil, as a join
		// does, and has the format's text. It is never nil.
		kept := l.temporary("joined", "<<>>")
		l.update(call.Pos(), write(kept)+" = SelectSeq(<<"+strings.Join(wrapped, ", ")+`>>, LAMBDA x : GoTypeOf(x) # "")`)
		l.makeError(call, severalErrors(wrapsSite, text, read(kept), knownText), "")
		l.update(call.Pos(), write(kept)+" = <<>>")
	}
	return true
}

// unwrapField recognizes only func (e T) Unwrap() error { return e.field }.
// A boxed value already holds the field. A pointer could be nil, a promoted
// field could involve a dereference and a custom Is may change the result.
func (l *lowerer) unwrapField(t types.Type) string {
	n, ok := types.Unalias(t).(*types.Named)
	if !ok || n.Obj().Pkg() != l.home.Pkg || n.TypeArgs().Len() != 0 {
		return ""
	}
	for method := range n.Methods() {
		if method.Name() != "Unwrap" {
			continue
		}
		sig := method.Signature()
		decl := l.home.decls[method]
		if decl == nil || decl.Body == nil || len(decl.Body.List) != 1 || !types.Identical(sig.Recv().Type(), t) || sig.Params().Len() != 0 || sig.Results().Len() != 1 || !isError(sig.Results().At(0).Type()) {
			return ""
		}
		ret, ok := decl.Body.List[0].(*ast.ReturnStmt)
		if !ok || len(ret.Results) != 1 {
			return ""
		}
		sel, ok := ast.Unparen(ret.Results[0]).(*ast.SelectorExpr)
		if !ok {
			return ""
		}
		recv, ok := ast.Unparen(sel.X).(*ast.Ident)
		field := l.home.Info.Selections[sel]
		if ok && l.info.use(recv) == sig.Recv() && field != nil && field.Kind() == types.FieldVal && len(field.Index()) == 1 && isError(field.Type()) {
			return sel.Sel.Name
		}
	}
	return ""
}
