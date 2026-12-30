package effects

import (
	"go/types"

	"golang.org/x/tools/go/ssa"
)

// The error of a function in the table comes from its own package, or from a
// method or a function of an operand that it ran. The two differ in what they can
// do later. An error of the caller's own may lead to what the method was called
// on, and its Error may change that. One of the package may not:
//
//   - encoding/json/v2/errors.go, jsontext/errors.go and v2_encode.go,
//     v2_decode.go and v2_scanner.go of encoding/json: each type has Error, and
//     some have Unwrap, and both only read. They hold numbers, texts, a
//     reflect.Type, and an error of strconv, io, errors, fmt or these packages.
//   - What they keep of the value is a copy of a number or a text, but for a
//     cycle (visitPointer in v2/arshal_default.go), which UnsupportedValueError
//     gives back. Only a type that leads to itself can hold one.
//
// So the error depends on whether the operands can have such a method, which the
// types at the call say. An interface may hold any type, so it counts as one that
// has the method.

// plainContents keys what an error of the package holds of the value. Whatever
// other code stores in the error goes by another key, and then its methods are no
// longer known (see isPlain).
const plainContents = "the value encoded"

// failure gives what the error result i of a listed function may be.
func (f *flow) failure(in ssa.Instruction, i int, s *Summary, values []ssa.Value, given func(part) set) set {
	plain := f.site(callObject{in, i})
	f.plain.add(plain)
	out := setOf(plain)
	var from, holds set
	for p, runs := range inOrder(s.runs) {
		for run := range runs {
			fails, loops := f.mayFail(run, p, values, given)
			if loops {
				holds.merge(given(surface(p / 2)))
				holds.merge(given(deeper(p / 2)))
			}
			if !fails {
				continue
			}
			from.add(surface(p / 2))
			from.add(deeper(p / 2))
			for h, parts := range s.handed {
				if h.on == p && h.method == run.Method {
					from.merge(parts)
				}
			}
		}
	}
	f.hold(plain, holds)
	if from.len() == 0 {
		return out
	}
	// It may be a new object of any type that leads to the operand, or an error
	// the operand holds, or one of a package variable.
	var code set
	for p := range from.all {
		code.merge(given(p))
	}
	code.merge(f.anywhere())
	made := setOf(f.site(foreignError{in, i}))
	f.put(made, code, nil, noReason)
	out.merge(made)
	out.merge(code)
	return out
}

// hold lets the plain error r lead to what an encoder keeps of the value.
func (f *flow) hold(r int, s set) {
	e := f.contents[r][plainContents]
	if e == nil {
		e = &stored{}
		f.contents[r][plainContents] = e
	}
	if e.s.merge(s) {
		f.version++
	}
}

// foreignError keys the object that stands for an error the code of an operand made.
type foreignError struct {
	in     ssa.Instruction
	result int
}

// isPlain reports a region that stands for an error of a listed package, whose
// methods change nothing.
func (f *flow) isPlain(r int) bool {
	return f.plain.has(r) && !f.changed.has(r) && len(f.contents[r]) == 1
}

// change records a write to a plain error. What it stores may be an error of any
// type, also one with no pointer in it, which put does not see.
func (f *flow) change(r int) {
	if f.changed.add(r) {
		f.version++
	}
}

// noError lists the methods the table names that give no error.
var noError = map[string]bool{"Format": true, "GoString": true, "Error": true, "String": true, "IsZero": true}

// mayFail reports whether a method or function that runs on a part can give an
// error of the caller's own, and whether the value there can lead to itself.
func (f *flow) mayFail(run Run, p part, values []ssa.Value, given func(part) set) (fails, loops bool) {
	switch o := p / 2; {
	case noError[run.Method]:
		return false, false
	case run.Method == "":
		// The functions an option holds. Most options hold a number or a text.
		return given(p).len() > 0, false
	case run.settled:
		on := given(surface(o))
		for r := range on.all {
			fails = fails || !f.calm.has(r) || f.stirred.has(r)
		}
		return fails || on.len() == 0, false
	case o >= len(values):
		return true, false
	default:
		types := f.dynamic(values[o])
		if !types.known() {
			return true, false
		}
		for _, t := range types {
			if !run.Nested {
				fails = fails || !inMemory(t)
				continue
			}
			found, again := f.a.finds(t, run)
			fails, loops = fails || found, loops || again
		}
		return fails, loops
	}
}

// wrapsMemory reports a call that makes an object over a reader or a writer
// that gives no error of the caller's own, with no option that may hold a function.
func (f *flow) wrapsMemory(s *Summary, values []ssa.Value, given func(part) set) bool {
	for o := range values {
		if len(s.runs[surface(o)]) == 0 && given(deeper(o)).len() > 0 {
			return false
		}
	}
	for p := range s.runs {
		if p/2 >= len(values) {
			return false
		}
		types := f.dynamic(values[p/2])
		if !types.known() {
			return false
		}
		for _, t := range types {
			if !inMemory(t) {
				return false
			}
		}
	}
	return true
}

// encodesItself reports a value that an encoder writes with no method of the
// caller's own, so it runs none.
func (f *flow) encodesItself(v ssa.Value, run Run) bool {
	if run.Interface != "(encoding)."+run.Method {
		return false
	}
	types := f.dynamic(v)
	for _, t := range types {
		if t == nil {
			return false
		}
		if found, _ := f.a.finds(t, run); found {
			return false
		}
	}
	return types.known()
}

// inMemory reports a reader or a writer of the standard library that holds
// what it reads or writes. bytes/reader.go, strings/reader.go, bytes/buffer.go and
// strings/builder.go: Read gives io.EOF, and Write gives nil.
func inMemory(t types.Type) bool {
	switch typeString(t) {
	case "*bytes.Reader", "*bytes.Buffer", "*strings.Reader", "*strings.Builder":
		return true
	}
	return false
}

// encodedByJSON reports a type of the standard library with a method that encodes
// it, or a pointer to one, whose errors are of the kind above too. v2/arshal_time.go encodes a
// time.Time itself. The methods of a jsontext.Value, which json.RawMessage is,
// are in jsontext/value.go.
func encodedByJSON(t types.Type) bool {
	if p, ok := t.Underlying().(*types.Pointer); ok {
		t = p.Elem()
	}
	switch typeString(t) {
	case "time.Time", "encoding/json/jsontext.Value":
		return true
	}
	return false
}

type finding struct{ found, loops bool }

// finds reports whether a value of type t, or one it holds or leads to, may have
// the method an encoder looks for, and whether the type leads to itself.
func (a *Analysis) finds(t types.Type, run Run) (found, loops bool) {
	key := run.Method + " " + typeKey(t)
	if known, ok := a.found[key]; ok {
		return known.found, known.loops
	}
	// open holds the types on the way to the one at hand, and done the others.
	open, done := map[string]bool{}, map[string]bool{}
	var walk func(t types.Type)
	walk = func(t types.Type) {
		name := typeKey(t)
		if found || done[name] || encodedByJSON(t) {
			return
		}
		if open[name] {
			loops = true
			return
		}
		open[name] = true
		defer func() { delete(open, name); done[name] = true }()
		if types.IsInterface(t) {
			found = true
			return
		}
		if _, _, has := a.methodOf(t, run); has {
			found = true
			return
		}
		switch u := t.Underlying().(type) {
		case *types.Pointer:
			walk(u.Elem())
		case *types.Slice:
			walk(u.Elem())
		case *types.Array:
			walk(u.Elem())
		case *types.Map:
			walk(u.Key())
			walk(u.Elem())
		case *types.Struct:
			for field := range u.Fields() {
				// v2/fields.go leaves out a field that is not exported, but for
				// what an embedded struct promotes.
				if field.Exported() || field.Embedded() {
					walk(field.Type())
				}
			}
		}
	}
	walk(t)
	if a.found == nil {
		a.found = map[string]finding{}
	}
	a.found[key] = finding{found, loops}
	return found, loops
}
