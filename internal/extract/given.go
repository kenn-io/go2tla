package extract

import (
	"go/ast"
	"go/types"
	"slices"
	"strings"

	"go.kenn.io/go2tla/internal/tla"
)

// giving says which objects a call the policy stands in for gives. A result
// or a decoder's target may stay nil, and then Go makes no object, so a rule
// over modelcheck.All must not see one. The model therefore chooses first and
// makes the object only where the choice says so.
type giving struct {
	// chosen is the condition under which the call gives the object being
	// made, or "" where none is being made.
	chosen string
	// offers holds that condition for each value made so.
	offers map[string]string
}

// mayGive gives the value made makes for a call that gives it or nil. The
// call can give it only where able holds, or anywhere where able is "". The
// outcomes of the call must then be written with agreeing.
func (l *lowerer) mayGive(call *ast.CallExpr, able string, made func() string) string {
	if l.giving.chosen != "" {
		// A part of what the call gives, as a slice in a map.
		return made()
	}
	gives, next := l.local("gives", types.Typ[types.Bool]), l.next()
	not := "[s EXCEPT " + write(gives) + " = FALSE, !.pc = " + next + "]"
	choice := "{[s EXCEPT " + write(gives) + " = TRUE, !.pc = " + next + "], " + not + "}"
	if able != "" {
		choice = tla.If(able, choice, "{"+not+"}")
	}
	l.emit(call.Pos(), choice)
	l.giving.chosen = read(gives)
	value := made()
	if l.giving.offers == nil {
		l.giving.offers = map[string]string{}
	}
	l.giving.offers[value] = l.giving.chosen
	l.giving.chosen = ""
	return value
}

// An outcome is a state after a call, and the values the call gives in it.
type outcome struct {
	state string
	gives []string
}

// agreeing gives the outcomes as a set, without those that differ from what
// was chosen for one of the offered values.
func (l *lowerer) agreeing(offered []string, outcomes []outcome) string {
	for i, value := range offered {
		chosen, ok := l.giving.offers[value]
		if !ok {
			continue
		}
		var with, without []outcome
		for _, o := range outcomes {
			if slices.Contains(o.gives, value) {
				with = append(with, o)
			} else {
				without = append(without, o)
			}
		}
		return "(" + tla.If(chosen, l.agreeing(offered[i+1:], with), l.agreeing(offered[i+1:], without)) + ")"
	}
	states := make([]string, len(outcomes))
	for i, o := range outcomes {
		states[i] = o.state
	}
	return "{" + strings.Join(states, ", ") + "}"
}
