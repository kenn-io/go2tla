package desk

import (
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

// A step that ends another caller's wait says whether that one sends or
// receives, and names a case only of a select that has several.
func TestAWaitEndsWithWhatTheCallerWaitedFor(t *testing.T) {
	for name, test := range map[string]struct {
		first, second func(*Pipe)
		setup         func() *Pipe
		want          string
	}{
		"a send that a select takes":          {(*Pipe).Send, (*Pipe).Take, newPipe, "Ann's wait is over: its send of 5 went through\n"},
		"a send on a channel called selected": {(*Pipe).SendSelected, (*Pipe).Take, newPipe, "Ann's wait is over: its send of 5 went through\n"},
		"a select that gets a number":         {(*Pipe).Take, (*Pipe).Send, newPipe, "Ann's wait is over: it receives 5, case 2 of its select\n"},
		"a select with one case":              {(*Pipe).TakeRight, (*Pipe).Send, newPipe, "Ann's wait is over: it receives 5\n"},
		"a select with a nil channel":         {(*Pipe).Take, (*Pipe).Send, halfPipe, "Ann's wait is over: it receives 5, case 2 of its select\n"},
		"a receive":                           {(*Pipe).Wait, (*Pipe).Send, newPipe, "Ann's wait is over: it receives 5\n"},
	} {
		t.Run(name, func(t *testing.T) {
			// Bob goes first in some orders, and then it is he who waits.
			var texts []string
			for _, rule := range []func(*Pipe) bool{annDone, bobDone} {
				v := scenariotest.Printed(t, go2tla.Scenario[*Pipe]{
					Setup: test.setup, Actors: map[string]func(*Pipe){"Ann": test.first, "Bob": test.second}, Rules: map[string]func(*Pipe) bool{"Rule": rule},
				}, "Rule")
				texts = append(texts, strings.Join(v.Steps, "\n"))
			}
			if text := strings.Join(texts, "\n") + "\n"; !strings.Contains(text, test.want) || strings.Contains(text, "woken with") {
				t.Errorf("the text has no %q:\n%s", test.want, text)
			}
		})
	}
}

func annDone(*Pipe) bool { return !go2tla.Done("Ann") }
func bobDone(*Pipe) bool { return !go2tla.Done("Bob") }
