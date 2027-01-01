package sentinels

import (
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func isOK(b *box) bool  { return !go2tla.Done("a") || b.ok }
func notOK(b *box) bool { return !go2tla.Done("a") || !b.ok }

// Another package's errors are each one identity: == and errors.Is compare
// them as Go does.
func TestAnotherPackagesErrorsCompareAsGo(t *testing.T) {
	b := fresh()
	b.compare()
	if !b.ok || b.text != "gone" {
		t.Fatal("Go gives false, and the fixture is written for true")
	}
	scenariotest.Verify(t, fresh, (*box).compare, "OK", isOK)
	scenariotest.Verify(t, fresh, (*box).compare, "Text", func(b *box) bool { return !go2tla.Done("a") || b.text == "gone" })
	scenariotest.Breaks(t, fresh, (*box).compare, "Other", func(b *box) bool { return !go2tla.Done("a") || b.text == "taken" })
	scenariotest.Breaks(t, fresh, (*box).compare, "NotOK", notOK)
}

// A variable of another package that is no error is refused, naming it.
func TestAnotherPackagesOtherVariableIsRefused(t *testing.T) {
	scenariotest.Refused(t, scenariotest.One(fresh, (*box).names, "Any", func(b *box) bool { return true }),
		"other.Names is a variable of another package of type []string, which a scenario check reads only where it is an error, or a value of a type of its package it does not look into")
}

// An error of another package declared as another of its errors is that
// error, and one declared as fmt.Errorf of a constant that wraps another
// wraps it: ==, errors.Is and Error give what Go gives.
func TestAnotherPackagesDeclaredErrorsReadAsGo(t *testing.T) {
	b := fresh()
	b.declared()
	if !b.ok || b.text != "wrapped: gone" {
		t.Fatalf("Go gives %v, %q", b.ok, b.text)
	}
	scenariotest.Verify(t, fresh, (*box).declared, "OK", isOK)
	scenariotest.Verify(t, fresh, (*box).declared, "Text", func(b *box) bool { return !go2tla.Done("a") || b.text == "wrapped: gone" })
	scenariotest.Breaks(t, fresh, (*box).declared, "NotOK", notOK)
	scenariotest.Breaks(t, fresh, (*box).declared, "Inner", func(b *box) bool { return !go2tla.Done("a") || b.text == "gone" })
}

// An error of another package whose value the check cannot read from its
// declaration is an error of another package that keeps its name:
// errors.Is finds it in itself and in what wraps it. == asks for an
// identity the check does not know, and ends the check.
func TestAnotherPackagesUnreadErrorIsItself(t *testing.T) {
	b := fresh()
	b.made()
	if !b.ok {
		t.Fatal("Go gives false, and the fixture is written for true")
	}
	scenariotest.Verify(t, fresh, (*box).made, "OK", isOK)
	scenariotest.Breaks(t, fresh, (*box).made, "NotOK", notOK)
	stopped := scenariotest.Unfinished(t, scenariotest.One(fresh, (*box).madeEqual, "Any", func(b *box) bool { return true }))
	if !strings.Contains(stopped.Reason, "compares an error a call outside the package returned") {
		t.Errorf("want the == named, got: %s", stopped.Reason)
	}
	stopped = scenariotest.Unfinished(t, scenariotest.One(fresh, (*box).madeAssert, "Any", func(b *box) bool { return true }))
	if !strings.Contains(stopped.Reason, "type assertion") {
		t.Errorf("want the assertion named, got: %s", stopped.Reason)
	}
}

// A variable of another package of an interface that is an error holds an
// error of another package, which may wrap any other.
func TestAnotherPackagesErrorInterfaceMayWrapAny(t *testing.T) {
	b := fresh()
	b.failed()
	if b.ok {
		t.Fatal("Go gives true, and the fixture is written for false")
	}
	scenariotest.Breaks(t, fresh, (*box).failed, "NotIs", notOK)
	scenariotest.Breaks(t, fresh, (*box).failed, "Is", isOK)
}

// The package's own error declared as fmt.Errorf of a constant that wraps
// another of its errors wraps it, and one declared as another is it.
func TestOwnDeclaredErrorsReadAsGo(t *testing.T) {
	b := fresh()
	b.own()
	if !b.ok || b.text != "wrapped: base" {
		t.Fatalf("Go gives %v, %q", b.ok, b.text)
	}
	scenariotest.Verify(t, fresh, (*box).own, "OK", isOK)
	scenariotest.Verify(t, fresh, (*box).own, "Text", func(b *box) bool { return !go2tla.Done("a") || b.text == "wrapped: base" })
	scenariotest.Breaks(t, fresh, (*box).own, "NotOK", notOK)
}

// Such an error may wrap any other, as far as the check knows, so
// errors.Is of it and another target takes both answers.
func TestAnotherPackagesUnreadErrorMayWrapAny(t *testing.T) {
	b := fresh()
	b.mayWrap()
	if b.ok {
		t.Fatal("Go gives true, and the fixture is written for false")
	}
	scenariotest.Breaks(t, fresh, (*box).mayWrap, "NotIs", notOK)
	scenariotest.Breaks(t, fresh, (*box).mayWrap, "Is", isOK)
}

// An error of another package declared with no value may be set by that
// package, so it is refused.
func TestAnotherPackagesErrorWithNoValueIsRefused(t *testing.T) {
	scenariotest.Refused(t, scenariotest.One(fresh, (*box).last, "Any", func(b *box) bool { return true }),
		"other.LastError is an error of another package declared with no value of its own")
}

// One declared as nil is refused the same way.
func TestAnotherPackagesErrorDeclaredNilIsRefused(t *testing.T) {
	scenariotest.Refused(t, scenariotest.One(fresh, (*box).setLater, "Any", func(b *box) bool { return true }),
		"other.ErrNil is an error of another package declared as nil")
}

// An error the standard library declares as errors.New of a constant reads
// with its text: the check finds the declaration under $GOROOT.
func TestAStandardLibraryErrorReadsItsText(t *testing.T) {
	b := fresh()
	b.library()
	if b.text != "gzip: invalid header" {
		t.Fatalf("Go gives %q", b.text)
	}
	scenariotest.Verify(t, fresh, (*box).library, "Text", func(b *box) bool { return !go2tla.Done("a") || b.text == "gzip: invalid header" })
	scenariotest.Breaks(t, fresh, (*box).library, "Other", func(b *box) bool { return !go2tla.Done("a") || b.text == "" })
}

// A standard library sentinel another package names again is that
// sentinel.
func TestAnotherPackagesReexportedSentinelIsIt(t *testing.T) {
	b := fresh()
	b.reexported()
	if !b.ok {
		t.Fatal("Go gives false, and the fixture is written for true")
	}
	scenariotest.Verify(t, fresh, (*box).reexported, "OK", isOK)
	scenariotest.Breaks(t, fresh, (*box).reexported, "NotOK", notOK)
}

// An interface of another package declared with no value is nil until
// something sets it, so it is refused.
func TestAnotherPackagesUnsetInterfaceIsRefused(t *testing.T) {
	scenariotest.Refused(t, scenariotest.One(fresh, (*box).unset, "Any", func(b *box) bool { return true }),
		"other.Unset is a variable of another package of type other.Failure")
}

// Another package's error whose text is outside ASCII reads its text.
func TestAnotherPackagesAccentedErrorReadsItsText(t *testing.T) {
	b := &box{}
	b.accented()
	if b.text != "déjà pris" {
		t.Fatalf("Go gives %q", b.text)
	}
	scenariotest.Verify(t, fresh, (*box).accented, "Text", func(b *box) bool { return !go2tla.Done("a") || b.text == "déjà pris" })
	scenariotest.Breaks(t, fresh, (*box).accented, "Plain", func(b *box) bool { return !go2tla.Done("a") || b.text == "deja pris" })
}

// A counterexample shows another package's errors by their text and by what
// they wrap, as it does the scenario's own, where something it changed holds
// them.
func TestACounterexampleShowsAnotherPackagesErrors(t *testing.T) {
	never := func(b *box) bool { return !go2tla.Done("a") }
	for name, test := range map[string]struct {
		run  func(*box)
		want []string
	}{
		"plain":   {(*box).compare, []string{`other.ErrGone "gone"`}},
		"wrapped": {(*box).keeps, []string{`other.ErrWrapped "wrapped: gone" wrapping `, `other.ErrGone "gone"`}},
	} {
		t.Run(name, func(t *testing.T) {
			final := strings.Join(scenariotest.One(fresh, test.run, "Never", never).ExpectViolation(t, "Never").Final, "\n")
			for _, want := range test.want {
				if !strings.Contains(final, want) {
					t.Errorf("the final state has no %q:\n%s", want, final)
				}
			}
		})
	}
}
