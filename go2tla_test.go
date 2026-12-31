package go2tla

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"go.kenn.io/go2tla/internal/engine"
)

// The documentation shows ExampleScenario. It names no Output for go test to
// compare, because it would then fail on a machine with no checker, where a
// check skips. This test holds the example to what its comments say.
func TestTheScenarioExample(t *testing.T) {
	twoWithdrawals(func(a *account) { a.withdraw(80) }).Verify(t)
	twoWithdrawals(func(a *account) { a.withdrawInTwoSteps(80) }).ExpectViolation(t, "NeverOverdrawn")
}

// fill sets every field below v to a value that is not zero.
func fill(t *testing.T, v reflect.Value) {
	t.Helper()
	switch v.Kind() {
	case reflect.String:
		v.SetString("text")
	case reflect.Int:
		v.SetInt(7)
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		fill(t, v.Index(0))
	case reflect.Map:
		key, value := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
		fill(t, key)
		fill(t, value)
		v.Set(reflect.MakeMap(v.Type()))
		v.SetMapIndex(key, value)
	case reflect.Struct:
		for i := range v.NumField() {
			// The text that an expected violation has when it is printed takes a
			// check. TestAnExpectedViolationIsToldWhenPrinted has one.
			if v.Field(i).Type() != reflect.TypeFor[*engine.Printed]() {
				fill(t, v.Field(i))
			}
		}
	default:
		t.Fatalf("no value for a %s: teach fill about it", v.Type())
	}
}

// apart gives the path of the first field that a and b do not share: one
// that only one of them has, or that holds another value. The two types may
// differ in name and in the case of a field's first letter.
func apart(path string, a, b reflect.Value) string {
	if a.Kind() != b.Kind() {
		return path
	}
	switch a.Kind() {
	case reflect.Struct:
		if a.NumField() != b.NumField() {
			return fmt.Sprintf("%s: %s has %d fields, and %s has %d", path, a.Type(), a.NumField(), b.Type(), b.NumField())
		}
		for i := range a.NumField() {
			name := a.Type().Field(i).Name
			other := b.FieldByNameFunc(func(s string) bool { return strings.EqualFold(s, name) })
			if !other.IsValid() {
				return path + "." + name
			}
			if at := apart(path+"."+name, a.Field(i), other); at != "" {
				return at
			}
		}
	case reflect.Slice:
		if a.Len() != b.Len() {
			return path
		}
		for i := range a.Len() {
			if at := apart(path, a.Index(i), b.Index(i)); at != "" {
				return at
			}
		}
	case reflect.Map:
		if a.Len() != b.Len() {
			return path
		}
		for _, key := range a.MapKeys() {
			value := b.MapIndex(key)
			if !value.IsValid() {
				return path
			}
			if at := apart(path, a.MapIndex(key), value); at != "" {
				return at
			}
		}
	default:
		if fmt.Sprint(a) != fmt.Sprint(b) {
			return path
		}
	}
	return ""
}

// twins holds each error of package engine, and one with every field set.
func twins(t *testing.T) []error {
	all := []error{
		&engine.Violation{}, &engine.Unfinished{}, &engine.Unreached{}, &engine.Mismatch{},
		&engine.SyncChoiceError{}, &engine.SyncPlaceError{}, &engine.SyncWriteError{},
	}
	for _, err := range all {
		fill(t, reflect.ValueOf(err).Elem())
	}
	return all
}

// This package declares its types again, so that their fields are in its
// documentation. A field that one side has and the other forgets, or that a
// conversion leaves out, fails here. The types that Go converts as a whole,
// as Scenario and Mismatch, would not even compile.
func TestEveryFieldCrossesTheBorder(t *testing.T) {
	var model Model
	fill(t, reflect.ValueOf(&model).Elem())
	if at := apart("Model", reflect.ValueOf(model), reflect.ValueOf(model.inner())); at != "" {
		t.Errorf("a field is lost on the way in: %s", at)
	}
	for _, inner := range twins(t) {
		outer := public(inner)
		if reflect.TypeOf(outer).Elem().PkgPath() != "go.kenn.io/go2tla" {
			t.Errorf("%T comes out as a %T", inner, outer)
			continue
		}
		if at := apart(reflect.TypeOf(outer).Elem().Name(), reflect.ValueOf(outer).Elem(), reflect.ValueOf(inner).Elem()); at != "" {
			t.Errorf("a field is lost on the way out: %s", at)
		}
	}
	// Control: a value left out is found, in a nested type too.
	short := model.inner()
	short.Sync = map[string]engine.Primitive{"text": {Kind: "text", Name: "text"}}
	if at := apart("Model", reflect.ValueOf(model), reflect.ValueOf(short)); at != "Model.Sync.ByActor" {
		t.Errorf("want the lost field named, got %q", at)
	}
}

// matches reports whether errors.As finds a public error type in err.
func matches[E error](err error) bool {
	_, ok := errors.AsType[E](err)
	return ok
}

// A user matches an error by the type this package declares, alone or
// inside another error, and reads the same text.
func TestErrorsMatchTheirPublicTypes(t *testing.T) {
	found := []func(error) bool{
		matches[*Violation], matches[*Unfinished], matches[*Unreached], matches[*Mismatch],
		matches[*SyncChoiceError], matches[*SyncPlaceError], matches[*SyncWriteError],
	}
	for i, inner := range twins(t) {
		for _, err := range []error{inner, fmt.Errorf("a.go:3:1: %w", inner), errors.Join(inner, ErrUnboundGo)} {
			outer := public(err)
			for j, is := range found {
				if is(outer) != (i == j) {
					t.Errorf("%T: errors.As finds public type %d: %v", inner, j, is(outer))
				}
			}
			if outer.Error() != err.Error() {
				t.Errorf("%T reads\n%s\nwant\n%s", inner, outer, err)
			}
			if errors.Is(err, ErrUnboundGo) != errors.Is(outer, ErrUnboundGo) {
				t.Errorf("%T: what else the error wraps is lost", inner)
			}
		}
	}
	for _, err := range []error{nil, ErrNoChecker, fmt.Errorf("go.mod: %w", ErrUnboundGo)} {
		if public(err) != err {
			t.Errorf("%v is changed on its way out", err)
		}
	}
}

// The generator wraps a refusal with its place. The public functions still
// give the public type.
func TestAWrappedRefusalMatchesItsPublicType(t *testing.T) {
	file := filepath.Join(t.TempDir(), "box.go")
	if err := os.WriteFile(file, []byte(`package box

import "sync"

type box struct {
	mu sync.Mutex
	c  chan bool
}

func (b *box) send() {
	select {
	case b.c <- b.mu.TryLock():
	default:
	}
}
`), 0o600); err != nil {
		t.Fatal(err)
	}
	model := Model{File: file, Function: "box.send", Actors: []string{"A"}, Sync: map[string]Primitive{"b.mu": {Kind: Mutex}}}
	_, err := Generate(model, "Box")
	refused, ok := errors.AsType[*SyncPlaceError](err)
	if !ok || refused.Key != "b.mu" || err.Error() == refused.Error() || !strings.HasSuffix(err.Error(), refused.Error()) {
		t.Errorf("want a SyncPlaceError about b.mu behind its place, got %v", err)
	}
}

// told is a test that keeps the error it fails with, and then ends.
type told struct {
	testing.TB
	failed error
}

func (t *told) Fatal(args ...any) { t.failed, _ = args[0].(error); runtime.Goexit() }

// Options reach the search, and a test helper gives the public error.
func TestOptionsAndFailuresCrossTheBorder(t *testing.T) {
	check := twoWithdrawals(func(a *account) { a.withdraw(80) })
	err := check.Check(context.Background(), MaxStates(1))
	if errors.Is(err, ErrNoChecker) {
		check.Verify(t)
	}
	stopped, ok := errors.AsType[*Unfinished](err)
	if !ok || stopped.Limit != 1 {
		t.Fatalf("want a search stopped at 1 state, got %v", err)
	}
	for name, fail := range map[string]func(testing.TB){
		"Verify":          func(t testing.TB) { check.Verify(t, MaxStates(1)) },
		"ExpectViolation": func(t testing.TB) { check.ExpectViolation(t, "NeverOverdrawn", MaxStates(1)) },
	} {
		control, done := &told{TB: t}, make(chan bool)
		go func() {
			defer close(done)
			fail(control)
		}()
		<-done
		if !matches[*Unfinished](control.failed) {
			t.Errorf("%s fails the test with a %T, want an *Unfinished", name, control.failed)
		}
	}
}
