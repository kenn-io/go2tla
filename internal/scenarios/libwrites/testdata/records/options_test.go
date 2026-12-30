package app

import (
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"example.com/dep"
	"go.kenn.io/go2tla"
)

// gauges holds values the code reads by a method of theirs, or by an element.
type gauges struct {
	same    bool
	row     *dep.Row
	n       atomic.Int64
	pointed *atomic.Int64
	held    atomic.Pointer[holding]
	quiet   *dep.Quiet
	flag    atomic.Bool
	gauge   dep.Gauge
	at      time.Time
	when    *time.Time
	id      [4]byte
	ints    []int
}

// holding leads to a library value with a private field the code never reads.
type holding struct {
	n     int
	quiet *dep.Quiet
}

func gauging() *gauges {
	return &gauges{row: &dep.Row{}, quiet: &dep.Quiet{}, ints: make([]int, 1), pointed: &atomic.Int64{}, when: &time.Time{}}
}

func sameOf(g *gauges) bool    { return !modelcheck.Done("a") || g.same }
func changedOf(g *gauges) bool { return !modelcheck.Done("a") || !g.same }

type tried struct{ writes, reads func(*gauges) }

func eachTried(t *testing.T, cases map[string]tried) {
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			g := gauging()
			if test.writes(g); g.same {
				t.Fatal("Go did not change the value")
			}
			for _, follow := range modes {
				if err := scenario(follow, gauging, test.writes, sameOf).Check(t.Context(), ""); err == nil {
					t.Fatalf("following %v: the check proved what Go does not do", follow)
				}
			}
			if test.reads != nil {
				reads(t, gauging, test.reads, sameOf, changedOf)
			}
		})
	}
}

// An option keeps what it was made with in an object the library makes, and
// the library changes that later.
func TestAnOptionGivesTheLibraryARow(t *testing.T) {
	eachTried(t, map[string]tried{
		"client": {
			func(g *gauges) { c := dep.NewClient(dep.WithRow(g.row)); c.Do(); g.same = g.row.N == 0 },
			func(g *gauges) { _ = dep.NewClient(dep.WithRow(g.row)); g.same = g.row.N == 0 },
		},
		"applied": {func(g *gauges) { c := dep.NewApplied(dep.Applying(g.row)); c.Do(); g.same = g.row.N == 0 }, nil},
		"at once": {
			func(g *gauges) { dep.RunWith(dep.WithRow(g.row)); g.same = g.row.N == 0 },
			nil,
		},
		"applied at once": {func(g *gauges) { dep.RunApplied(dep.Applying(g.row)); g.same = g.row.N == 0 }, nil},
		"slice":           {func(g *gauges) { dep.Collect(func(rs []*dep.Row) { rs[0] = g.row }); g.same = g.row.N == 0 }, nil},
		"map": {func(g *gauges) {
			dep.CollectMap(func(rs map[string]*dep.Row) { rs["a"] = g.row })
			g.same = g.row.N == 0
		}, nil},
	})
}

// The code reads an atomic and a time by their methods, and an array by an
// element.
func TestAWriteReadThroughAMethodOrAnElement(t *testing.T) {
	eachTried(t, map[string]tried{
		"atomic": {
			func(g *gauges) { dep.Count(&g.n); g.same = g.n.Load() == 0 },
			func(g *gauges) { dep.Size(&g.n); g.same = g.n.Load() == 0 },
		},
		"atomic pointer": {
			func(g *gauges) { dep.CountAll(&g.n); g.same = g.held.Load() == nil && g.n.Load() == 0 },
			func(g *gauges) {
				g.quiet.Reset()
				g.same = g.held.Load() == nil && g.quiet.Every == 0
			},
		},
		"elements": {
			func(g *gauges) { dep.IncInts(g.ints); g.same = slices.Contains(g.ints, 0) },
			func(g *gauges) {
				g.quiet.Reset()
				quiet := slices.DeleteFunc([]*dep.Quiet{}, func(q *dep.Quiet) bool { return q.Every > 0 })
				g.same = len(quiet) == 0
			},
		},
		"flag":         {func(g *gauges) { dep.Flag(&g.flag); g.same = !g.flag.Load() }, nil},
		"pointer":      {func(g *gauges) { dep.Count(g.pointed); g.same = g.pointed.Load() == 0 }, nil},
		"atomic field": {func(g *gauges) { g.gauge.Raise(); g.same = g.gauge.Level.Load() == 0 }, nil},
		"time":         {func(g *gauges) { dep.Stamp(&g.at); g.same = g.at.IsZero() }, nil},
		"time text":    {func(g *gauges) { _ = g.at.UnmarshalText([]byte("2026-01-02T03:04:05Z")); g.same = g.at.IsZero() }, nil},
		"time pointer": {func(g *gauges) { dep.Stamp(g.when); g.same = g.when.IsZero() }, nil},
		"array":        {func(g *gauges) { dep.SetID(&g.id); g.same = g.id[0] == 0 }, nil},
	})
}
