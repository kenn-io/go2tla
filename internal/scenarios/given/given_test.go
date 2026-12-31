package given

import (
	"strconv"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func check(run func(*box), name string, rule func(*box) bool) go2tla.Scenario[*box] {
	s := scenariotest.Actor(fresh, run)
	s.Rules = map[string]func(*box) bool{name: rule}
	return s
}

// listed says that a run that is done has made a node, and unlisted that
// one that was given none has made none.
func listed(b *box) bool {
	for _, n := range go2tla.All[*node]() {
		if n.N != 0 {
			return true
		}
	}
	return !b.done
}

func unlisted(b *box) bool {
	for _, n := range go2tla.All[*node]() {
		if b.none && n.N != 0 {
			return false
		}
	}
	return true
}

func given(b *box) bool { return !b.done || b.none }

// goGivesNone runs the function in Go, where the library gives nil.
func goGivesNone(t *testing.T, run func(*box)) {
	t.Helper()
	b := fresh()
	run(b)
	if !b.done || !b.none {
		t.Fatalf("Go ends with none %v, done %v", b.none, b.done)
	}
}

// A rule lists no node where the library gave none, and lists the one it
// gave where it did.
func TestARuleListsOnlyWhatALibraryGave(t *testing.T) {
	for name, run := range map[string]func(*box){
		"decoded": (*box).decodeNode, "dropped": (*box).dropNode, "pointer": (*box).getNode, "comma ok": (*box).findNode,
		"error": (*box).readNode, "none": (*box).noNode,
	} {
		t.Run(name, func(t *testing.T) {
			goGivesNone(t, run)
			check(run, "Listed", listed).ExpectViolation(t, "Listed")
			check(run, "Unlisted", unlisted).Verify(t)
			if name != "none" {
				check(run, "None", given).ExpectViolation(t, "None")
			}
		})
	}
	// A node the code makes itself is listed.
	check((*box).ownNode, "Listed", listed).Verify(t)
}

// Where a call gives nil, the heap holds only the objects of the code, whatever
// kind of object the call may give. Where it gives one, the heap holds that too.
func TestACallThatGivesNilLeavesNothingInTheHeap(t *testing.T) {
	for _, form := range []struct {
		name string
		run  func(*box)
		// own is how many objects the code makes itself: the box, and each
		// variable whose address it takes.
		own int
	}{
		{"struct", (*box).row, 1},
		{"slice", (*box).numbers, 1},
		{"map", (*box).table, 1},
		{"map of slices", (*box).lists, 1},
		{"number", (*box).level, 1},
		{"two slices", (*box).spans, 1},
		{"method of an interface", (*box).next, 1},
		{"decoded struct", (*box).decodeRow, 2},
		{"decoded map", (*box).decodeTable, 2},
		{"decoded map in an any", (*box).decodeTableBehindAny, 2},
		{"two pointers scanned", (*box).scan, 3},
	} {
		t.Run(form.name, func(t *testing.T) {
			goGivesNone(t, form.run)
			own := strconv.Itoa(form.own)
			rule := func(name, body string) string {
				return scenariotest.Contract(t, name, "EXTENDS GoData, FiniteSets\nBox == goHeap[goRoot]\n"+
					"Objects == Cardinality(DOMAIN goHeap \\ {\"goClock\"})\n"+name+" == Box.done => "+body+"\n", "INVARIANT "+name)
			}
			s := scenariotest.Actor(fresh, form.run)
			scenariotest.WithContract(s, rule("Nothing", "(Box.none <=> Objects = "+own+")")).Verify(t)
			scenariotest.WithContract(s, rule("Never", "(Objects = "+own+")")).ExpectViolation(t, "Never")
			scenariotest.WithContract(s, rule("Always", "(Objects # "+own+")")).ExpectViolation(t, "Always")
		})
	}
}

// A slice a call did not give is a nil slice in the model, as the one the
// call gives is a slice. The checker cannot compare two states of which one
// holds the nil of a pointer there.
func TestASliceACallDidNotGiveIsANilSlice(t *testing.T) {
	b := fresh()
	b.both()
	if !b.done || b.size != 0 {
		t.Fatalf("Go gives %d, done %v", b.size, b.done)
	}
	check((*box).both, "Sized", func(b *box) bool { return b.size == 0 || b.size == 1 || b.size == 2 }).Verify(t)
	check((*box).both, "Empty", func(b *box) bool { return b.size == 0 }).ExpectViolation(t, "Empty")
	check((*box).both, "NotBoth", func(b *box) bool { return b.size != 2 }).ExpectViolation(t, "NotBoth")
}

// A helper that takes an any chooses whether a map is given only for the
// type the any holds. A choice for each map type its callers give would
// double the states of the step for each: ten types make 1,024, which is past
// the 1,000 one step may be in, and the check would end.
func TestAHelperChoosesForTheTypeItHolds(t *testing.T) {
	zero := func(b *box) bool { return b.size == 0 }
	check((*box).nodeOfTen, "Sized", func(b *box) bool { return b.size == 0 || b.size == -1 }).Verify(t)
	check((*box).nodeOfTen, "Zero", zero).ExpectViolation(t, "Zero")
	// The map the any holds stays nil or takes one entry.
	check((*box).mapOfTen, "Sized", func(b *box) bool { return b.size == 0 || b.size == 1 }).Verify(t)
	check((*box).mapOfTen, "Zero", zero).ExpectViolation(t, "Zero")
}
