package anonstructs

import (
	"fmt"
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func TestAddressesOfStructsWithNoNameAgreeWithGo(t *testing.T) {
	scenariotest.AsGo(t, newHandler, map[string]func(*handler){
		"filled through a function of the package":   (*handler).filled,
		"written through an address kept in a field": (*handler).stored,
		"an address sees a whole struct replacement": func(h *handler) {
			var body struct{ N int }
			h.kept = &body
			body = struct{ N int }{N: 8}
			h.got = h.kept.N
			h.done = true
		},
		"a saved address belongs to its iteration": func(h *handler) {
			for i := range 2 {
				body := struct{ N int }{N: i + 1}
				if i == 0 {
					h.kept = &body
				}
				body.N++
			}
			h.got = h.kept.N
			h.done = true
		},
	}, func(h *handler) string {
		return fmt.Sprintf(`Box["got"] = %d /\ Box["done"] = TRUE`, h.got)
	})
}

func TestBoxedStructsAgreeWithGo(t *testing.T) {
	scenariotest.AsGo(t, fresh, map[string]func(*box){
		"boxing copies a value but keeps its pointer field": func(b *box) {
			x := struct {
				N int
				P *item
			}{N: 2, P: &item{N: 3}}
			var held any = x
			x.N++
			x.P.N++
			v, ok := held.(struct {
				N int
				P *item
			})
			if ok {
				b.n = v.N*10 + v.P.N
			}
		},
		"the tag distinguishes otherwise equal fields": func(b *box) {
			var held any = struct {
				N int `json:"n"`
			}{N: 5}
			_, plain := held.(struct{ N int })
			v, tagged := held.(struct {
				N int `json:"n"`
			})
			if tagged && !plain {
				b.n = v.N
			}
		},
	}, func(b *box) string {
		return fmt.Sprintf(`Box["n"] = %d`, b.n)
	})
}
