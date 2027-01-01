package extract

import (
	"cmp"
	"go/ast"
	"go/types"
	"slices"
	"strconv"
	"strings"

	"go.kenn.io/go2tla/internal/process"
)

// An interface holds the name of a type, as Go prints it with %T. Two packages of
// one name may each have a type of one name, as uuid.UUID, and so may two
// functions, and Go prints both alike. One of the two then has a longer name in
// the model, as "uuid.UUID (github.com/google/uuid.UUID)". Go prints no type an
// interface may hold here with a ) at its end, so no plain name is that of another
// type, and what stands between the parentheses is another for each type.
//
// The names are decided before the instructions that use them are kept: a
// scenario is read again where the reader meets a second type that prints as one
// it has named (see typeNames).
type typeTag struct {
	// tag is the name in the model, printed what Go prints with %T, and identity
	// what no other type has.
	tag, printed, identity string
}

func (t typeTag) key() typeKey { return typeKey{t.printed, t.identity} }

// A typeKey is a type whatever its name in the model is.
type typeKey struct{ printed, identity string }

// The types of the library that the model makes values of itself, and two that
// stand for any type of another package. Their names never change, so a type of
// the program that prints as one of them has the longer name.
var (
	errorTag   = modelTag(errorSite)
	wrapTag    = modelTag(wrapSite)
	joinTag    = modelTag(joinSite)
	contextTag = modelTag("context.backgroundCtx")
	errnoTag   = modelTag("syscall.Errno")

	outsideErrorTag = modelTag(outsideError)
	outsideValueTag = modelTag(outsideValue)

	modelTypes = []typeTag{errorTag, wrapTag, joinTag, contextTag, errnoTag}
)

func modelTag(name string) typeTag { return typeTag{name, name, name} }

// sentinelTypes are the types of the library's sentinel errors that are not
// made with errors.New, as Go prints them.
var sentinelTypes = map[string]string{
	"context.DeadlineExceeded": "context.deadlineExceededError",
	"net.ErrClosed":            "poll.errNetClosing",
}

// sentinelTag is the tag of one error of the library, as io.EOF. The model does
// not look inside it, so it is named for the variable. var is a keyword of Go, and
// no type starts with it.
func sentinelTag(name string) typeTag {
	id := globalSite + " " + name
	return typeTag{id, cmp.Or(sentinelTypes[name], errorTag.printed), id}
}

// typeNames decides the names of the types in an interface. Each reading of a
// scenario adds to it what it meets, and one that adds to types that print alike
// is not the last, so the names of the last reading all come from the same sets.
type typeNames struct {
	// met has the types the code names, and boxed those it puts in an interface,
	// by what Go prints and then by identity.
	met, boxed map[string]map[string]bool
}

// add puts a type in one of the sets, and reports whether a name may change.
func (n *typeNames) add(to *map[string]map[string]bool, t typeKey) bool {
	if *to == nil {
		*to = map[string]map[string]bool{}
	}
	if (*to)[t.printed] == nil {
		(*to)[t.printed] = map[string]bool{}
	}
	added := !(*to)[t.printed][t.identity]
	(*to)[t.printed][t.identity] = true
	return added && len(n.met[t.printed]) > 1
}

// of names a type. The plain name goes to the one that no other prints as. It
// also goes to the one that alone is in an interface: no state then holds the
// others, which are only asked about, as in a type switch.
func (n *typeNames) of(t typeKey) typeTag {
	tag := typeTag{t.printed, t.printed, t.identity}
	if slices.Contains(modelTypes, tag) {
		return tag
	}
	taken := slices.ContainsFunc(modelTypes, func(m typeTag) bool { return m.printed == t.printed })
	alike := func(identity string) bool {
		return identity != t.identity && (!n.boxed[t.printed][t.identity] || n.boxed[t.printed][identity])
	}
	for identity := range n.met[t.printed] {
		taken = taken || alike(identity)
	}
	if taken {
		tag.tag += " (" + t.identity + ")"
	}
	return tag
}

// tagType names a type spelled can write, and reports false for any other and
// for one that is not one type (see typeIdentity).
func (l *lowerer) tagType(t types.Type) (typeTag, bool) {
	printed, ok := spelled(t)
	if !ok {
		return typeTag{}, false
	}
	identity, ok := l.typeIdentity(t)
	if !ok {
		return typeTag{}, false
	}
	key := typeKey{printed, identity}
	if l.p.types == nil {
		l.p.types = &typeNames{}
	}
	l.retryDispatch = l.p.types.add(&l.p.types.met, key) || l.retryDispatch
	return l.p.types.of(key), true
}

// nameOf gives the name a type has in the model in this reading of the scenario.
func (l *lowerer) nameOf(t typeKey) string { return l.p.types.of(t).tag }

// typeIdentity writes a type spelled can write so that no other type has the
// same text: with import paths, and with the function that declares it, if one
// does. It reports false for a type that a generic function declares, of which Go
// has one for each instance, where the reader has one for all.
func (l *lowerer) typeIdentity(t types.Type) (string, bool) {
	switch u := types.Unalias(t).(type) {
	case *types.Named:
		obj := u.Obj()
		name := obj.Pkg().Path() + "." + obj.Name()
		if obj.Pkg().Scope().Lookup(obj.Name()) == obj {
			return name, true
		}
		in, ok := l.declaredIn(obj)
		return name + " in " + in, ok
	case *types.Pointer:
		elem, ok := l.typeIdentity(u.Elem())
		return "*" + elem, ok
	case *types.Slice:
		elem, ok := l.typeIdentity(u.Elem())
		return "[]" + elem, ok
	case *types.Map:
		key, ok := l.typeIdentity(u.Key())
		elem, other := l.typeIdentity(u.Elem())
		return "map[" + key + "]" + elem, ok && other
	case *types.Struct:
		var fields []string
		for i := range u.NumFields() {
			f := u.Field(i)
			name := f.Name()
			if !f.Exported() {
				// Go tells two such fields of two packages apart.
				name = f.Pkg().Path() + "." + name
			}
			if f.Embedded() {
				name = "embedded " + name
			}
			of, ok := l.typeIdentity(f.Type())
			if !ok {
				return "", false
			}
			if tag := u.Tag(i); tag != "" {
				of += " " + strconv.Quote(tag)
			}
			fields = append(fields, name+" "+of)
		}
		return "struct { " + strings.Join(fields, "; ") + " }", true
	}
	return spelled(t)
}

// declaredIn names the declaration of a package that a type a function declares
// is in, and says which of its name it is there, in the order of the source. It
// reports false where that is a generic function, or is not found.
func (l *lowerer) declaredIn(obj types.Object) (string, bool) {
	files, info := l.home.Files, l.home.Info
	if obj.Pkg() != l.home.Pkg {
		src := l.pkg.Source[obj.Pkg()]
		if src == nil {
			return "", false
		}
		files, info = src.Syntax, src.TypesInfo
	}
	seen := map[string]int{}
	for _, file := range files {
		for _, decl := range file.Decls {
			name := declName(decl)
			// A package may have several functions init, and several
			// declarations of _.
			seen[name]++
			if obj.Pos() < decl.Pos() || obj.Pos() >= decl.End() {
				continue
			}
			if fn, ok := decl.(*ast.FuncDecl); ok {
				if f, _ := info.Defs[fn.Name].(*types.Func); f == nil || generic(f) {
					return "", false
				}
			}
			nth := 0
			for node := range ast.Preorder(decl) {
				spec, ok := node.(*ast.TypeSpec)
				if !ok || spec.Name.Name != obj.Name() {
					continue
				}
				nth++
				if info.Defs[spec.Name] == obj {
					if seen[name] > 1 {
						name += " #" + strconv.Itoa(seen[name])
					}
					if nth > 1 {
						name += ", type " + strconv.Itoa(nth)
					}
					return name, true
				}
			}
		}
	}
	return "", false
}

// declName names a declaration of a package by what it declares.
func declName(decl ast.Decl) string {
	switch d := decl.(type) {
	case *ast.FuncDecl:
		if recv := process.Receiver(d); recv != "" {
			return "func " + recv + "." + d.Name.Name
		}
		return "func " + d.Name.Name
	case *ast.GenDecl:
		names := d.Tok.String()
		for _, spec := range d.Specs {
			if v, ok := spec.(*ast.ValueSpec); ok {
				for _, name := range v.Names {
					names += " " + name.Name
				}
			}
		}
		return names
	}
	return ""
}

// refuseAlike refuses a contract where a state may hold a type by its longer
// name. The contract asks for the name Go prints, and would not find it.
func (l *lowerer) refuseAlike() {
	for _, b := range l.p.boxes {
		if l.contract && !b.library && b.tag != b.printed {
			l.refuse(b.pos, "a value of type %s is put in an interface here, and the model has another type that prints as %s, which a contract cannot tell apart: state the rules in Go, in Rules", b.identity, b.printed)
		}
	}
}

// printedType writes the operator that gives the type in an interface as Go
// prints it with %T.
func (p *Program) printedType() string {
	name := "GoTypeOf(x)"
	var cases []string
	for _, b := range p.boxes {
		if b.tag != b.printed {
			cases = append(cases, name+" = "+quote(b.tag)+" -> "+quote(b.printed))
		}
	}
	if len(cases) > 0 {
		name = "CASE " + strings.Join(cases, " [] ") + " [] OTHER -> " + name
	}
	return "\\* The type an interface holds, as Go prints it with %T.\nGoPrinted(x) == " + name + "\n"
}

// TypeName gives the type a state names in an interface for people: as Go prints
// it, or with its import path where that may be taken for another.
func (p *Program) TypeName(tag string) string {
	for _, b := range p.boxes {
		if b.tag == tag && b.tag != b.printed {
			if b.library {
				return b.printed
			}
			return b.identity
		}
	}
	return tag
}
