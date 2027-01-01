package extract

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"go/token"
	"go/types"
	"io"
	"io/fs"
	"net"
	"net/http"
	"regexp"
	"syscall"
	"testing"
)

// The types the model makes values of print as Go prints them.
func TestLibraryTypesPrintAsGoPrintsThem(t *testing.T) {
	plain := errors.New("x")
	for of, value := range map[typeTag]any{
		errorTag: plain, wrapTag: fmt.Errorf("%w", plain), joinTag: errors.Join(plain),
		contextTag: context.Background(), errnoTag: syscall.EINVAL,
	} {
		if got := fmt.Sprintf("%T", value); got != of.printed {
			t.Errorf("Go prints %s, and the model %s", got, of.printed)
		}
	}
	values := map[string]error{
		"io.EOF": io.EOF, "io.ErrUnexpectedEOF": io.ErrUnexpectedEOF,
		"context.Canceled": context.Canceled, "context.DeadlineExceeded": context.DeadlineExceeded,
		"database/sql.ErrNoRows": sql.ErrNoRows, "io/fs.ErrNotExist": fs.ErrNotExist, "io/fs.ErrExist": fs.ErrExist,
		"io/fs.ErrPermission": fs.ErrPermission, "net.ErrClosed": net.ErrClosed,
		"net/http.ErrServerClosed": http.ErrServerClosed, "errors.ErrUnsupported": errors.ErrUnsupported,
	}
	for _, name := range sentinels {
		if got := fmt.Sprintf("%T", values[name]); got != sentinelTag(name).printed {
			t.Errorf("Go prints %s as %s, and the model as %s", name, got, sentinelTag(name).printed)
		}
	}
}

// A name has a readable part and a hash of its identity, and nothing else.
func TestAnOwnNameIsItsIdentity(t *testing.T) {
	name := ownName("uuid.UUID", "type", "uuid.UUID")
	if !regexp.MustCompile(`^uuid\.UUID~[0-9a-z]{8}$`).MatchString(name) {
		t.Errorf("the name is %s", name)
	}
	for _, other := range []string{
		ownName("uuid.UUID", "type", "github.com/google/uuid.UUID"), ownName("uuid.UUID", "made", "uuid.UUID"),
		ownName("uuid.UUID", "type", "uuid", "UUID"), ownName("uuid.UUID", "type", "uuid.UUID", ""),
	} {
		if other == name {
			t.Errorf("two identities have the name %s", name)
		}
	}
}

// Two spellings of one type have one tag, and a function in a type has none:
// a check puts no such value in an interface.
func TestTagsOfTypesMadeOfOthers(t *testing.T) {
	pkg := func(path string) types.Type {
		p := types.NewPackage(path, "box")
		obj := types.NewTypeName(token.NoPos, p, "T", nil)
		p.Scope().Insert(obj)
		return types.NewNamed(obj, types.Typ[types.Int], nil)
	}
	x, y := pkg("x/box"), pkg("y/box")
	home := types.NewPackage("home", "home")
	l := &lowerer{home: Package{Pkg: home}, p: &Program{}}
	field := func(t types.Type) types.Type {
		return types.NewStruct([]*types.Var{types.NewField(token.NoPos, home, "F", t, false)}, nil)
	}
	for name, of := range map[string]func(types.Type) types.Type{
		"the type": func(t types.Type) types.Type { return t },
		"[]T":      func(t types.Type) types.Type { return types.NewSlice(t) },
		"*T":       func(t types.Type) types.Type { return types.NewPointer(t) },
		"map[T]V":  func(t types.Type) types.Type { return types.NewMap(t, types.Typ[types.Int]) },
		"map[K]T":  func(t types.Type) types.Type { return types.NewMap(types.Typ[types.Int], t) },
		"struct":   field,
	} {
		a, _ := l.tagType(of(x))
		again, _ := l.tagType(of(x))
		b, ok := l.tagType(of(y))
		if !ok || a != again || a.tag == b.tag || a.printed != b.printed {
			t.Errorf("%s: %v, %v and %v", name, a, again, b)
		}
	}
	if of, ok := l.tagType(types.NewSignatureType(nil, nil, nil, types.NewTuple(types.NewParam(token.NoPos, nil, "", x)), nil, false)); ok {
		t.Errorf("a func type has the tag %v", of)
	}
	if of, _ := l.tagType(types.NewSlice(types.Typ[types.Int])); of.tag != "[]int" {
		t.Errorf("[]int has the tag %s", of.tag)
	}
}

// A module names a type as Go prints it, unless the program has two types that
// print so. A sentinel is no second type.
func TestOnlyTypesThatPrintAlikeKeepTheirHash(t *testing.T) {
	one, two := typeTag{ownName("uuid.UUID", "type", "x"), "uuid.UUID"}, typeTag{ownName("uuid.UUID", "type", "y"), "uuid.UUID"}
	text := quote(one.tag) + quote(errorTag.tag)
	alone := &Program{typeTags: map[typeTag]string{one: "x"}, boxes: []*boxType{{typeTag: sentinelTag("io.EOF"), library: true}}}
	if got, want := alone.plainTags(text), `"uuid.UUID""*errors.errorString"`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	both := &Program{typeTags: map[typeTag]string{one: "x", two: "y"}}
	if got, want := both.plainTags(text), quote(one.tag)+`"*errors.errorString"`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	if got := both.PrintedTypes(text); got != `"uuid.UUID"`+quote(errorTag.tag) {
		t.Errorf("a state reads %s", got)
	}
	const held = `<<"var io.EOF", "var io.EOF">>`
	if got := alone.PrintedTypes(held); got != held {
		t.Errorf("the value of io.EOF reads %s", got)
	}
	if got := alone.TypeName("var io.EOF"); got != "*errors.errorString" {
		t.Errorf("io.EOF is a %s", got)
	}
}
