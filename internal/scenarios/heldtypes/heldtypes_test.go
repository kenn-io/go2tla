package heldtypes

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func isThree(p *purse) bool  { return !modelcheck.Done("a") || p.got == 3 }
func notThree(p *purse) bool { return !modelcheck.Done("a") || p.got != 3 }

func TestInterfaceReceiverIdentity(t *testing.T) {
	scenariotest.Verify(t, empty, (*purse).fromPackage, "Three", isThree)
	scenariotest.Breaks(t, empty, (*purse).fromPackage, "NotThree", notThree)

	for name, run := range map[string]func(*purse){
		"another package":    (*purse).fromAlike,
		"returned interface": (*purse).fromCall,
		"local declaration":  (*purse).fromLocal,
	} {
		t.Run(name, func(t *testing.T) {
			if got := scenariotest.Run(t, empty, run).got; got != 3 {
				t.Fatalf("Go gives %d, want 3", got)
			}
			check := scenariotest.One(empty, run, "NotThree", notThree)
			scenariotest.UnfinishedBecause(t, check, "", "heldtypes.Coin", "Worth")
		})
	}
}
