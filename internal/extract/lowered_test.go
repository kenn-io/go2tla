package extract

import (
	"fmt"
	"strings"
	"testing"
)

// shop has a caller whose calls go through interfaces to fakes, as a scenario
// of a package that keeps its data in a database does. Only Begin puts a
// *shopTx in one. others gives as many more fakes of each interface, as the
// other tests of a package bring, which nothing here makes.
func shop(others int) string {
	var b strings.Builder
	b.WriteString(`package p

import "sync"

type db interface{ Begin() tx }

type tx interface{ Exec(n int) }

type shopDB struct {
	mu   sync.Mutex
	rows int
}

type shopTx struct{ db *shopDB }

func (d *shopDB) Begin() tx { return &shopTx{db: d} }

func (t *shopTx) Exec(n int) {
	t.db.mu.Lock()
	t.db.rows += n
	t.db.mu.Unlock()
}

type desk struct{ db db }

func setup() *desk { return &desk{db: &shopDB{}} }

func (d *desk) run() {
	open := d.db.Begin()
	open.Exec(1)
	open.Exec(2)
}
`)
	for i := range others {
		fmt.Fprintf(&b, `
type otherDB%[1]d struct{ inner db }

func (o *otherDB%[1]d) Begin() tx { return &otherTx%[1]d{inner: o.inner.Begin()} }

type otherTx%[1]d struct{ inner tx }

func (o *otherTx%[1]d) Exec(n int) { o.inner.Exec(n) }
`, i)
	}
	return b.String()
}

// The fakes other tests of a package bring cost a scenario that makes none
// of them nothing: it reads as many functions as without them.
func TestFakesAScenarioDoesNotMakeAreNotRead(t *testing.T) {
	lowered := func(others int) int {
		pkg := typed(t, shop(others))
		p, err := Compile(t.Context(), pkg, scenarioOf(t, pkg, "run"))
		if err != nil {
			t.Fatal(err)
		}
		return p.Lowered()
	}
	alone := lowered(0)
	if got := lowered(3); got != alone {
		t.Errorf("with three more fakes of each interface the scenario reads %d functions, and without them %d", got, alone)
	}
}

// BenchmarkCompileBesideOtherFakes reads a scenario in a package with more
// and more fakes that it does not make.
func BenchmarkCompileBesideOtherFakes(b *testing.B) {
	for _, others := range []int{0, 2, 4} {
		b.Run(fmt.Sprintf("fakes=%d", others), func(b *testing.B) {
			pkg := typed(b, shop(others))
			s := scenarioOf(b, pkg, "run")
			b.ReportAllocs()
			for b.Loop() {
				p, err := Compile(b.Context(), pkg, s)
				if err != nil {
					b.Fatal(err)
				}
				b.ReportMetric(float64(p.Lowered()), "functions/op")
			}
		})
	}
}
