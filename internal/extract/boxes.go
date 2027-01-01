package extract

import (
	"fmt"
	"go/token"
	"go/types"
	"slices"
	"strconv"
	"strings"
)

// An interface value is a pair of the type it holds and its value, as in
// <<"*fault", "fault@x.go:3#A.1">>. The type is named as Go prints it with
// %T. A nil interface holds no type.
//
// The checker orders the states of a step, and stops where it has to order a
// text against a number. It orders two tuples by their lengths, and then
// place by place up to the first that differs. So a place that may hold
// values of several kinds holds a tuple with a label first, which differs
// wherever the kinds do, and the checker never reaches the values. A record
// would not do: the checker orders its fields as it first met their names in
// the module. The label of an interface is its type, that of a function
// value its name (see funcvalues.go), that of a call's frame its function
// (see locals.go), and that of what wakes a caller its case (see
// channels.go). An object needs none, since the place in the source and the
// type that name it fix the kind of what it holds (see allocation.go). A
// number or a text the check does not know has no label (see unknown).
//
// Go compares two interface values by their types, and then by their
// values in the way of that type. A type Go cannot compare stops the
// program. Which type an interface holds is known only as the program
// runs, so ==, errors.Is and context lookups use GoBoxCompare to select
// the comparison for that type.

// boxValue builds an interface from its Go type name and the TLA+
// expression for the value it holds.
func boxValue(name, value string) string {
	return "<<" + quote(name) + ", " + value + ">>"
}

// boxedType and boxedValue read the two parts of an interface value.
func boxedType(box string) string  { return "GoTag(" + box + ")" }
func boxedValue(box string) string { return "GoValueOf(" + box + ")" }

// boxTag reads the type of an interface for the model itself, which also asks for
// one it does not know.
const boxTag = "\\* The name the model has for the type an interface holds.\nGoTag(x) == x[1]\n"

// boxParts gives a contract the parts of an interface. Where the program may hold
// a context whose type the check does not know, asking for that type ends the
// check: a rule that says it is not some type would hold for no reason.
func (p *Program) boxParts() string {
	of := "x[1]"
	if len(p.UnknownContexts()) > 0 {
		of = "IF x[1] = " + quote(outsideContext) + " THEN Assert(FALSE, " + quote(UnknownType) + ") ELSE x[1]"
	}
	return "\\* The type an interface holds, as Go prints it with %T, and its value.\nGoTypeOf(x) == " + of + "\nGoValueOf(x) == x[2]\n"
}

// UnknownType is what the checker says where a contract asks for such a type.
const UnknownType = "GoTypeOf: a context whose type the check does not know"

// UnknownContexts gives the places in the code that may get such a context.
func (p *Program) UnknownContexts() []string {
	// No text of the program holds this: its quotes are escaped.
	made := strings.TrimSuffix(boxValue(outsideContext, ""), ">>")
	var places []string
	for _, r := range p.routines {
		for _, in := range r.instrs {
			if at := in.pos.String(); strings.Contains(in.body, made) && !slices.Contains(places, at) {
				places = append(places, at)
			}
		}
	}
	return places
}

// nilBox is the nil interface.
var nilBox = boxValue("", `""`)

// boxType is a type the program puts in an interface.
type boxType struct {
	// name is the type as Go prints it with %T. typ is the type itself:
	// two types Go holds identical are one, whatever their spelling.
	name string
	typ  types.Type
	comparison
	// shares is set where a value of the type can reach what the scenario
	// shares, so a method of another package called on it is no guess.
	shares bool
	// library is set for a type the library makes that boxKind keeps,
	// which stands for a type of another package by its name and holds no
	// Go type: no type the program boxes is it.
	library bool
	// For errors.Is, the direct error field returned by a value receiver.
	unwrap string
}

// boxKind lets two values of a type the library makes be compared in an
// interface: they are equal where they are one object.
func (l *lowerer) boxKind(name string) {
	if !slices.ContainsFunc(l.p.boxes, func(b *boxType) bool { return b.name == name }) {
		l.p.boxes = append(l.p.boxes, &boxType{
			name: name, typ: types.NewPointer(types.NewStruct(nil, nil)), library: true,
			comparison: comparison{eq: "(x = y)", bad: `""`, blind: "FALSE"},
		})
	}
}

// isInterface reports an interface type.
func isInterface(t types.Type) bool {
	return t != nil && types.IsInterface(t)
}

// box puts value, of the type from, in an interface of the type to. A
// value that already is an interface, or that goes to a place that is
// not one, is given as it is.
func (l *lowerer) box(pos token.Pos, value string, from, to types.Type) string {
	if !isInterface(to) || from == nil || isInterface(from) {
		return value
	}
	from = types.Default(from)
	if k, _ := l.kindOf(from); k == callable {
		l.refuse(pos, "a scenario check does not put a function value in an interface")
		return nilBox
	}
	what := "a value put in an interface"
	if !l.held(pos, from, what) || l.copies(pos, from, what) {
		return nilBox
	}
	name, ok := l.boxName(pos, from, what)
	if !ok {
		return nilBox
	}
	return boxValue(name, value)
}

// boxName gives the name of a type the program puts in an interface, and
// keeps how two values of it compare. Two types that are one type to Go
// share it, as an alias and the type it names do.
func (l *lowerer) boxName(pos token.Pos, t types.Type, what string) (string, bool) {
	name, ok := spelled(t)
	if !ok {
		l.refuse(pos, "%s is a %s, and a scenario check puts in an interface only named types, basic types, the empty interface, structs with no name of those, and pointers, slices and maps of those: give the type a name", what, types.TypeString(t, l.qualify))
		return "", false
	}
	// A struct with no name that embeds a type of the package promotes its
	// methods, and a call on the interface would run them; dispatch runs
	// only the methods of named types.
	if unnamedStruct(t) != nil {
		// The methods of what is boxed: a struct value promotes no method
		// with a pointer receiver.
		for sel := range types.NewMethodSet(t).Methods() {
			if fn := sel.Obj(); fn.Pkg() == l.home.Pkg {
				l.refuse(pos, "%s is a %s, a struct with no name that promotes %s, a method of the package, which a call on the interface would run: give the type a name", what, types.TypeString(t, l.qualify), fn.Name())
				return "", false
			}
		}
	}
	for _, b := range l.p.boxes {
		// A library placeholder holds no Go type, so none is identical to
		// it, though one may print as it does.
		if !b.library && types.Identical(b.typ, t) {
			return b.name, true
		}
		// Two types Go tells apart, as structs with no name whose fields
		// are unexported in two packages, may print the same.
		if b.name == name {
			l.refuse(pos, "%s is a %s, which prints as another type the program puts in an interface does, so a scenario check cannot tell them apart", what, types.TypeString(t, l.qualify))
			return "", false
		}
	}
	// A struct the model holds in part would go in without the fields it
	// does not hold, and what compares values in an interface, as ==,
	// errors.Is, a key of a map or of a context, would compare it by the
	// rest.
	if why := l.lacks(t); why != "" {
		l.refuse(pos, "%s is a %s, which a scenario check holds in part and does not put in an interface, where == or errors.Is or a key of a map or a context would compare it: %s", what, types.TypeString(t, l.qualify), why)
		return "", false
	}
	b := &boxType{name: name, typ: t, unwrap: l.unwrapField(t), shares: l.reaches(t, nil) != "", comparison: l.compareValues(t, "x", "y")}
	l.p.boxes = append(l.p.boxes, b)
	l.mayHold(name, t)
	l.boxesTime(name, t)
	if have, seen := l.receivers.tags[name]; seen && have == nil {
		l.retryDispatch = true
	}
	l.receivers.tags[name] = t
	return name, true
}

// spelled writes a type as Go's runtime prints it, which is what %T
// shows: a defined type by its package's name, byte as uint8. It writes
// named types, basic types, the empty interface, structs with no name,
// and pointers, slices and maps of those, as Go's %T prints them, and
// reports false for any other.
func spelled(t types.Type) (string, bool) {
	switch u := types.Unalias(t).(type) {
	case *types.Named:
		if u.TypeArgs().Len() > 0 || u.Obj().Pkg() == nil {
			return "", false
		}
		return u.Obj().Pkg().Name() + "." + u.Obj().Name(), true
	case *types.Basic:
		switch u.Kind() {
		case types.UnsafePointer:
			return "", false
		case types.Byte:
			return "uint8", true
		case types.Rune:
			return "int32", true
		}
		return u.Name(), true
	case *types.Pointer:
		elem, ok := spelled(u.Elem())
		return "*" + elem, ok
	case *types.Interface:
		// any, as in map[string]any, which Go names interface {}.
		return "interface {}", u.Empty()
	case *types.Slice:
		elem, ok := spelled(u.Elem())
		return "[]" + elem, ok
	case *types.Map:
		key, ok := spelled(u.Key())
		elem, other := spelled(u.Elem())
		return "map[" + key + "]" + elem, ok && other
	case *types.Struct:
		// A struct with no name is its fields, as %T prints them:
		// struct { ID int "json:\"id\""; main.inner }.
		if u.NumFields() == 0 {
			return "struct {}", true
		}
		var fields []string
		for i := range u.NumFields() {
			f := u.Field(i)
			field, ok := spelled(f.Type())
			if !ok {
				return "", false
			}
			if !f.Embedded() {
				field = f.Name() + " " + field
			}
			if tag := u.Tag(i); tag != "" {
				field += " " + strconv.Quote(tag)
			}
			fields = append(fields, field)
		}
		return "struct { " + strings.Join(fields, "; ") + " }", true
	}
	return "", false
}

// A comparison gives the TLA+ expressions for two values of one type.
type comparison struct {
	eq    string // whether the values are equal
	bad   string // Go's panic message, or "" if the comparison can run
	blind string // whether it reaches a value whose identity the check does not know
}

// comparisonAt reads the result of GoBoxCompare or a library lookup.
func comparisonAt(result string) comparison {
	return comparison{eq: result + ".eq", bad: result + ".bad", blind: result + ".blind"}
}

// checkComparison stops before the call or expression changes state, so a
// deferred recover can catch the panic even when the message depends on
// the type an interface holds at run time.
func (l *lowerer) checkComparison(pos token.Pos, c comparison, reason string) {
	l.halts(pos, c.blind, reason)
	l.stops(pos, "("+c.bad+`) # ""`, c.bad)
}

// compareValues reads each field once for all three parts of a comparison.
// Go compares fields in order. A later field can cause a panic or reach
// an unknown value only if all the fields before it were equal.
func (l *lowerer) compareValues(t types.Type, a, b string) comparison {
	k, _ := l.kindOf(t)
	switch k {
	case boxed:
		return comparisonAt("GoBoxCompare(" + a + ", " + b + ")")
	case record:
		return l.compareRecord(t.Underlying().(*types.Struct), a, b)
	}
	// The check holds no location, which Go compares too.
	if comparesTime(t) {
		return comparison{eq: "FALSE", bad: `""`, blind: "TRUE"}
	}
	if isFloat(t) {
		return comparison{eq: "(" + a + " = " + b + ")", bad: `""`, blind: unknownFloat(a, b)}
	}
	if k == integer && l.wides() {
		blind := "FALSE"
		if l.receivers.unknowns {
			blind = "(GoLost(" + a + `) \/ GoLost(` + b + "))"
		}
		return comparison{eq: "GoIntSame(" + a + ", " + b + ")", bad: `""`, blind: blind}
	}
	if array := l.heldArray(t); array != nil && l.wides() {
		// Each element is compared by itself: some may be past 32 bits.
		c := l.compareValues(array.Elem(), "("+a+")[i]", "("+b+")[i]")
		each := " i \\in DOMAIN (" + a + ") : "
		if c.blind != "FALSE" {
			c.blind = "(\\E" + each + c.blind + ")"
		}
		return comparison{eq: "(\\A" + each + c.eq + ")", bad: `""`, blind: c.blind}
	}
	if unknown := l.unknownIn(t, a); unknown != "" {
		return comparison{eq: "(" + a + " = " + b + ")", bad: `""`, blind: "(" + unknown + ` \/ ` + l.unknownIn(t, b) + ")"}
	}
	if k == pointer && l.handle(t) {
		// A handle whose identity the check does not know may be any
		// other, unless one side is nil.
		shared := l.sharedHandle(t)
		blind := "((" + a + " = " + shared + ` /\ ` + b + ` # "") \/ (` + b + " = " + shared + ` /\ ` + a + ` # ""))`
		return comparison{eq: "(" + a + " = " + b + ")", bad: `""`, blind: blind}
	}
	return comparison{eq: "(" + a + " = " + b + ")", bad: `""`, blind: "FALSE"}
}

func (l *lowerer) compareRecord(st *types.Struct, a, b string) comparison {
	fields := make([]comparison, 0, st.NumFields())
	stops, lastBlind := false, -1
	for field := range st.Fields() {
		if field.Name() == "_" {
			continue
		}
		name := "[" + quote(field.Name()) + "]"
		f := l.compareValues(field.Type(), "("+a+")"+name, "("+b+")"+name)
		stops = stops || f.bad != `""`
		if f.blind != "FALSE" {
			lastBlind = len(fields)
		}
		fields = append(fields, f)
	}
	// Write the tests in field order, without repeatedly copying
	// the remainder of the comparison into every earlier field.
	eq := []string{"(TRUE"}
	var bad, blind []string
	depth := 0
	for i, f := range fields {
		eq = append(eq, ` /\ `, f.eq)
		if stops {
			bad = append(bad, "(IF ")
			if f.bad != `""` {
				bad = append(bad, f.bad, ` # "" THEN `, f.bad, " ELSE IF ")
			}
			bad = append(bad, f.eq, " THEN ")
		}
		if f.blind != "FALSE" {
			blind = append(blind, "(", f.blind, ` \/ `)
			depth++
		}
		if i < lastBlind {
			blind = append(blind, "(", f.eq, ` /\ `)
			depth++
		}
	}
	bad = append(bad, `""`)
	if stops {
		bad = append(bad, strings.Repeat(` ELSE "")`, len(fields)))
	}
	return comparison{
		eq:    strings.Join(append(eq, ")"), ""),
		bad:   strings.Join(bad, ""),
		blind: strings.Join(append(blind, "FALSE", strings.Repeat(")", depth)), ""),
	}
}

// comparesTime reports whether comparing two values can reach a time.Time.
func comparesTime(t types.Type) bool { return compares(t, isTime) }

// comparesLength reports whether comparing two values can reach a time or a
// duration, or an interface, which may hold one. The model gives one it makes
// up no length, so it would equal none the code compares it with.
func comparesLength(t types.Type) bool {
	return compares(t, func(t types.Type) bool { return computedType(t) || isInterface(t) })
}

// compares reports whether comparing two values of the type t reaches one of a
// type found accepts.
func compares(t types.Type, found func(types.Type) bool) bool {
	return anyPart(t, func(part types.Type) (bool, bool) {
		if found(part) {
			return true, true
		}
		switch part.Underlying().(type) {
		case *types.Array, *types.Struct:
			return false, false
		}
		// Go compares pointers by address.
		return false, true
	})
}

// anyPart asks about the type t and each part of its values: an element, a key,
// a field, or what a pointer points to, all the way down. ask says whether it
// found what it looks for, and whether it is done with the type and need not go
// into it. A blank field is no part the code can read.
func anyPart(t types.Type, ask func(types.Type) (found, done bool)) bool {
	seen := map[types.Type]bool{}
	var visit func(types.Type) bool
	visit = func(t types.Type) bool {
		if seen[t] {
			return false
		}
		seen[t] = true
		if found, done := ask(t); done {
			return found
		}
		return anyComponent(t.Underlying(), func(field *types.Var) bool { return field.Name() != "_" }, visit)
	}
	return visit(t)
}

// holdsInterface reports a type that is an interface, or a struct with one
// in its fields, at any depth.
func (l *lowerer) holdsInterface(t types.Type) bool {
	switch k, _ := l.kindOf(t); k {
	case boxed:
		return true
	case record:
		for field := range t.Underlying().(*types.Struct).Fields() {
			if l.holdsInterface(field.Type()) {
				return true
			}
		}
	}
	return false
}

// comparisons writes one comparison per dynamic type. The same comparison
// gives the result, the panic message and whether an identity was unknown.
func (p *Program) comparisons() string {
	var b strings.Builder
	b.WriteString(`\* Compare the values of two interfaces only where their types agree.
RECURSIVE GoBoxCompare(_, _)
`)
	var cases []string
	for i, t := range p.boxes {
		name := "GoCompare" + strconv.Itoa(i+1)
		fmt.Fprintf(&b, "%s(x, y) == [eq |-> %s, bad |-> %s, blind |-> %s]\n", name, t.eq, t.bad, t.blind)
		cases = append(cases, "GoTag(a) = "+quote(t.name)+" -> "+name+"(GoValueOf(a), GoValueOf(b))")
	}
	// A value the outside policy made up has no known identity, and neither has
	// a context: the model holds what it carries, and not which one it is. Each can still be compared
	// with nil.
	fmt.Fprintf(&b, `GoDifferent == [eq |-> FALSE, bad |-> "", blind |-> FALSE]
GoBoxCompare(a, b) ==
  IF GoTag(a) = "" \/ GoTag(b) = "" THEN [eq |-> GoTag(a) = GoTag(b), bad |-> "", blind |-> FALSE]
  ELSE IF GoTag(a) \in {%[1]s, %[2]s} \cup %[3]s \/ GoTag(b) \in {%[1]s, %[2]s} \cup %[3]s THEN [eq |-> FALSE, bad |-> "", blind |-> TRUE]
  ELSE IF GoTag(a) # GoTag(b) THEN GoDifferent
  ELSE IF GoTag(a) \in GoUncomparable THEN [eq |-> FALSE, bad |-> "panic: runtime error: comparing uncomparable type " \o GoTag(a), blind |-> FALSE]
`, quote(outsideError), quote(outsideValue), contextTypes)
	if len(cases) == 0 {
		b.WriteString("  ELSE GoDifferent\n")
	} else {
		fmt.Fprintf(&b, "  ELSE CASE %s [] OTHER -> GoDifferent\n", strings.Join(cases, " [] "))
	}
	return b.String()
}

// unnamedStruct gives the struct type with no name that t is, or that t
// points to, or nil.
func unnamedStruct(t types.Type) types.Type {
	if p, ok := types.Unalias(t).(*types.Pointer); ok {
		t = p.Elem()
	}
	t = types.Unalias(t)
	if _, ok := t.(*types.Struct); ok {
		return t
	}
	return nil
}
