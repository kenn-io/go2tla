package libreads

import (
	"fmt"
	"testing"

	"go.kenn.io/go2tla/internal/scenarios/libreads/keys"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func TestModuleReadsAgreeWithGo(t *testing.T) {
	scenariotest.AsGo(t, fresh, map[string]func(*signer){
		"forward a subslice of a subslice": func(s *signer) {
			s.nums = []int{2, 3, 5}
			tail := s.nums[1:]
			_ = keys.Head(tail)
			tail[0]++
			s.n = s.nums[0]*10 + s.nums[1]
		},
		"read the same counter twice through a range variable": func(s *signer) {
			s.bag.Items = []*keys.Counter{s.counter, s.counter}
			_ = keys.Count(s.bag.Items)
			s.bag.Items[0].N++
			s.n = s.bag.Items[1].N
		},
		"blank a signature on a copy with shared keys": func(s *signer) {
			s.proof.Sig = "signed"
			_ = keys.Digest(s.proof)
			s.print = s.proof.Sig + s.proof.Keys[0]
		},
		"return a database handle through a pool alias": func(s *signer) {
			p := s.pool
			p.Size = 7
			_ = keys.Handle(p)
			s.n = s.pool.Size
		},
		"return the error beside shared names": func(s *signer) {
			fault := &keys.Fault{}
			s.outcome.Err = fault
			_ = keys.Failed(s.outcome)
			if s.outcome.Err == fault && !fault.Handled {
				s.print = s.outcome.Names[0]
			}
		},
		"a local policy reads repeated names": func(s *signer) {
			s.outcome.Names = []string{"go", "", "go"}
			_ = keys.Count2(s.outcome)
			s.print = s.outcome.Names[0] + s.outcome.Names[1] + s.outcome.Names[2]
		},
		"a method on a range variable shares its names": func(s *signer) {
			alias := s.cands[0].Names
			_ = keys.MatchCands(s.cands, "a")
			alias[0] += "ew"
			s.print = s.cands[0].Names[0]
		},
		"filling scalar fields keeps the shared items and the old copy": func(s *signer) {
			before := s.result
			keys.Settle(&s.result, false)
			before.Items[0]++
			s.n = before.Count*10 + s.result.Items[0]
			s.print = before.Outcome
		},
		"filling a promoted count leaves the sibling slice shared": func(s *signer) {
			s.tallied.Items = s.nums
			keys.Tally(&s.tallied)
			s.tallied.Items[0]++
			s.n = s.nums[0]
		},
		"the tally changes a copy of a slice element": func(s *signer) {
			s.nums = []int{4, 7}
			_ = keys.TallyFirst(s.nums[1:])
			s.n = s.nums[1]
		},
		"a copied batch keeps its subslice": func(s *signer) {
			s.nums = []int{2, 5}
			s.batch.Counts = s.nums[1:]
			batch := s.batch
			_ = keys.SumBatch(batch)
			batch.Counts[0]++
			s.n = 10*s.nums[0] + s.nums[1]
		},
		"the scratch field shares only its name with the argument": func(s *signer) {
			s.nums[0] = 7
			_ = keys.Scratched(s.nums)
			s.n = s.nums[0]
		},
		"the helper counts labels in its own map": func(s *signer) {
			s.reasons = []string{"a", "b", "a"}
			_ = keys.LabelCount(s.reasons)
			s.print = s.reasons[0] + s.reasons[1] + s.reasons[2]
		},
	}, func(s *signer) string {
		return fmt.Sprintf(`Box["n"] = %d /\ Box["print"] = %q`, s.n, s.print)
	})
}
