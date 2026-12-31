package generics

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func check(setup func() *service, name string, rule func(*service) bool) go2tla.Scenario[*service] {
	return scenariotest.One(setup, (*service).receive, name, rule)
}

func gotSeven(s *service) bool { return !go2tla.Done("a") || (s.got == 7 && !s.missed) }

// A generic function is read with the types of each call: await gives the
// result and the other that wait, and the zero value where none does, also
// when relay calls it with its own type parameter.
func TestAGenericFunctionIsReadForEachCall(t *testing.T) {
	for _, run := range []struct {
		setup func() *service
		got   int
		miss  bool
	}{{ready, 7, false}, {empty, 0, true}} {
		s := run.setup()
		s.receive()
		if s.got != run.got || s.missed != run.miss {
			t.Fatalf("Go gives %d, %v", s.got, s.missed)
		}
	}
	check(ready, "Seven", gotSeven).Verify(t)
	check(empty, "Seven", gotSeven).ExpectViolation(t, "Seven")
	check(empty, "Zero", func(s *service) bool { return !go2tla.Done("a") || (s.got == 0 && s.missed) }).Verify(t)
}

func checkSeven(t *testing.T, run func(*service), want int) {
	t.Helper()
	s := empty()
	run(s)
	if s.got != want {
		t.Fatalf("Go gave %d, want %d", s.got, want)
	}
	sc := scenariotest.One(empty, run, "Seven", gotSeven)
	if want == 7 {
		sc.Verify(t)
	} else {
		sc.ExpectViolation(t, "Seven")
	}
}

func TestGenericCaptures(t *testing.T) {
	for _, row := range []struct {
		name string
		run  func(*service)
		want int
	}{
		{"local", (*service).callsLiteral, 7},
		{"returned", (*service).counters, 7},
		{"concrete", (*service).concreteCounters, 7},
		{"shared", (*service).singleCounter, 9},
		{"workers", (*service).workers, 7},
		{"callback", (*service).callbackWorker, 7},
		{"forwarded", (*service).forwardedWorker, 7},
		{"forwarded control", (*service).workerControl, 8},
		{"sorted", (*service).sorted, 7},
		{"sorted control", (*service).sortedControl, 6},
	} {
		t.Run(row.name, func(t *testing.T) {
			checkSeven(t, row.run, row.want)
		})
	}
}

// Selections through a type parameter and unsupported type literals are refused.
func TestWhatAGenericFunctionMayNotDoIsRefused(t *testing.T) {
	for _, test := range []struct {
		run  func(*service)
		want string
	}{
		{(*service).callsMethod, "counted is a generic function that reaches a field or a method through a type parameter"},
		{(*service).callsBoxed, "boxed is a generic function with a struct or an interface type that names a type parameter"},
		{(*service).callsGetter, "(getter) is a generic function with a struct or an interface type that names a type parameter"},
	} {
		scenario := scenariotest.One(empty, test.run, "Any", func(s *service) bool { return true })
		scenariotest.Refused(t, scenario, test.want)
	}
}

// An alias and a package variable in a generic function, which name no
// type parameter, read as in any function.
func TestAGenericFunctionKeepsWhatNamesNoTypeParameter(t *testing.T) {
	s := empty()
	s.callsMark()
	if !s.done {
		t.Fatal("Go leaves done false")
	}
	scenariotest.Verify(t, empty, (*service).callsMark, "Done", markedDone)
	scenariotest.Breaks(t, empty, (*service).callsMark, "NotDone", markedNotDone)
}

func markedDone(s *service) bool    { return !go2tla.Done("a") || s.done }
func markedNotDone(s *service) bool { return !go2tla.Done("a") || !s.done }

// An instance of a generic type of the package is a type of its own, read
// as any struct of the package is: made by a generic constructor, locked,
// written and copied. Two instances are two types.
func TestAnInstanceOfAGenericTypeIsReadAsAStruct(t *testing.T) {
	checkStored(t, (*keys).remember, (*keys).rememberControl)
}

func storedKeys(k *keys) bool { return !go2tla.Done("a") || k.out == 42 }

func checkStored(t *testing.T, run, control func(*keys)) {
	t.Helper()
	k, c := freshKeys(), freshKeys()
	run(k)
	control(c)
	if k.out != 42 || c.out == 42 {
		t.Fatalf("Go gives %d and %d", k.out, c.out)
	}
	scenariotest.Verify(t, freshKeys, run, "Stored", storedKeys)
	scenariotest.Breaks(t, freshKeys, control, "Stored", storedKeys)
}

// A method of a generic type runs with the type arguments of the instance
// it is called on, also through its type, as (*cache[string]).size(c).
func TestAMethodOfAGenericTypeRunsForItsInstance(t *testing.T) {
	checkStored(t, (*keys).marks, (*keys).marksControl)
	checkStored(t, (*keys).sizeThroughType, (*keys).sizeThroughTypeControl)
}

// A go statement starts a method of a generic type with the type
// arguments of the instance it is called on.
func TestAGoroutineRunsAMethodOfAGenericType(t *testing.T) {
	checkStored(t, (*keys).resetInBackground, (*keys).resetInBackgroundControl)
}

// An instance put in an interface is refused.
func TestWhatAnInstanceMayNotDoIsRefused(t *testing.T) {
	check := scenariotest.One(freshKeys, (*keys).boxedCache, "Stored", storedKeys)
	scenariotest.Refused(t, check, "a value put in an interface is a *cache[string]")
}

// A type argument spelled through an alias is the type it names: the
// objects of cache[key], where key = string, are cache[string]'s.
func TestAnAliasedTypeArgumentNamesOneInstance(t *testing.T) {
	k := freshKeys()
	k.aliased()
	if k.out != 42 {
		t.Fatalf("Go gives %d", k.out)
	}
	named := func(name string) string {
		return scenariotest.Contract(t, "Named", "EXTENDS GoData\nNamed == GoDone(\"a\") => \\E o \\in DOMAIN goHeap : o = \""+name+"\"\n", "INVARIANT Named")
	}
	check := go2tla.Scenario[*keys]{Setup: freshKeys, Actors: map[string]func(*keys){"a": (*keys).aliased}}
	scenariotest.WithContract(check, named("cache[string]@types.go:15#a.1")).Verify(t)
	scenariotest.WithContract(check, named("cache[key]@types.go:15#a.1")).ExpectViolation(t, "Named")
}

// A pointer to a local of a generic type, in a generic constructor and in
// code of the package, is that local's object.
func TestTheAddressOfAGenericLocal(t *testing.T) {
	checkStored(t, (*keys).boxed, (*keys).boxedControl)
}

// A method of a generic type that calls another of its instance, a method
// promoted from an embedded instance of other type arguments, a pointer
// method of an instance held by value, a generic function a go statement
// gives nil, and one go statement two instances reach, each read with the
// right instance.
func TestGenericMethodsReachTheirOwnInstance(t *testing.T) {
	for _, test := range []struct {
		name         string
		run, control func(*keys)
	}{
		{"nested, promoted and by value", (*keys).nested, (*keys).nestedControl},
		{"nil to a goroutine", (*keys).sendNil, (*keys).sendNilControl},
		{"one go statement for two instances", (*keys).resetBoth, (*keys).resetBothControl},
		{"one go statement whose body depends on its instance", (*keys).inverted, (*keys).invertedControl},
	} {
		t.Run(test.name, func(t *testing.T) {
			checkStored(t, test.run, test.control)
		})
	}
}

func TestInstantiatedValues(t *testing.T) {
	for _, row := range []struct {
		run  func(*service)
		want int
	}{
		{(*service).values, 7}, {(*service).concreteValues, 7}, {(*service).otherValues, 6},
		{(*service).retainedValues, 7}, {(*service).retainedControl, 8},
		{(*service).forwarded, 7}, {(*service).forwardedControl, 5},
		{(*service).comparison, 7}, {(*service).comparisonControl, 5},
		{(*service).storedHelper, 7}, {(*service).storedHelperControl, 8},
	} {
		checkSeven(t, row.run, row.want)
	}
}
