package callsany

import (
	"fmt"
	"testing"

	"go.kenn.io/go2tla/internal/scenarios/callsany/rows"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func (g *tally) visit() *tally {
	g.seen++
	return g
}

func (g *tally) clock() realClock {
	g.seen++
	return realClock{}
}

func TestCallbacksAgreeWithGo(t *testing.T) {
	scenariotest.AsGo(t, fresh, map[string]func(*tally){
		"one receiver for all the logged names": func(g *tally) {
			logger := g.logger
			g.visit().store.Each(func(name string) {
				if logger != nil {
					logger.Printf("name %s", name)
					logger.Println(name)
				}
			})
		},
		"value method through a pointer to a counter": func(g *tally) {
			logger := g.visit().logger
			n := new(rows.Counter)
			*n = 2
			n.Visit(func() {
				if logger != nil {
					logger.Print("visit")
				}
			})
			g.n = int(*n)
		},
		"the stored method binds its receiver once": func(g *tally) {
			g.manager = rows.NewManager(g.clock().Now)
		},
		"defaulting a clock leaves the caller's field nil": func(g *tally) {
			g.manager = rows.NewManager(g.visit().cfg.now)
			if g.cfg.now == nil {
				g.n++
			}
		},
	}, func(g *tally) string {
		return fmt.Sprintf(`Box["seen"] = %d /\ Box["n"] = %d`, g.seen, g.n)
	})
}
