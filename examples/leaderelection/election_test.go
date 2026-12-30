package leaderelection

import (
	"fmt"
	"strings"
	"testing"

	"go.kenn.io/go2tla"
)

func newElection() *election { return &election{} }

// noSplitBrain is the rule that two candidates never both believe they
// lead the same term.
func noSplitBrain(e *election) bool {
	for _, a := range modelcheck.All[*candidate]() {
		for _, b := range modelcheck.All[*candidate]() {
			if a != b && a.leading && b.leading && a.term == b.term {
				return false
			}
		}
	}
	return true
}

// someoneLeads is the rule that once every candidate has campaigned, one
// of them leads. Without it, an election nobody wins would pass
// noSplitBrain.
func someoneLeads(e *election) bool {
	if !(modelcheck.Done("a") && modelcheck.Done("b") && modelcheck.Done("c")) {
		return true
	}
	for _, c := range modelcheck.All[*candidate]() {
		if c.leading {
			return true
		}
	}
	return false
}

// rules are the rules every check of the election is held to.
var rules = map[string]func(*election) bool{
	"NoSplitBrain": noSplitBrain,
	"SomeoneLeads": someoneLeads,
}

// Three candidates campaign on one election, each in its own goroutine. The
// checker tries every order of their steps.
func TestNoSplitBrain(t *testing.T) {
	modelcheck.Scenario[*election]{
		Setup: newElection,
		Actors: map[string]func(*election){
			"a": func(e *election) { newCandidate("a", e).campaign() },
			"b": func(e *election) { newCandidate("b", e).campaign() },
			"c": func(e *election) { newCandidate("c", e).campaign() },
		},
		Rules: rules,
	}.Verify(t, "")
}

// claimAnyway takes term next for id, under the lock, whatever the term is
// now.
func (e *election) claimAnyway(next int, id string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.term = next
	e.leader = id
}

// campaignWithoutRecheck is campaign without the second look at the term: it
// claims the term it decided on, whatever happened since it read the record.
func (c *candidate) campaignWithoutRecheck() {
	e := c.election
	term, leader := e.read()
	if leader != "" {
		return
	}
	next := term + 1
	e.claimAnyway(next, c.id)
	c.leading = true
	c.term = next
}

// Control: without the re-check, two candidates that read the record before
// either claims it both win the same term.
func TestSplitBrainWithoutRecheck(t *testing.T) {
	failure := modelcheck.Scenario[*election]{
		Setup: newElection,
		Actors: map[string]func(*election){
			"a": func(e *election) { newCandidate("a", e).campaignWithoutRecheck() },
			"b": func(e *election) { newCandidate("b", e).campaignWithoutRecheck() },
			"c": func(e *election) { newCandidate("c", e).campaignWithoutRecheck() },
		},
		Rules: rules,
	}.ExpectViolation(t, "", "NoSplitBrain")
	logSteps(t, failure)
}

// campaignWrongTerm re-checks the term it wants instead of the one it read,
// so its claim never succeeds and nobody leads.
func (c *candidate) campaignWrongTerm() {
	e := c.election
	term, leader := e.read()
	if leader != "" {
		return
	}
	next := term + 1
	if e.claim(next, next, c.id) {
		c.leading = true
		c.term = next
	}
}

// Control for SomeoneLeads: an election nobody wins has no split brain, and
// the second rule is what keeps such an election from passing.
func TestNobodyLeadsFailsSomeoneLeads(t *testing.T) {
	failure := modelcheck.Scenario[*election]{
		Setup: newElection,
		Actors: map[string]func(*election){
			"a": func(e *election) { newCandidate("a", e).campaignWrongTerm() },
			"b": func(e *election) { newCandidate("b", e).campaignWrongTerm() },
			"c": func(e *election) { newCandidate("c", e).campaignWrongTerm() },
		},
		Rules: rules,
	}.ExpectViolation(t, "", "SomeoneLeads")
	logSteps(t, failure)
}

// logSteps logs a counterexample one step to a line, without the variables
// each step changed, and then the objects of the final state.
func logSteps(t *testing.T, failure *modelcheck.Violation) {
	t.Helper()
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s violated after %d steps", failure.Status, failure.Name, len(failure.Steps)-1)
	for i, step := range failure.Steps {
		step, _, _ = strings.Cut(step, "  [")
		fmt.Fprintf(&b, "\n%4d  %s", i, step)
	}
	fmt.Fprintf(&b, "\nfinal goHeap: %s", failure.State["goHeap"])
	t.Log(b.String())
}
