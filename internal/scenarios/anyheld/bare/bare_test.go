package bare

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func never(s *state) bool { return s.n == 0 }
func once(s *state) bool  { return !modelcheck.Done("a") || s.n == 1 }

// The type that writes is of another package of the module, and the
// package declares none: the check stops in each form. Where the other
// package's type only reads, the same form reads.
func TestAPackageWithNoWritingTypeIsJudgedByWhatItsInterfacesHold(t *testing.T) {
	for name, run := range map[string]func(*state){
		"variable":       (*state).printVariable,
		"result":         (*state).printResult,
		"index":          (*state).printIndex,
		"spread":         (*state).printSpread,
		"spread result":  (*state).printSpreadResult,
		"spread literal": (*state).printSpreadLiteral,
	} {
		t.Run(name, func(t *testing.T) {
			s := writing()
			run(s)
			if s.n != 1 {
				t.Fatalf("Go runs the method %d times", s.n)
			}
			const want = "holds a value of type far.Counting. fmt.Sprint may run far.Counting.String"
			scenariotest.UnfinishedBecause(t, scenariotest.One(writing, run, "Never", never), "", want)
			scenariotest.Verify(t, reading, run, "Never", never)
			scenariotest.Breaks(t, reading, run, "Once", once)
		})
	}
}
