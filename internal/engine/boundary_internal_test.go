package engine

import (
	"fmt"
	"testing"

	"go.kenn.io/go2tla/internal/extract"
)

type observation struct {
	first, seen, count, order, result int
	other                             *observation
}

func (o *observation) add(n int) { o.count++; o.order = 10*o.order + n }
func visitPair(f func(int))      { f(3); f(4) }
func answer() int                { return 23 }
func observe(o *observation) {
	alias := o
	o.first = 17
	o.seen = alias.first
	o.first = 19
	visitPair(func(n int) { o.add(n) })
	o.result = answer()
}

// Keep intermediate reads and callback arguments in the Go witness. The
// last write alone cannot tell whether the alias saw the earlier write.
func TestBoundaryAgreement(t *testing.T) {
	setup := func() *observation { return &observation{other: &observation{}} }
	want := setup()
	observe(want)
	s := Scenario[*observation]{Setup: setup, Actors: map[string]func(*observation){"a": observe}}
	src, err := s.read(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	p, err := src.compile(t.Context(), false)
	if err != nil {
		t.Fatal(err)
	}
	rule := fmt.Sprintf(`GoDone("a") => LET o == goHeap[goRoot] IN o.first = %d /\ o.seen = %d /\ o.count = %d /\ o.order = %d /\ o.result = %d /\ goHeap[o.other].count = %d`, want.first, want.seen, want.count, want.order, want.result, want.other.count)
	defs, cfg, _, err := scenarioRules("", []extract.TranslatedRule{{Name: "Agreement", Expr: rule}})
	if err != nil {
		t.Fatal(err)
	}
	flow := p.Flow("", defs)
	run := func(source string) (err error) {
		ctx, check := startCheck(t.Context(), "")
		defer func() { check.close(err) }()
		check.emitting(ctx)
		if err = check.configure(nil); err != nil {
			return err
		}
		if err = check.stage(cfg, companionModule{name: extract.DataModule + ".tla", source: p.Data}); err != nil {
			return err
		}
		_, err = check.run(ctx, source)
		return err
	}
	if err := run(flow); err != nil {
		unchecked(t, err)
		t.Fatal(err)
	}
	for _, change := range []struct{ name, from, to string }{
		{"lost write", `["first"] = 17`, `["first"] = @`},
		{"wrong receiver", `!.l["6.o"] = gv2`, `!.l["6.o"] = s.h[gv2]["other"]`},
		{"lost callback", `THEN GoFrom1_22(s)`, `THEN GoFrom1_29(s)`},
		{"sampled result", `["7.result"] = 23`, `["7.result"] = 1`},
	} {
		t.Run(change.name, func(t *testing.T) {
			err := run(broken(t, flow, change.from, change.to))
			Expected(t, err, err, "", extract.Rule(1))
		})
	}
}
