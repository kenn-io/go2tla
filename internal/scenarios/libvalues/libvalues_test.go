package libvalues

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenarios/libvalues/code"
	"go.kenn.io/go2tla/internal/scenariotest"
)

// A package variable of the package that holds a library object another
// package's function made is not nil. Its methods run as calls outside the
// package do, so MatchString may give either answer.
func TestALibraryObjectOfThePackageIsItself(t *testing.T) {
	b := fresh()
	b.match()
	if !b.matched || !b.set || !b.unset {
		t.Fatalf("Go gives %+v", *b)
	}
	scenariotest.Verify(t, fresh, (*box).match, "Set", func(b *box) bool { return !modelcheck.Done("a") || (b.set && b.unset) })
	scenariotest.Breaks(t, fresh, (*box).match, "Nil", func(b *box) bool { return !modelcheck.Done("a") || !b.set })
	// The policy gives a call outside the package any answer.
	scenariotest.Breaks(t, fresh, (*box).match, "NoMatch", func(b *box) bool { return !modelcheck.Done("a") || !b.matched })
	scenariotest.Breaks(t, fresh, (*box).match, "Match", func(b *box) bool { return !modelcheck.Done("a") || b.matched })
}

// Variables of other packages whose types the model does not look into,
// a library object, a value held whole and an interface, read as values
// of their own that are not nil.
func TestAnotherPackagesLibraryValuesRead(t *testing.T) {
	b := fresh()
	b.others()
	if !b.same || !b.set || !b.unset || b.order != "BigEndian" {
		t.Fatalf("Go gives %+v", *b)
	}
	scenariotest.Verify(t, fresh, (*box).others, "Same", func(b *box) bool { return !modelcheck.Done("a") || (b.same && b.set && b.unset) })
	scenariotest.Breaks(t, fresh, (*box).others, "Equal", func(b *box) bool { return !modelcheck.Done("a") || !b.same })
	scenariotest.Breaks(t, fresh, (*box).others, "Nil", func(b *box) bool { return !modelcheck.Done("a") || !b.set })
}

// A value of another package that Go cannot compare and whose fields are
// all unexported is read: the package can only keep it and pass it on.
func TestAnUncomparableLibraryValueIsKept(t *testing.T) {
	b := fresh()
	b.keep()
	if code.Name(b.kept) != "stopped" {
		t.Fatalf("Go keeps %q", code.Name(b.kept))
	}
	scenariotest.Verify(t, fresh, (*box).keep, "Done", func(b *box) bool { return !modelcheck.Done("a") || b.done })
	scenariotest.Breaks(t, fresh, (*box).keep, "NotDone", func(b *box) bool { return !modelcheck.Done("a") || !b.done })
}

// A value held whole is refused, since the check does not know which two
// such variables Go finds equal: here and there are equal in Go.
func TestAValueHeldWholeIsRefused(t *testing.T) {
	b := fresh()
	b.compare()
	if !b.same {
		t.Fatal("Go gives false, and the fixture is written for true")
	}
	scenariotest.Refused(t, scenariotest.One(fresh, (*box).compare, "Any", func(b *box) bool { return true }),
		"here is a package variable of type netip.Addr")
}

// A function of the package that returns what another package's function
// made, directly or from a local it panics beside where the error is not
// nil, gives a value that is not nil.
func TestWhatAConstructorOfThePackageGivesIsRead(t *testing.T) {
	b := fresh()
	b.constructed()
	if !b.set {
		t.Fatal("Go gives nil")
	}
	scenariotest.Verify(t, fresh, (*box).constructed, "Set", func(b *box) bool { return !modelcheck.Done("a") || b.set })
	scenariotest.Breaks(t, fresh, (*box).constructed, "Nil", func(b *box) bool { return !modelcheck.Done("a") || !b.set })
	// A function of another shape may give nil: where the error goes
	// unchecked, where the value is set on one branch, where the error's
	// branch returns before it panics, where the local's address is taken,
	// where an atomic the model holds gives it, and where a method of an
	// interface another package declares gives it, which the package's own
	// type implements.
	for _, test := range []struct {
		run  func(*box)
		name string
	}{
		{(*box).constructedLoosely, "loose"}, {(*box).readMaybe, "maybe"}, {(*box).readOptional, "optional"},
		{(*box).readReset, "reset"}, {(*box).readLoaded, "loaded"}, {(*box).readMade, "made"},
		{(*box).readViaMade, "viaMade"},
	} {
		scenariotest.Refused(t, scenariotest.One(fresh, test.run, "Any", func(b *box) bool { return true }),
			test.name+" is a package variable of type *regexp.Regexp")
	}
}

// A library object a function of the package gives may be nil, so it is
// refused.
func TestALibraryObjectThePackageMakesIsRefused(t *testing.T) {
	scenariotest.Refused(t, scenariotest.One(fresh, (*box).ownCompiled, "Any", func(b *box) bool { return true }),
		"compiled is a package variable of type *regexp.Regexp")
}

// An interface a function of the package gives may hold one of the
// package's values, whose methods are the package's code, so it is
// refused.
func TestAnInterfaceThePackageMakesIsRefused(t *testing.T) {
	b := fresh()
	b.ownReader()
	if !b.set {
		t.Fatal("Go gives nil")
	}
	scenariotest.Refused(t, scenariotest.One(fresh, (*box).ownReader, "Any", func(b *box) bool { return true }),
		"own is a package variable of type io.Reader")
}
