package order

import (
	"fmt"
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

// The calls that find the function run before the ones that give the
// argument, also in a defer and a go statement.
func TestTheFunctionIsFoundBeforeTheArgument(t *testing.T) {
	scenariotest.AsGo(t, newCaller, map[string]func(*caller){
		"changed element, called":    (*caller).changedElementCalled,
		"changed element, deferred":  (*caller).changedElementDeferred,
		"result called":              (*caller).resultCalled,
		"result deferred":            (*caller).resultDeferred,
		"method called":              (*caller).methodCalled,
		"method deferred":            (*caller).methodDeferred,
		"method started":             (*caller).methodStarted,
		"interface called":           (*caller).ifaceCalled,
		"interface deferred":         (*caller).ifaceDeferred,
		"changed, called":            (*caller).changedCalled,
		"changed, deferred":          (*caller).changedDeferred,
		"slice made":                 (*caller).madeCalled,
		"slice made, interface":      (*caller).madeThroughInterface,
		"slice made, deferred":       (*caller).madeDeferred,
		"nested called":              (*caller).nestedCalled,
		"nested deferred":            (*caller).nestedDeferred,
		"field of a result deferred": (*caller).selfDeferred,
		"method value called":        (*caller).valueCalled,
		"method value deferred":      (*caller).valueDeferred,
		"method value kept":          (*caller).valueKept,
		"atomic called":              (*caller).atomicCalled,
		"atomic deferred":            (*caller).atomicDeferred,
		"atomic address called":      (*caller).addressCalled,
		"atomic address deferred":    (*caller).addressDeferred,
		"wait group deferred":        (*caller).groupDeferred,
		"nil interface deferred":     (*caller).deferNilIface,
		"nil context deferred":       (*caller).deferNilContext,
		"nil pointer deferred":       (*caller).deferNilPointer,
		"nil pointer in interface":   (*caller).deferPointerInIface,
	}, func(c *caller) string { return fmt.Sprintf("Box.trace = %d", c.trace) })
}

// Where finding the function and the argument would each stop the program,
// the model stops with the message Go stops with.
func TestWhichOfTwoStopsComesFirst(t *testing.T) {
	for name, run := range map[string]func(*caller){
		"element called":        (*caller).bothStopCalled,
		"element deferred":      (*caller).bothStopDeferred,
		"field called":          (*caller).nilFieldCalled,
		"field deferred":        (*caller).nilFieldDeferred,
		"method called":         (*caller).nilMethodCalled,
		"method deferred":       (*caller).nilMethodDeferred,
		"interface called":      (*caller).nilIfaceCalled,
		"interface deferred":    (*caller).nilIfaceDeferred,
		"slice made, called":    (*caller).nilMadeCalled,
		"slice made, deferred":  (*caller).nilMadeDeferred,
		"slice made, interface": (*caller).nilIfaceMadeCalled,
		"slice made, nil field": (*caller).otherMadeCalled,
		"context called":        (*caller).nilContextCalled,
		"context deferred":      (*caller).nilContextDeferred,
	} {
		t.Run(name, func(t *testing.T) {
			want := func() (stopped any) {
				defer func() { stopped = recover() }()
				run(newCaller())
				return nil
			}()
			t.Logf("Go stops with %v", want)
			check := go2tla.Scenario[*caller]{Setup: newCaller, Actors: map[string]func(*caller){"A": run}}
			stopped := scenariotest.Panic(t, scenariotest.WithContract(check, scenariotest.Contract(t, "Holds", "EXTENDS GoData\nHolds == TRUE\n", "INVARIANT Holds")))
			if got := stopped.State["fatal error"]; want == nil || !strings.HasPrefix(got, fmt.Sprintf("panic: %v", want)) {
				t.Errorf("want Go's %v, got %q", want, got)
			}
		})
	}
}

// A nil function stops the program where the deferred call runs, after the
// rest of the body. A check does not follow a recover from that, so the test
// reads what the body left when the program stopped.
func TestANilDeferredFunctionStopsTheProgramAtTheEnd(t *testing.T) {
	c := newCaller()
	stopped := func() (stopped any) {
		defer func() { stopped = recover() }()
		c.deferNilFunc()
		return nil
	}()
	if stopped == nil || c.trace != 25 {
		t.Fatalf("Go stops with %v, and the trace is %d", stopped, c.trace)
	}
	check := go2tla.Scenario[*caller]{Setup: newCaller, Actors: map[string]func(*caller){"A": (*caller).deferNilFunc}}
	got := scenariotest.Panic(t, scenariotest.WithContract(check, scenariotest.Contract(t, "Holds", "EXTENDS GoData\nHolds == TRUE\n", "INVARIANT Holds")))
	if !strings.Contains(fmt.Sprint(got.State), "trace |-> 25") {
		t.Errorf("want the trace at 25, got %v", got.State)
	}
}
