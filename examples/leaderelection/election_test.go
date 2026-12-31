package leaderelection

import (
	"testing"

	"go.kenn.io/go2tla"
)

func newElection() *election { return &election{} }

// noSplitBrain is the rule that two candidates never both believe they
// lead the same term.
func noSplitBrain(e *election) bool {
	for _, a := range go2tla.All[*candidate]() {
		for _, b := range go2tla.All[*candidate]() {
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
	if !(go2tla.Done("a") && go2tla.Done("b") && go2tla.Done("c")) {
		return true
	}
	for _, c := range go2tla.All[*candidate]() {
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
	go2tla.Scenario[*election]{
		Setup: newElection,
		Actors: map[string]func(*election){
			"a": func(e *election) { newCandidate("a", e).campaign() },
			"b": func(e *election) { newCandidate("b", e).campaign() },
			"c": func(e *election) { newCandidate("c", e).campaign() },
		},
		Rules: rules,
	}.Verify(t)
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
	failure := go2tla.Scenario[*election]{
		Setup: newElection,
		Actors: map[string]func(*election){
			"a": func(e *election) { newCandidate("a", e).campaignWithoutRecheck() },
			"b": func(e *election) { newCandidate("b", e).campaignWithoutRecheck() },
			"c": func(e *election) { newCandidate("c", e).campaignWithoutRecheck() },
		},
		Rules: rules,
	}.ExpectViolation(t, "NoSplitBrain")
	t.Log(failure)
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
	failure := go2tla.Scenario[*election]{
		Setup: newElection,
		Actors: map[string]func(*election){
			"a": func(e *election) { newCandidate("a", e).campaignWrongTerm() },
			"b": func(e *election) { newCandidate("b", e).campaignWrongTerm() },
			"c": func(e *election) { newCandidate("c", e).campaignWrongTerm() },
		},
		Rules: rules,
	}.ExpectViolation(t, "SomeoneLeads")
	t.Log(failure)
}
