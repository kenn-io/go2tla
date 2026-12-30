package donechan

import (
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func TestDoneAgreesWithGo(t *testing.T) {
	scenariotest.AsGo(t, fresh, map[string]func(*box){
		"the channel keeps its identity after close": func(b *box) {
			ch := b.w.Done()
			<-ch
			b.seen = ch == b.w.Done()
		},
		"a wait ends by close, never by a send": func(b *box) {
			_, ok := <-b.w.Done()
			b.seen = !ok
		},
	}, func(b *box) string {
		if b.seen {
			return `Box["seen"]`
		}
		return `~Box["seen"]`
	})
}

// The model can choose which journeys are known. Compare what follows
// from the answers, independently of which keys the fixture knows.
func TestKeyedDoneAgreesWithGo(t *testing.T) {
	scenariotest.AsGo(t, freshTrip, map[string]func(*trip){
		"only an unknown journey gives nil": func(tr *trip) {
			one, known := tr.j.Done(1)
			three, found := tr.j.Done(3)
			tr.seen = known == (one != nil) && found == (three != nil)
		},
		"known journeys have distinct channels": func(tr *trip) {
			one, ok := tr.j.Done(1)
			two, other := tr.j.Done(2)
			tr.seen = !ok || !other || one != two
		},
	}, func(tr *trip) string {
		if tr.seen {
			return `Box["seen"]`
		}
		return `~Box["seen"]`
	})
}
