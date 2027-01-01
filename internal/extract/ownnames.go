package extract

import (
	"cmp"
	"crypto/sha256"
	"encoding/base32"
	"go/ast"
	"go/token"
	"go/types"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.kenn.io/go2tla/internal/process"
)

// The model holds names it makes for itself in places where names and texts of
// the Go code stand too, and some of its names are built from the code's. So
// a name the model makes is what people read, followed by a hash of all that
// tells it apart, as in "*errors.errorString~4k2m0q7c". No Go name and no text
// that somebody wrote has that form with that hash, and two things that read
// alike have two names.
//
// The hash is of what the type checker knows a thing by: an import path and a
// name, and for what a function declares, the function and which of that name
// it is there. A file name, a line or a directory is no part of it, so code
// that moves keeps its names, and a model is the same text in every run and in
// every checkout.

// ownName gives the name of the thing that kind and identity tell apart, which
// people read as readable.
func ownName(readable, kind string, identity ...string) string {
	var all strings.Builder
	for _, part := range append([]string{kind}, identity...) {
		// Quoted, two lists of parts never join to one text.
		all.WriteString(strconv.Quote(part))
	}
	sum := sha256.Sum256([]byte(all.String()))
	return readable + "~" + shortHash.EncodeToString(sum[:5])
}

// Five bytes are eight characters. Two of 1,000 names in one model then meet
// about once in two million models, and tagType stops the check where they do.
var shortHash = base32.NewEncoding("0123456789abcdefghjkmnpqrstvwxyz").WithPadding(base32.NoPadding)

// A typeTag stands for the type of what an interface holds. Two packages of
// one name may each have a type of one name, as uuid.UUID, and so may two
// functions, and Go prints both alike. So the model holds the tag, and prints
// what Go prints from it (see typeOf).
type typeTag struct {
	// tag is the name in the model, and printed what Go prints with %T.
	tag, printed string
}

// The types the model makes values of itself. The first four are types of the
// library, and are told apart from others as any type is. No type of Go is one
// of the last two.
var (
	errorTag   = libraryTag("*", "errors", "errorString")
	wrapTag    = libraryTag("*", "fmt", "wrapError")
	joinTag    = libraryTag("*", "errors", "joinError")
	contextTag = libraryTag("", "context", "backgroundCtx")
	errnoTag   = libraryTag("", "syscall", "Errno")

	outsideErrorTag = typeTag{ownName(outsideError, "made"), outsideError}
	outsideValueTag = typeTag{ownName(outsideValue, "made"), outsideValue}

	ownTags = []typeTag{errorTag, wrapTag, joinTag, contextTag, errnoTag, outsideErrorTag, outsideValueTag}
)

func libraryTag(star, pkg, name string) typeTag {
	printed := star + pkg + "." + name
	return typeTag{ownName(printed, "type", star+pkg+"."+name), printed}
}

// sentinelTypes are the types of the library's sentinel errors that are not
// made with errors.New, as Go prints them.
var sentinelTypes = map[string]string{
	"context.DeadlineExceeded": "context.deadlineExceededError",
	"net.ErrClosed":            "poll.errNetClosing",
}

// sentinelTag is the tag of one error of the library, as io.EOF. The model
// does not look inside it, so it has a tag no other error has. It starts with a
// keyword of Go, as no type does.
func sentinelTag(name string) typeTag {
	return typeTag{globalSite + " " + name, cmp.Or(sentinelTypes[name], errorTag.printed)}
}

func (t typeTag) sentinel() bool { return strings.HasPrefix(t.tag, globalSite+" ") }

// tagType gives the tag of a type spelled can write, and reports false for any
// other. The tag comes from the type alone, also before the program puts one
// in an interface.
func (l *lowerer) tagType(t types.Type) (typeTag, bool) {
	printed, ok := spelled(t)
	if !ok {
		return typeTag{}, false
	}
	identity := l.typeIdentity(t)
	if identity == printed && !strings.Contains(printed, ".") {
		// A type of no package, as int or []string, prints as all there is to
		// know of it.
		return typeTag{printed, printed}, true
	}
	tag := typeTag{ownName(printed, "type", identity), printed}
	if met, seen := l.p.typeTags[tag]; seen && met != identity {
		l.refuse(token.NoPos, "%s and %s have one name in the model, %s, which is a defect of go2tla: please report it", met, identity, tag.tag)
	}
	if l.p.typeTags == nil {
		l.p.typeTags = map[typeTag]string{}
	}
	l.p.typeTags[tag] = identity
	return tag, true
}

// typeIdentity writes a type spelled can write so that no other type has the
// same text: with import paths, and with the function that declares it, if one does.
func (l *lowerer) typeIdentity(t types.Type) string {
	switch u := types.Unalias(t).(type) {
	case *types.Named:
		obj := u.Obj()
		name := obj.Pkg().Path() + "." + obj.Name()
		if obj.Pkg().Scope().Lookup(obj.Name()) != obj {
			name += " in " + l.declaredIn(obj)
		}
		return name
	case *types.Pointer:
		return "*" + l.typeIdentity(u.Elem())
	case *types.Slice:
		return "[]" + l.typeIdentity(u.Elem())
	case *types.Map:
		return "map[" + l.typeIdentity(u.Key()) + "]" + l.typeIdentity(u.Elem())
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
			fields = append(fields, name+" "+l.typeIdentity(f.Type())+" "+strconv.Quote(u.Tag(i)))
		}
		return "struct { " + strings.Join(fields, "; ") + " }"
	}
	printed, _ := spelled(t)
	return printed
}

// declaredIn names the declaration of a package that a type a function declares
// is in, and says which of its name it is there, in the order of the source.
func (l *lowerer) declaredIn(obj types.Object) string {
	files, info := l.home.Files, l.home.Info
	if obj.Pkg() != l.home.Pkg {
		src := l.pkg.Source[obj.Pkg()]
		if src == nil {
			return "a function"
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
			nth := 0
			for node := range ast.Preorder(decl) {
				spec, ok := node.(*ast.TypeSpec)
				if !ok || spec.Name.Name != obj.Name() {
					continue
				}
				nth++
				if info.Defs[spec.Name] == obj {
					if seen[name] > 1 {
						name += " (" + strconv.Itoa(seen[name]) + ")"
					}
					if nth > 1 {
						name += ", type " + strconv.Itoa(nth)
					}
					return name
				}
			}
		}
	}
	return "a function"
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

// sharedTags lists the tags of the types that print as another type of the
// program does, or as one of the library's, in the order of the tags.
//
// The rest need no hash for people to tell them apart, and a contract may write
// the value of an interface as <<"*x.fault", id>>. So the module is written with
// the name Go prints for each type that shares it with no other (see plainTags).
func (p *Program) sharedTags() []typeTag {
	var shared []typeTag
	for t := range p.hashedTags() {
		for other := range p.hashedTags() {
			if t != other && t.printed == other.printed {
				shared = append(shared, t)
				break
			}
		}
	}
	slices.SortFunc(shared, func(a, b typeTag) int { return strings.Compare(a.tag, b.tag) })
	return shared
}

// hashedTags is the set of the tags with a hash that the program may use.
func (p *Program) hashedTags() map[typeTag]bool {
	all := map[typeTag]bool{}
	for _, t := range ownTags {
		all[t] = true
	}
	for t := range p.typeTags {
		all[t] = true
	}
	for _, b := range p.boxes {
		if b.tag != b.printed && !b.sentinel() {
			all[b.typeTag] = true
		}
	}
	return all
}

// plainTags writes the text of a module with the name Go prints for each type
// that no other prints as.
func (p *Program) plainTags(module string) string {
	shared := p.sharedTags()
	var pairs []string
	for t := range p.hashedTags() {
		if !slices.Contains(shared, t) {
			pairs = append(pairs, quote(t.tag), quote(t.printed))
		}
	}
	return strings.NewReplacer(pairs...).Replace(module)
}

// renamedTags lists the tags in the module that are not what Go prints.
func (p *Program) renamedTags() []typeTag {
	tags := p.sharedTags()
	for _, b := range p.boxes {
		if b.sentinel() {
			tags = append(tags, b.typeTag)
		}
	}
	return tags
}

// typeOf gives a contract, and what the model prints, the type an interface
// holds as Go prints it.
func (p *Program) typeOf() string {
	name := "x[1]"
	if shared := p.renamedTags(); len(shared) > 0 {
		cases := make([]string, len(shared))
		for i, t := range shared {
			cases[i] = "x[1] = " + quote(t.tag) + " -> " + quote(t.printed)
		}
		name = "CASE " + strings.Join(cases, " [] ") + " [] OTHER -> x[1]"
	}
	return "\\* The type an interface holds, as Go prints it with %T, and its value.\nGoTypeOf(x) == " + name + "\nGoValueOf(x) == x[2]\n"
}

// WritesAlike gives the name of a type that prints as another type of the program
// does, where a contract has it in a string that is not what GoTypeOf is
// compared with, or "". The state holds a tag for such a type, so
// <<"uuid.UUID", v>> equals nothing, and a rule may hold for that reason.
func (p *Program) WritesAlike(contract string) string {
	for _, t := range p.sharedTags() {
		before := strings.Split(contract, quote(t.printed))
		for _, text := range before[:len(before)-1] {
			if !comparesType.MatchString(text) {
				return t.printed
			}
		}
	}
	return ""
}

// comparesType matches text that ends in a comparison of GoTypeOf.
var comparesType = regexp.MustCompile(`\bGoTypeOf\((?:[^()]|\([^()]*\))*\)\s*[=#]\s*$`)

// fullName gives a type for people: as Go prints it, or with its import path
// where another type of the program prints so too.
func (p *Program) fullName(t typeTag) string { return cmp.Or(p.typeTags[t], t.printed) }

// TypeName gives the type a state names in an interface for people.
func (p *Program) TypeName(tag string) string {
	for _, t := range p.renamedTags() {
		if t.tag == tag {
			return p.fullName(t)
		}
	}
	return tag
}

// PrintedTypes writes the types in the text of a state for people. A
// sentinel stays as it is: its tag is its value too.
func (p *Program) PrintedTypes(text string) string {
	for _, t := range p.sharedTags() {
		text = strings.ReplaceAll(text, quote(t.tag), quote(p.fullName(t)))
	}
	return text
}
