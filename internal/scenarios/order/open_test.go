package order

import (
	"fmt"
	"strings"
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

// Go may read what a call runs, or is made on, before the call in an argument
// or after it. The check reads only the forms whose order is known.
func TestACalleeOfAnOpenOrderIsRefused(t *testing.T) {
	for name, run := range map[string]func(*hooked){
		"element replaced":                    (*hooked).takenCalled,
		"element replaced, deferred":          (*hooked).takenDeferred,
		"element out of range":                (*hooked).outOfRangeCalled,
		"element out of range deferred":       (*hooked).outOfRangeDeferred,
		"interface installed":                 (*hooked).installedCalled,
		"interface installed, deferred":       (*hooked).installedDeferred,
		"field":                               (*hooked).fieldCalled,
		"field, deferred":                     (*hooked).fieldDeferred,
		"field, started":                      (*hooked).fieldStarted,
		"behind a pointer":                    (*hooked).pointerCalled,
		"behind a pointer, deferred":          (*hooked).pointerDeferred,
		"field of nil":                        (*hooked).noBaseCalled,
		"interface of nil, deferred":          (*hooked).noBaseInterface,
		"last element":                        (*hooked).lastCalled,
		"last element, deferred":              (*hooked).lastDeferred,
		"part of a slice":                     (*hooked).partCalled,
		"part of a slice, deferred":           (*hooked).partDeferred,
		"part of no slice":                    (*hooked).noPartCalled,
		"map literal":                         (*hooked).litCalled,
		"map literal, deferred":               (*hooked).litDeferred,
		"concrete, part of a slice":           (*hooked).otherPart,
		"concrete, part of a slice, deferred": (*hooked).otherPartDeferred,
		"concrete, last element":              (*hooked).lastOther,
	} {
		t.Run(name, func(t *testing.T) {
			check := scenariotest.Actor(filled, run)
			check.Rules = map[string]func(*hooked) bool{"Any": func(*hooked) bool { return true }}
			_, err := check.Generate("X")
			if err == nil || !strings.Contains(err.Error(), "Go does not fix whether it reads") || !strings.Contains(err.Error(), "or the argument, in a variable first") {
				t.Errorf("want a refusal that says what to put in a variable, got: %v", err)
			}
		})
	}
}

func TestACalleeOfOneOrderReadsAsGo(t *testing.T) {
	scenariotest.AsGo(t, filled, map[string]func(*hooked){
		"element":                       (*hooked).replacedCalled,
		"element, deferred":             (*hooked).replacedDeferred,
		"slice replaced":                (*hooked).resetCalled,
		"slice replaced, deferred":      (*hooked).resetDeferred,
		"concrete, by a call":           (*hooked).otherByCall,
		"part of a slice in a variable": (*hooked).partFirst,
		"callee in a variable":          (*hooked).foundFirst,
		"callee in a variable, defer":   (*hooked).foundFirstDeferred,
		"pointer read first":            (*hooked).pointerFirst,
		"argument in a variable":        (*hooked).argumentFirst,
		"no call in the argument":       (*hooked).noCallInArgument,
	}, func(b *hooked) string { return fmt.Sprintf("Box.trace = %d /\\ Box.sent = %d", b.trace, b.sent) })
}
