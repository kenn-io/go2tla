package boundary

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"uuid"

	"go.kenn.io/go2tla"
	left "go.kenn.io/go2tla/internal/scenarios/boundary/testdata/left"
	"go.kenn.io/go2tla/internal/scenarios/boundary/testdata/library"
	right "go.kenn.io/go2tla/internal/scenarios/boundary/testdata/right"
	other "go.kenn.io/go2tla/internal/scenarios/boundary/testdata/strings"
	"go.kenn.io/go2tla/internal/scenariotest"
)

type box struct {
	ok, reverse bool
	n           []int
}

func fresh() *box          { return &box{n: []int{0}} }
func observed(b *box) bool { return !modelcheck.Done("a") || b.ok }
func opposite(b *box) bool { return !modelcheck.Done("a") || !b.ok }

// Both outcomes must remain reachable under sampling. In particular,
// following Two or Large alone would make Unequal or Small always pass.
func TestBoundarySamples(t *testing.T) {
	for name, tc := range map[string]struct {
		run  func(*box)
		inGo bool
	}{
		"Unequal": {func(b *box) { b.ok = library.Two() != library.Other() }, false},
		"Small":   {func(b *box) { b.ok = !library.Large(library.Number()) }, false},
		"Init":    {func(b *box) { b.ok = library.Current() == 1 }, true},
		"Reader":  {func(b *box) { b.ok = library.Open().Read() == 1 }, true},
		// A timeout of zero closes Done immediately in Go. Treating the
		// approximate context model as exact would keep it open forever.
		"Expired": {func(b *box) { b.ok = library.Expired() }, true},
		"Separate": {func(b *box) {
			x, y := left.New(), right.New()
			if x != nil && y != nil {
				before := *y
				*x = 1
				b.ok = *y == before
			}
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			b := fresh()
			tc.run(b)
			if b.ok != tc.inGo {
				t.Fatalf("Go returned %t", b.ok)
			}
			scenariotest.Breaks(t, fresh, tc.run, name, observed)
			scenariotest.Breaks(t, fresh, tc.run, name, opposite)
		})
	}
}

// The checker still proves the opposite of the Go result for captures.
func TestBoundaryCaptureGap(t *testing.T) {
	run := func(b *box) { next := library.Next(); b.ok = next() == 1 && next() == 2 }
	b := fresh()
	run(b)
	if !b.ok {
		t.Fatal("Go lost the captured counter")
	}
	scenariotest.Verify(t, fresh, run, "Capture", opposite)
	scenariotest.Breaks(t, fresh, run, "Capture", observed)
}

func TestBoundaryClients(t *testing.T) {
	run := func(b *box) { b.ok = left.Read() != right.Read() }
	b := fresh()
	run(b)
	if !b.ok {
		t.Fatal("Go did not distinguish the clients")
	}
	s := scenariotest.One(fresh, run, "Clients", observed)
	one := func() int { return 1 }
	s.Stubs = map[string]any{"client.Read": one}
	scenariotest.Refused(t, s, "ambiguous stub")
	const path = "go.kenn.io/go2tla/internal/scenarios/boundary/testdata/"
	s.Stubs = map[string]any{path + "left.Read": one, path + "right.Read": func() int { return 2 }}
	s.Verify(t, "")
	s.Stubs[path+"right.Read"] = one
	s.ExpectViolation(t, "", "Clients")
	// With only left bound, the sampled right can agree or disagree.
	delete(s.Stubs, path+"right.Read")
	s.ExpectViolation(t, "", "Clients")
	s.Rules["Clients"] = opposite
	s.ExpectViolation(t, "", "Clients")
	s.FollowLibrarySource = true
	s.ExpectViolation(t, "", "Clients")
	s.Rules["Clients"] = observed
	s.Verify(t, "")
}

func TestBoundaryMutator(t *testing.T) {
	run := func(b *box) { xs := []int{2, 1}; library.Order(xs); b.ok = xs[0] == 1 }
	b := fresh()
	run(b)
	if !b.ok {
		t.Fatal("Go did not swap the elements")
	}
	s := scenariotest.One(fresh, run, "Ordered", observed)
	scenariotest.Refused(t, s, "passes it to swap")
	s.Stubs = map[string]any{"library.Order": func(xs []int) { xs[0] = 1 }}
	s.Verify(t, "")
	s.Stubs["library.Order"] = func(xs []int) {}
	s.ExpectViolation(t, "", "Ordered")
}

func importedWrite(b *box) { library.Interrupt(b.n); b.n[0] = 2; b.ok = b.n[0] == 1 }

func TestBoundaryPartialWrite(t *testing.T) {
	run := importedWrite
	b := fresh()
	func() {
		defer func() {
			if recover() != "interrupted" || b.n[0] != 1 {
				t.Fatalf("want panic after first write, got %+v", b)
			}
		}()
		run(b)
	}()
	s := scenariotest.One(fresh, run, "FirstWrite", observed)
	scenariotest.Refused(t, s, "library.Interrupt writes into")
	const file = "boundary_test.go"
	abs, err := filepath.Abs(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{file, abs} {
		s := modelcheck.SourceScenario{File: name, Setup: "fresh", Actors: map[string]string{"a": "importedWrite"}}
		scenariotest.Refused(t, s, "library.Interrupt writes into")
	}
	// Returning normally lets the second write erase the first.
	s.Stubs = map[string]any{"library.Interrupt": func(p []int) { p[0] = 1 }}
	s.ExpectViolation(t, "", "FirstWrite")
	s.Actors["a"] = func(b *box) { library.Interrupt(b.n); b.ok = b.n[0] == 1 }
	s.Verify(t, "")
}

func TestCallerTimeout(t *testing.T) {
	run := func(b *box) {
		ctx, cancel := context.WithTimeout(context.Background(), 0)
		expired := ctx.Err() != nil
		cancel()
		b.ok = forward(expired)
	}
	b := fresh()
	run(b)
	if !b.ok {
		t.Fatal("zero timeout did not expire")
	}
	scenariotest.Verify(t, fresh, run, "Timeout", opposite)
	scenariotest.Breaks(t, fresh, run, "Timeout", observed)
}

func forward(expired bool) bool { return expired }

// A call in the return expression leaves the outer call sampled,
// even when a binding for its hidden child is available.
func TestBoundaryHiddenCall(t *testing.T) {
	run := func(b *box) { b.ok = library.Outer() == 2 }
	b := fresh()
	run(b)
	if !b.ok {
		t.Fatal("Go did not call Two")
	}
	s := scenariotest.One(fresh, run, "Hidden", opposite)
	s.FollowLibrarySource = true
	s.Stubs = map[string]any{"library.Two": func() int { return 2 }}
	s.Verify(t, "")
	s.Rules["Hidden"] = observed
	s.ExpectViolation(t, "", "Hidden")
	s.Stubs["library.Outer"] = func() int { return library.Two() }
	s.Verify(t, "")
	s.Rules["Hidden"] = opposite
	s.ExpectViolation(t, "", "Hidden")
}

func TestBoundaryAllocationOrder(t *testing.T) {
	a := func(b *box) { x, y := left.New(), right.New(); b.ok = separate(x, y) }
	c := func(b *box) { y, x := right.New(), left.New(); b.reverse = separate(y, x) }
	b := fresh()
	a(b)
	c(b)
	if !b.ok || !b.reverse {
		t.Fatal("a write changed the other allocation in Go")
	}
	s := scenariotest.One(fresh, a, "Separate", func(b *box) bool {
		return (!modelcheck.Done("a") || b.ok) && (!modelcheck.Done("b") || b.reverse)
	})
	s.Actors["b"] = c
	s.Verify(t, "")
	s.Actors["b"] = func(b *box) { y := right.New(); b.reverse = separate(y, y) }
	s.ExpectViolation(t, "", "Separate")
}

func separate(x, y *int) bool {
	// The outside policy can also supply nil.
	if x == nil || y == nil {
		return true
	}
	before := *y
	*x = 7
	return *y == before
}

func TestCanonicalStub(t *testing.T) {
	run := func(b *box) { b.ok = strings.Count("xx", "x") == 2 && other.Count("xx", "x") == 1 }
	b := fresh()
	run(b)
	if !b.ok {
		t.Fatal("unexpected Go counts")
	}
	s := scenariotest.One(fresh, run, "Counts", observed)
	const key = "go.kenn.io/go2tla/internal/scenarios/boundary/testdata/strings.Count"
	one := func(string, string) int { return 1 }
	two := func(string, string) int { return 2 }
	s.Stubs = map[string]any{"strings.Count": two, key: one}
	s.Verify(t, "")
	s.Stubs[key] = two
	s.ExpectViolation(t, "", "Counts")
	s.Stubs[key], s.Stubs["strings.Count"] = one, one
	s.ExpectViolation(t, "", "Counts")
}

func TestSharedCanonicalStub(t *testing.T) {
	run := func(b *box) { b.ok = other.Index("xy", "y") == 2 }
	s := scenariotest.One(fresh, run, "Index", observed)
	two := func(string, string) int { return 2 }
	// This package imports the standard package and never calls its Index.
	// The short key could be meant for either one, so the check must not
	// drop it and sample the call.
	s.Stubs = map[string]any{"strings.Index": two}
	const key = "go.kenn.io/go2tla/internal/scenarios/boundary/testdata/strings.Index"
	scenariotest.Refused(t, s, `ambiguous stub "strings.Index" may stand for `+key+" or strings.Index")
	s.Stubs[key] = two
	s.Verify(t, "")
	s.Stubs[key] = func(string, string) int { return 1 }
	s.ExpectViolation(t, "", "Index")
}

func uuidLeaf(b *box) {
	id := uuid.Nil()
	b.ok = id == (uuid.UUID{}) && id != (uuid.UUID{1})
}

func TestUUIDLeaf(t *testing.T) {
	b := fresh()
	uuidLeaf(b)
	if !b.ok {
		t.Fatal("Go did not return the zero UUID")
	}
	s := scenariotest.One(fresh, uuidLeaf, "NilID", observed)
	s.ExpectViolation(t, "", "NilID")
	s.Rules["NilID"] = opposite
	s.ExpectViolation(t, "", "NilID")
	s.Rules["NilID"] = observed
	s.FollowLibrarySource = true
	s.Verify(t, "")
	s.Rules["NilID"] = opposite
	s.ExpectViolation(t, "", "NilID")
	s.Rules["NilID"] = observed
	s.Stubs = map[string]any{"uuid.Nil": func() uuid.UUID { return uuid.UUID{1} }}
	s.ExpectViolation(t, "", "NilID")
}

func TestStoredUUIDLeaf(t *testing.T) {
	run := func(b *box) { f := uuid.Nil; b.ok = f() == (uuid.UUID{}) }
	b := fresh()
	run(b)
	if !b.ok {
		t.Fatal("Go did not return the zero UUID")
	}
	s := scenariotest.One(fresh, run, "Stored", observed)
	s.FollowLibrarySource = true
	s.Verify(t, "")
	s.Rules["Stored"] = opposite
	s.ExpectViolation(t, "", "Stored")
}

func TestLeafMixing(t *testing.T) {
	for name, run := range map[string]func(*box){
		"Unequal": func(b *box) { b.ok = library.Two() != library.Other() },
		"Small":   func(b *box) { b.ok = !library.Large(library.Number()) },
		"Overwrite": func(b *box) {
			b.ok = library.Two() == 2
			if library.Other() == 2 {
				b.ok = false
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			b := fresh()
			run(b)
			if b.ok {
				t.Fatal("Go observed true")
			}
			s := scenariotest.One(fresh, run, name, opposite)
			s.FollowLibrarySource = true
			if err := s.Check(t.Context(), ""); err == nil || !strings.Contains(err.Error(), "cannot combine") {
				t.Fatalf("want mixing refusal, got %v", err)
			}
			s.Stubs = map[string]any{
				"library.Other": func() int { return 2 },
				"library.Large": func(n int) bool { return n > 5 },
			}
			s.Verify(t, "")
			s.Rules[name] = observed
			s.ExpectViolation(t, "", name)
		})
	}
}

// A raw contract can observe values outside the Go rules. Keep both
// samples available to it, including the nonzero array.
func TestRawUUID(t *testing.T) {
	const file = "boundary_test.go"
	s := scenariotest.One(fresh, uuidLeaf, "NilID", observed)
	s.FollowLibrarySource = true
	source := modelcheck.SourceScenario{File: file, Setup: "fresh", Actors: map[string]string{"a": "uuidLeaf"}}
	got, err := s.Generate("Raw")
	if err != nil {
		t.Fatal(err)
	}
	want, err := source.Generate("Raw")
	if err != nil || got != want {
		t.Fatalf("Generate differs from raw source: %v", err)
	}
	s.Rules = nil
	for _, expr := range []string{`goHeap[goRoot]["ok"]`, `~goHeap[goRoot]["ok"]`} {
		path := scenariotest.Contract(t, "Raw", "EXTENDS GoData\nNilID == GoDone(\"a\") => "+expr+"\n", "INVARIANT NilID")
		s.ExpectViolation(t, path, "NilID")
		source.ExpectViolation(t, path, "NilID")
	}
	// Model uses the action the contract binds to the call.
	m := modelcheck.Model{File: file, Function: "uuidLeaf", Actors: []string{"a"}, Calls: map[string][]string{"uuid.Nil": {"GetID"}}}
	flow, err := modelcheck.Generate(m, "Raw")
	if err != nil || !strings.Contains(flow, "GetID(") {
		t.Fatalf("lost explicit action: %v", err)
	}
}
func customID() uuid.UUID  { return anotherID() }
func anotherID() uuid.UUID { return uuid.UUID{1} }

func TestOverrideStoredUUID(t *testing.T) {
	run := func(b *box) {
		f := uuid.Nil
		if !b.reverse {
			f = customID
		}
		b.ok = f() == (uuid.UUID{1})
	}
	b := fresh()
	run(b)
	if !b.ok {
		t.Fatal("Go did not call the override")
	}
	s := scenariotest.One(fresh, run, "Override", observed)
	s.FollowLibrarySource = true
	s.Verify(t, "")
	s.Rules["Override"] = opposite
	s.ExpectViolation(t, "", "Override")
}

func TestClockOutsideLeafShape(t *testing.T) {
	run := func(b *box) { b.ok = !time.Now().IsZero() }
	b := fresh()
	run(b)
	if !b.ok {
		t.Fatal("Go returned the zero time")
	}
	s := scenariotest.One(fresh, run, "Clock", observed)
	s.FollowLibrarySource = true
	s.Verify(t, "")
	s.Rules["Clock"] = opposite
	s.ExpectViolation(t, "", "Clock")

	// The nonzero clock token is still an approximation.
	s.Actors["a"] = func(b *box) { b.ok = library.Two() == 2 && !time.Now().IsZero() }
	if err := s.Check(t.Context(), ""); err == nil || !strings.Contains(err.Error(), "cannot combine") {
		t.Fatalf("want mixed clock refusal, got %v", err)
	}
}

func TestImportedOrigins(t *testing.T) {
	for name, run := range map[string]func(*box){
		"error":  func(b *box) { b.ok = library.Two() == 2 && library.StartupErr != nil },
		"reader": func(b *box) { b.ok = library.Two() == 2 && library.StartupReader != nil },
	} {
		t.Run(name, func(t *testing.T) {
			b := fresh()
			run(b)
			if b.ok {
				t.Fatal("Go did not return nil")
			}
			s := scenariotest.One(fresh, run, "Nil", opposite)
			s.FollowLibrarySource = true
			if err := s.Check(t.Context(), ""); err == nil || !strings.Contains(err.Error(), "cannot combine") {
				t.Errorf("want mixing refusal, got %v", err)
			}
		})
	}
	run := func(b *box) { b.ok = library.Two() == 2 && context.Canceled != nil }
	b := fresh()
	run(b)
	if !b.ok {
		t.Fatal("Go lost the sentinel")
	}
	s := scenariotest.One(fresh, run, "Known", observed)
	s.FollowLibrarySource = true
	s.Verify(t, "")
	s.Rules["Known"] = opposite
	s.ExpectViolation(t, "", "Known")
}

// Both arguments are a client.Item. Only the import path tells them apart.
func TestInstanceOwners(t *testing.T) {
	run := func(b *box) {
		b.ok = library.Same(left.Item{N: 1}, left.Item{N: 1}) && !library.Same(right.Item{N: 1}, right.Item{N: 2})
	}
	b := fresh()
	run(b)
	if !b.ok {
		t.Fatal("unexpected Go comparison")
	}
	s := scenariotest.One(fresh, run, "Owners", observed)
	yes := func(left.Item, left.Item) bool { return true }
	no := func(right.Item, right.Item) bool { return false }
	s.Stubs = map[string]any{"library.Same[client.Item]": yes}
	scenariotest.Refused(t, s, "names more than one instance")
	const path = "go.kenn.io/go2tla/internal/scenarios/boundary/testdata/"
	s.Stubs = map[string]any{"library.Same[" + path + "left.Item]": yes, "library.Same[" + path + "right.Item]": no}
	s.Verify(t, "")
	s.Stubs["library.Same["+path+"right.Item]"] = func(right.Item, right.Item) bool { return true }
	s.ExpectViolation(t, "", "Owners")
}

func TestReceiverOwners(t *testing.T) {
	run := func(b *box) {
		b.ok = library.Hold(left.Item{N: 1}).Get() != (left.Item{}) && library.Hold(right.Item{}).Get() == (right.Item{})
	}
	b := fresh()
	run(b)
	if !b.ok {
		t.Fatal("Go lost what the slots hold")
	}
	s := scenariotest.One(fresh, run, "Slots", observed)
	const path = "go.kenn.io/go2tla/internal/scenarios/boundary/testdata/"
	one := func(*library.Slot[left.Item]) left.Item { return left.Item{N: 1} }
	s.Stubs = map[string]any{
		"library.Slot[" + path + "left.Item].Get":  one,
		"library.Slot[" + path + "right.Item].Get": func(*library.Slot[right.Item]) right.Item { return right.Item{} },
	}
	s.Verify(t, "")
	s.Stubs["library.Slot["+path+"right.Item].Get"] = func(*library.Slot[right.Item]) right.Item { return right.Item{N: 1} }
	s.ExpectViolation(t, "", "Slots")
	// Both the package that declares the method and the argument can be
	// spelled out, and several arguments are apart as Go prints them.
	s.Stubs = map[string]any{
		path + "library.Slot[" + path + "left.Item].Get":  one,
		path + "library.Slot[" + path + "right.Item].Get": func(*library.Slot[right.Item]) right.Item { return right.Item{} },
	}
	s.Verify(t, "")
	pair := scenariotest.One(fresh, func(b *box) { b.ok = library.Join(left.Item{N: 1}, 2).Key() == left.Item{N: 1} }, "Pairs", observed)
	pair.Stubs = map[string]any{"library.Pair[" + path + "left.Item, int].Key": func(*library.Pair[left.Item, int]) left.Item { return left.Item{N: 1} }}
	pair.Verify(t, "")
	pair.Stubs = map[string]any{"library.Pair[" + path + "left.Item, int].Key": func(*library.Pair[left.Item, int]) left.Item { return left.Item{} }}
	pair.ExpectViolation(t, "", "Pairs")
	s.Stubs = map[string]any{"library.Slot[client.Item].Get": one}
	scenariotest.Refused(t, s, "names more than one instance")
}

// held calls the method of whichever slot it is given.
func held[T any](s *library.Slot[T]) T { return s.Get() }

// Generic code calls the method on two instances whose arguments are both a
// client.Item. A name that could mean either is refused with the name of
// each, also where the scenario calls one of them only, and each stub runs
// for its own instance.
func TestReceiverOwnersInGenericCode(t *testing.T) {
	const slot = "library.Slot[go.kenn.io/go2tla/internal/scenarios/boundary/testdata/"
	leftOne := func(*library.Slot[left.Item]) left.Item { return left.Item{N: 1} }
	rightOne := func(*library.Slot[right.Item]) right.Item { return right.Item{N: 1} }
	rightTwo := func(*library.Slot[right.Item]) right.Item { return right.Item{N: 2} }
	both := func(b *box) {
		b.ok = held(library.Hold(left.Item{N: 1})) == left.Item{N: 1} && held(library.Hold(right.Item{N: 2})) == right.Item{N: 2}
	}
	single := func(b *box) { b.ok = held(library.Hold(right.Item{N: 2})) == right.Item{N: 2} }
	for name, run := range map[string]func(*box){"both": both, "one": single} {
		t.Run(name, func(t *testing.T) {
			b := fresh()
			run(b)
			if !b.ok {
				t.Fatal("Go lost what the slots hold")
			}
			s := scenariotest.One(fresh, run, "Slots", observed)
			s.Stubs = map[string]any{"library.Slot[client.Item].Get": rightTwo}
			scenariotest.Refused(t, s, `"`+slot+`left.Item].Get" and "`+slot+`right.Item].Get"`)
			s.Stubs = map[string]any{slot + "left.Item].Get": leftOne, slot + "right.Item].Get": rightTwo}
			s.Verify(t, "")
			s.Stubs[slot+"right.Item].Get"] = rightOne
			s.ExpectViolation(t, "", "Slots")
			// The other instance's stub does not stand in for this one.
			delete(s.Stubs, slot+"right.Item].Get")
			scenariotest.Refused(t, s, "no stub matches "+slot+"right.Item].Get")
			s.Stubs = map[string]any{slot + "left.Item].Get": leftOne, slot + "right.Item].Get": leftOne}
			scenariotest.Refused(t, s, "must take (*library.Slot["+strings.TrimPrefix(slot, "library.Slot[")+"right.Item])")
		})
	}
}
