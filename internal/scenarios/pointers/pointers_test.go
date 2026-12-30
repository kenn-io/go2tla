package pointers

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func two(b *box) bool    { return !modelcheck.Done("a") || b.n == 2 }
func marked(b *box) bool { return !modelcheck.Done("a") || b.n == 1 }
func failed(b *box) bool { return !modelcheck.Done("a") || b.ok }

// A pointer to a slice, a map or an error of a local is a cell the local
// lives in, so a function of the package that writes through it writes the
// local. Each rule holds where Go ends as it says, and fails on a control
// that Go ends otherwise.
func TestAPointerToAValueThatIsNotAStruct(t *testing.T) {
	scenariotest.RulesAsGo(t, fresh, "AsGo", map[string]scenariotest.RuleCase[*box]{
		"a slice":                             {(*box).pushed, (*box).pushedOnce, two, func(b *box) bool { return b.n == 2 }},
		"a map":                               {(*box).marked, (*box).markedOther, marked, func(b *box) bool { return b.n == 1 }},
		"an error":                            {(*box).failed, (*box).notFailed, failed, func(b *box) bool { return b.ok }},
		"an error that is a named result":     {(*box).callNamed, (*box).notFailed, failed, func(b *box) bool { return b.ok }},
		"a value method through an interface": {(*box).measured, (*box).measuredOne, two, func(b *box) bool { return b.n == 2 }},
	})
}

func drained(b *box) bool { return !modelcheck.Done("a") || !modelcheck.Done("b") || b.n == 0 }

// The address of a field given to a function of the package is that field:
// two callers that pop under the lock empty the queue, and two that read
// it before they lock leave an element.
func TestTheAddressOfAField(t *testing.T) {
	scenariotest.Pair(fresh, (*box).take, "Drained", drained).Verify(t, "")
	scenariotest.Pair(fresh, (*box).takeRacy, "Drained", drained).ExpectViolation(t, "", "Drained")
}

// A method of another package that writes through a pointer to a slice is
// refused.
func TestAWriteThroughAPointerToASliceIsRefused(t *testing.T) {
	scenariotest.Refused(t, scenariotest.One(fresh, (*box).swapped, "Any", func(b *box) bool { return true }),
		"p.Swap (sort.IntSlice.Swap) is outside the package the check reads, and is called on p")
}

func reporting(run func(*reporter)) modelcheck.Scenario[*reporter] {
	return scenariotest.One(newReporter, run, "OK", func(r *reporter) bool { return !r.done || r.ok })
}

// new of a struct type makes an object that holds its zero value, and new
// of a struct value one that holds a copy of it.
func TestNewOfAStruct(t *testing.T) {
	r, c := newReporter(), newReporter()
	r.keep()
	c.keepControl()
	if !r.ok || c.ok {
		t.Fatalf("Go gives %v and %v", r.ok, c.ok)
	}
	reporting((*reporter).keep).Verify(t, "")
	reporting((*reporter).keepControl).ExpectViolation(t, "", "OK")
	// A struct with no name, as &struct{...}{} makes one.
	r, c = newReporter(), newReporter()
	r.anonymous()
	c.anonymousControl()
	if !r.ok || c.ok {
		t.Fatalf("Go gives %v and %v", r.ok, c.ok)
	}
	reporting((*reporter).anonymous).Verify(t, "")
	reporting((*reporter).anonymousControl).ExpectViolation(t, "", "OK")
}
