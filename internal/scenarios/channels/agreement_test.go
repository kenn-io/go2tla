package channels

import (
	"fmt"
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func (p *pipe) mark(digit int) *pipe {
	p.picked = p.picked*10 + digit
	return p
}

func TestSelectAndCloseAgreeWithGo(t *testing.T) {
	scenariotest.AsGo(t, buffered, map[string]func(*pipe){
		"default evaluates a disabled send but skips a receive target": func(p *pipe) {
			var dst *pipe
			select {
			case p.mark(1).done <- p.mark(2).sent:
				p.got = 1
			case dst.got = <-p.mark(3).ch:
			default:
				p.got = 5
			}
		},
		"only the ready receive evaluates its target": func(p *pipe) {
			p.ch <- 7
			var dst *pipe
			select {
			case dst.seen = <-p.mark(1).done:
			case p.got = <-p.mark(2).ch:
			default:
				p.got = -1
			}
		},
		"a full buffer selects default until a receive": func(p *pipe) {
			p.ch <- 3
			p.ch <- 4
			p.trySend()
			if !p.ok {
				p.got = <-p.ch
				p.trySend()
			}
			close(p.ch)
			p.consume()
		},
		"closed with a buffered zero and then empty": func(p *pipe) {
			p.ch <- 0
			close(p.ch)
			for range 2 {
				select {
				case v, ok := <-p.ch:
					p.got = v
					p.picked *= 10
					if ok {
						p.picked++
					}
				default:
					p.got = -1
				}
			}
		},
		"drain in order after a buffered slot is reused": func(p *pipe) {
			p.ch <- 1
			p.ch <- 2
			p.got = <-p.ch
			p.ch <- 3
			close(p.ch)
			for v := range p.ch {
				p.sum = p.sum*10 + v
			}
			_, p.ok = <-p.ch
		},
	}, func(p *pipe) string {
		return fmt.Sprintf(`Box["picked"] = %d /\ Box["got"] = %d /\ Box["sum"] = %d /\ Box["ok"] = %s`,
			p.picked, p.got, p.sum, scenariotest.Bool(p.ok))
	})
}

func TestChannelKeysAgreeWithGo(t *testing.T) {
	scenariotest.AsGo(t, newHub, map[string]func(*hub){
		"nil and open channels are distinct keys": func(h *hub) {
			var ch chan struct{}
			h.waiters[ch] = struct{}{}
			ch = make(chan struct{})
			h.waiters[ch] = struct{}{}
			delete(h.waiters, nil)
			_, h.ok = h.waiters[ch]
			h.n = len(h.waiters)
		},
		"closing through an alias preserves the key": func(h *hub) {
			ch := make(chan struct{})
			alias := ch
			h.waiters[ch] = struct{}{}
			close(alias)
			_, h.ok = h.waiters[alias]
			delete(h.waiters, alias)
			h.n = len(h.waiters)
		},
	}, func(h *hub) string {
		return fmt.Sprintf(`Box["n"] = %d /\ Box["ok"] = %s`, h.n, scenariotest.Bool(h.ok))
	})
}
