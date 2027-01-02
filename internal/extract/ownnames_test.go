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
	"reflect"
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
		l.tagType(of(x))
		b, ok := l.tagType(of(y))
		a, _ := l.tagType(of(x))
		again, _ := l.tagType(of(x))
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

// The longer name goes to a type that prints as another one, unless it alone is
// in an interface.
func TestTypesThatPrintAlikeHaveTwoNames(t *testing.T) {
	one, two := typeKey{"uuid.UUID", "github.com/google/uuid.UUID"}, typeKey{"uuid.UUID", "uuid.UUID"}
	const long, other, plain = "uuid.UUID (github.com/google/uuid.UUID)", "uuid.UUID (uuid.UUID)", "uuid.UUID"
	var n typeNames
	want := func(when, first, second string) {
		t.Helper()
		if a, b := n.of(one).tag, n.of(two).tag; a != first || b != second {
			t.Errorf("%s: %q and %q, want %q and %q", when, a, b, first, second)
		}
	}
	if n.add(&n.met, one) || n.of(one).tag != plain {
		t.Errorf("a type alone is %q", n.of(one).tag)
	}
	if !n.add(&n.met, two) {
		t.Error("a second type that prints alike changes no name")
	}
	want("both asked about", long, other)
	if !n.add(&n.boxed, one) {
		t.Error("one in an interface changes no name")
	}
	want("one in an interface", plain, other)
	n.add(&n.boxed, two)
	want("both in an interface", long, other)
	if n.add(&n.met, one) || n.add(&n.boxed, two) {
		t.Error("what is known changes a name")
	}
	own := typeKey{errorTag.printed, "*example.com/errors.errorString"}
	n.add(&n.met, own)
	n.add(&n.boxed, own)
	if got := n.of(own).tag; got != "*errors.errorString (*example.com/errors.errorString)" {
		t.Errorf("an error of the program is %q", got)
	}
	// The rules of the model for the library's types go by their names.
	number := typeKey{errnoTag.printed, "example.com/syscall.Errno"}
	for _, t := range []typeKey{errnoTag.key(), number} {
		n.add(&n.met, t)
		n.add(&n.boxed, t)
	}
	if got := n.of(errnoTag.key()); got != errnoTag {
		t.Errorf("the library's own type is %v", got)
	}
	if got := n.of(number).tag; got != "syscall.Errno (example.com/syscall.Errno)" {
		t.Errorf("a number of the program is %q", got)
	}
}

// What a second reading of a scenario finds again holds no name of a type, which
// that reading may decide otherwise.
func TestNoNameOutlivesAReading(t *testing.T) {
	name := reflect.TypeFor[typeTag]()
	seen := map[reflect.Type]bool{}
	var walk func(of reflect.Type, path string)
	walk = func(of reflect.Type, path string) {
		if of == name {
			t.Errorf("%s holds a typeTag: keep its typeKey, and ask nameOf for the name", path)
		}
		if seen[of] {
			return
		}
		seen[of] = true
		switch of.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Array:
			walk(of.Elem(), path)
		case reflect.Map:
			walk(of.Key(), path+" (key)")
			walk(of.Elem(), path)
		case reflect.Struct:
			if of.PkgPath() == name.PkgPath() {
				for field := range of.Fields() {
					walk(field.Type, path+"."+field.Name)
				}
			}
		}
	}
	for _, of := range []reflect.Type{reflect.TypeFor[receiverSet](), reflect.TypeFor[Package](), reflect.TypeFor[Scenario]()} {
		walk(of, of.Name())
	}
	if !seen[reflect.TypeFor[implementer]()] || !seen[reflect.TypeFor[timeBox]()] {
		t.Error("the walk does not come to the types kept for a later reading")
	}
}
