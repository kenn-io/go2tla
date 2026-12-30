package semaphore

import (
	"testing"

	"go.kenn.io/go2tla"
)

func newPoolOfTwo() *pool { return newPool(2) }

// atMostTwo is the rule that no three workers hold the semaphore at once.
func atMostTwo(p *pool) bool {
	for _, a := range modelcheck.All[*worker]() {
		for _, b := range modelcheck.All[*worker]() {
			for _, c := range modelcheck.All[*worker]() {
				if a != b && b != c && a != c && a.holding && b.holding && c.holding {
					return false
				}
			}
		}
	}
	return true
}

var workers = map[string]func(*pool){
	"a": func(p *pool) { newWorker(p).work() },
	"b": func(p *pool) { newWorker(p).work() },
	"c": func(p *pool) { newWorker(p).work() },
}

var rules = map[string]func(*pool) bool{"AtMostTwo": atMostTwo}

// Three workers share a semaphore of two places, and the third waits for a
// place. The checker tries every order of their steps, and every worker
// gets its turn: a worker left waiting would be a deadlock.
func TestAtMostTwoHolders(t *testing.T) {
	modelcheck.Scenario[*pool]{Setup: newPoolOfTwo, Actors: workers, Rules: rules}.Verify(t, "")
}

// newPoolOffByOne makes the semaphore's channel one place too big.
func newPoolOffByOne() *pool { return &pool{sem: newSemaphore(3)} }

// Control: with a channel of three places, a third worker gets in.
func TestOffByOneLetsAThirdIn(t *testing.T) {
	modelcheck.Scenario[*pool]{Setup: newPoolOffByOne, Actors: workers, Rules: rules}.ExpectViolation(t, "", "AtMostTwo")
}
