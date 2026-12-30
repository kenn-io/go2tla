package anonstructs

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func found(b *box) bool  { return !modelcheck.Done("a") || b.ok }
func summed(b *box) bool { return !modelcheck.Done("a") || b.n == 3 }

// struct{}{} is a value of a set, and &struct{...}{...} is an object whose
// fields are read and written. Each rule holds where Go ends as it says,
// and fails on a control that Go ends otherwise.
func TestAStructWithNoName(t *testing.T) {
	scenariotest.RulesAsGo(t, fresh, "AsGo", map[string]scenariotest.RuleCase[*box]{
		"a value in a set":      {(*box).mark, (*box).markControl, found, func(b *box) bool { return b.ok }},
		"a pointer with fields": {(*box).pair, (*box).pairControl, summed, func(b *box) bool { return b.n == 3 }},
	})
}

func notFound(b *box) bool { return !modelcheck.Done("a") || !b.ok }

// &struct{}{} given to a decoder that drops what it reads is read, and
// the decoder's error is made up, so the check reaches both ends.
func TestAValueGivenToADecoder(t *testing.T) {
	b := fresh()
	b.single()
	if b.ok {
		t.Fatal("Go finds a second value, and the fixture is written for an error that is not io.EOF")
	}
	scenariotest.Breaks(t, fresh, (*box).single, "Found", found)
	scenariotest.Breaks(t, fresh, (*box).single, "NotFound", notFound)
}

// Two pointers to values with no size, which Go may find equal or not, are
// refused where the package holds them, and where a call other than a
// decoder gets them, as fmt's %p does.
func TestPointersWithNoSizeAreRefused(t *testing.T) {
	for _, run := range []func(*box){(*box).compared, (*box).printed} {
		scenariotest.Refused(t, scenariotest.One(fresh, run, "Any", func(b *box) bool { return true }),
			"&struct{}{} makes a value with no size")
	}
}

func filled(e *envelope) bool {
	return !e.done || e.ok && e.text == `*struct { ID int "json:\"id\""; Name string }`
}

func enveloped(run func(*envelope)) modelcheck.Scenario[*envelope] {
	return scenariotest.One(newEnvelope, run, "Filled", filled)
}

// A struct with no name goes in an interface as the type %T prints, so a
// type assertion, %T and == read as Go does.
func TestAStructWithNoNameInAnInterface(t *testing.T) {
	e, c := newEnvelope(), newEnvelope()
	e.fill()
	c.fillControl()
	if !filled(e) || c.ok {
		t.Fatalf("Go gives %q %v and %v", e.text, e.ok, c.ok)
	}
	enveloped((*envelope).fill).Verify(t, "")
	enveloped((*envelope).fillControl).ExpectViolation(t, "", "Filled")
}

func emptyNil(e *envelope) bool { return !e.done || e.ok && e.text == "*struct {}" }

// A nil *struct{} in an interface holds *struct{}, also after errors.New
// has made an error, whose type the model keeps by name.
func TestANilPointerToAnEmptyStructInAnInterface(t *testing.T) {
	e, c := newEnvelope(), newEnvelope()
	e.nilEmpty()
	c.nilEmptyControl()
	if !emptyNil(e) || c.ok {
		t.Fatalf("Go gives %q %v and %v", e.text, e.ok, c.ok)
	}
	scenariotest.Verify(t, newEnvelope, (*envelope).nilEmpty, "Empty", emptyNil)
	scenariotest.Breaks(t, newEnvelope, (*envelope).nilEmptyControl, "Empty", emptyNil)
}

// A struct with no name that promotes a method of the package is refused
// in an interface, since a call on the interface would run it.
func TestAStructWithNoNameThatPromotesAMethodIsRefused(t *testing.T) {
	scenariotest.Refused(t, enveloped((*envelope).promoted),
		"a struct with no name that promotes bump, a method of the package")
	// A value of it promotes no method with a pointer receiver, so it goes
	// in.
	if _, err := enveloped((*envelope).valueOfTally).Generate("X"); err != nil {
		t.Errorf("a struct value that promotes no method is refused: %v", err)
	}
}

func decodeEnds(h *handler) bool  { return !h.done || h.ok }
func decodeFails(h *handler) bool { return !h.done || !h.ok }

// The address of a local struct with no name given to a decoder, as a
// request body is, is read: the decoder follows the outside call policy,
// so it may fail and may not.
func TestTheAddressOfALocalStructWithNoNameGoesToADecoder(t *testing.T) {
	scenariotest.Breaks(t, newHandler, (*handler).decoded, "Ends", decodeEnds)
	scenariotest.Breaks(t, newHandler, (*handler).decoded, "Fails", decodeFails)
}
