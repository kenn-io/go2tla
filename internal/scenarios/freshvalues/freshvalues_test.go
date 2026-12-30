package freshvalues

import (
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

// A struct literal given by value, whose fields hold no reference but a
// logger that nothing sets again, reaches nothing the scenario shares: a
// call of the module that keeps it reads as a call outside the package.
func TestAFreshLiteralAModuleCallKeepsReads(t *testing.T) {
	b := fresh()
	b.build()
	if b.cache == nil || !b.done {
		t.Fatal("Go makes no cache")
	}
	scenariotest.Verify(t, fresh, (*box).build, "Done", func(b *box) bool { return !modelcheck.Done("a") || b.done })
	scenariotest.Breaks(t, fresh, (*box).build, "NotDone", func(b *box) bool { return !modelcheck.Done("a") || !b.done })
}

// A method of a library called on a literal of its type made where it is
// called, empty or of constants, changes only that literal: the call reads
// as a call outside the package, whose results the check makes up.
func TestALibraryMethodOnANewLiteralReads(t *testing.T) {
	b := fresh()
	b.listen()
	if b.written != 1 || !b.done {
		t.Fatalf("Go does not listen: %d", b.written)
	}
	for _, run := range []func(*box){(*box).listen, (*box).closeClient} {
		scenariotest.Verify(t, fresh, run, "Done", func(b *box) bool { return !modelcheck.Done("a") || b.done })
		scenariotest.Breaks(t, fresh, run, "NotDone", func(b *box) bool { return !modelcheck.Done("a") || !b.done })
	}
	// Whether it listens is made up, as for any call outside the package.
	scenariotest.Breaks(t, fresh, (*box).listen, "Listened", func(b *box) bool { return !modelcheck.Done("a") || b.written == 1 })
}

// A literal that points at the box's state, gives an interface field a
// value of the package, is given as an interface whose methods a writer
// runs, takes a logger from a field or from a variable set
// again, is given by pointer, or is held in a
// variable, is refused. So is a method of a library called on a literal
// that holds the box's round tripper, or a transport of the package that
// holds nothing, whose CloseIdleConnections the client runs.
func TestALiteralThatReachesMoreIsRefused(t *testing.T) {
	b := fresh()
	before := idleClosed
	b.closeCounted()
	if idleClosed-before != 1 {
		t.Fatal("Go does not run the transport's CloseIdleConnections")
	}
	for i, test := range []struct {
		run  func(*box)
		want string
	}{
		{(*box).buildCounting, "lib.NewCache writes into"},
		{(*box).buildFromField, "lib.NewCache writes into"},
		{(*box).buildReassigned, "lib.NewCache writes into"},
		{(*box).buildStore, "lib.NewCache writes into"},
		{(*box).sortLiteral, "sort.Sort writes into"},
		{(*box).buildPointer, "lib.NewCacheFrom writes into"},
		{(*box).buildHeld, "lib.NewCache writes into"},
		{(*box).closeShared, "is called on (&http.Client{…}), a *http.Client, which reaches values the scenario shares"},
		{(*box).closeCounted, "is called on (&http.Client{…}), a *http.Client, which reaches values the scenario shares"},
	} {
		_, err := scenariotest.One(fresh, test.run, "Any", func(*box) bool { return true }).Generate("X")
		if err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%d: want %q, got: %v", i, test.want, err)
		}
	}
}
