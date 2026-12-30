package app

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"log/slog"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"

	"example.com/dep"
	"go.kenn.io/go2tla"
)

// parts holds what the calls below change.
type parts struct {
	same   bool
	row    *dep.Row
	own    dep.Own
	cursor *dep.Cursor
	noisy  *caching
	tally  dep.Tallying
	meter  *dep.Meter
	ticks  *ticks
	dials  *dials
	gauges *dep.Gauges
	data   []byte
	stats  runtime.MemStats
}

func apart() *parts {
	return &parts{row: &dep.Row{}, cursor: &dep.Cursor{}, noisy: &caching{}, meter: &dep.Meter{}, ticks: &ticks{}, dials: &dials{&dial{}}, gauges: &dep.Gauges{&dep.Hand{}}, data: make([]byte, 64)}
}

func samePart(p *parts) bool    { return !modelcheck.Done("a") || p.same }
func changedPart(p *parts) bool { return !modelcheck.Done("a") || !p.same }

// dials embeds a pointer to a struct that embeds an atomic, and hands it to a
// library.
type (
	dial  struct{ atomic.Uint64 }
	dials struct{ *dial }
)

func (d *dials) Raise() { dep.Lift(&d.Uint64) }

// ticks is a type of the package that a library changes by its method.
type ticks struct{ n int }

func (t *ticks) Bump() { t.n++ }

type takeAny func(any)

var taken any

func takeIt(v any) { taken = v }

// Writes that reach what the package reads by a way of their own.
func TestAWriteByAnotherWay(t *testing.T) {
	for name, run := range map[string]func(*parts){
		"read from":       func(p *parts) { _, _ = dep.NewReaderFrom().ReadFrom(p.cursor); p.same = p.cursor.N == 0 },
		"write to":        func(p *parts) { _, _ = dep.NewWriterTo().WriteTo(bytes.NewBuffer(p.data[:0])); p.same = p.data[0] == 0 },
		"copied receiver": func(p *parts) { dep.BumpCopy(p.row); p.same = p.row.N == 0 },
		"filled argument": func(p *parts) { dep.PrintFilled(p.row); p.same = p.row.N == 0 },
		"hidden reader":   func(p *parts) { dep.Pour(p.row); p.same = p.row.N == 0 },
		"hidden writer":   func(p *parts) { dep.Drain(p.row); p.same = p.row.N == 0 },
		"generic pointer": func(p *parts) { dep.BumpAny(p.row); p.same = p.row.N == 0 },
		"sent": func(p *parts) {
			c := make(chan any, 1)
			p.own.Inc()
			c <- p.own
			x := <-c
			c <- dep.Own{}
			p.same = x == <-c
		},
		"map key":       func(p *parts) { p.own.Inc(); m := map[any]int{p.own: 1}; p.same = m[dep.Own{}] == 1 },
		"function type": func(p *parts) { p.own.Inc(); takeAny(takeIt)(p.own); p.same = taken == any(dep.Own{}) },
		"two ways to keep": func(p *parts) {
			i := dep.NewInner(p.row)
			_ = dep.WrapAny(i)
			o := dep.WrapInner(i)
			o.BumpInner()
			p.same = p.row.N == 0
		},
		"kept from a list": func(p *parts) { var rs dep.Rows; rs.Keep(p.row); rs.BumpAll(); p.same = p.row.N == 0 },
		"from a pool":      func(p *parts) { dep.FromPool(&sync.Pool{New: func() any { return p.row }}); p.same = p.row.N == 0 },
		"by a pool": func(p *parts) {
			dep.RunPool(&sync.Pool{New: func() any { p.row.N++; return nil }})
			p.same = p.row.N == 0
		},
		"log": func(p *parts) { dep.LogTo(log.New(bytes.NewBuffer(p.data[:0]), "", 0)); p.same = p.data[0] == 0 },
		"standard log": func(p *parts) {
			log.SetOutput(bytes.NewBuffer(p.data[:0]))
			log.Print("x")
			log.SetOutput(io.Discard)
			p.same = p.data[0] == 0
		},
		"slog": func(p *parts) {
			dep.SlogTo(slog.New(slog.NewTextHandler(bytes.NewBuffer(p.data[:0]), nil)))
			p.same = p.data[0] == 0
		},
		"by address":                        func(p *parts) { dep.ByAddress(p.row); p.same = p.row.N == 0 },
		"by name":                           func(p *parts) { dep.ByName(p.row); p.same = p.row.N == 0 },
		"in a list":                         func(p *parts) { dep.BumpEach(p.row, p.row); p.same = p.row.N == 0 },
		"in a slice":                        func(p *parts) { dep.BumpAll([]*dep.Row{p.row}); p.same = p.row.N == 0 },
		"in a slice of any type":            func(p *parts) { dep.BumpAllAny([]*dep.Row{p.row}); p.same = p.row.N == 0 },
		"in a library's slice":              func(p *parts) { dep.BumpRows([]*dep.Row{p.row}); p.same = p.row.N == 0 },
		"own type in a slice":               func(p *parts) { dep.BumpAll([]*ticks{p.ticks}); p.same = p.ticks.n == 0 },
		"atomic behind an embedded pointer": func(p *parts) { p.dials.Raise(); p.same = p.dials.Load() == 0 },
		"library atomic behind an embedded pointer": func(p *parts) { p.gauges.Raise(); p.same = p.gauges.Load() == 0 },
		"pointer to an embedded atomic":             func(p *parts) { p.meter.Raise(); p.same = p.meter.Load() == 0 },
		"error in a list":                           func(p *parts) { dep.TextOf(p.noisy); p.same = p.noisy.text == "" },
		"error in a struct":                         func(p *parts) { dep.Describe(&dep.Memo{Err: p.noisy}); p.same = p.noisy.text == "" },
		"embedded atomic":                           func(p *parts) { p.tally.Raise(); p.same = p.tally.Load() == 0 },
		"stack":                                     func(p *parts) { runtime.Stack(p.data, false); p.same = p.data[0] == 0 },
		"stack behind":                              func(p *parts) { dep.StackInto(p.data); p.same = p.data[0] == 0 },
		"memory numbers":                            func(p *parts) { runtime.ReadMemStats(&p.stats); p.same = p.stats.TotalAlloc == 0 },
	} {
		t.Run(name, func(t *testing.T) {
			p := apart()
			if run(p); p.same {
				t.Fatal("Go did not change the value")
			}
			for _, follow := range modes {
				if err := scenario(follow, apart, run, samePart).Check(t.Context(), ""); err == nil {
					t.Errorf("following %v: the check proved what Go does not do", follow)
				}
			}
		})
	}
}

// missing is an error a helper asks for by its type.
type missing struct{ code int }

func (m *missing) Error() string { return "missing" }

func missingOf(p *parts) error { return &missing{p.row.N} }

// Calls beside them that only read.
func TestAReadByTheSameWay(t *testing.T) {
	for name, run := range map[string]func(*parts){
		"as type": func(p *parts) { _, _ = errors.AsType[*missing](missingOf(p)); p.same = p.row.N == 0 },
		"context": func(p *parts) {
			_ = context.WithValue(context.Background(), p.own, 1).Value(p.own)
			p.same = p.row.N == 0
		},
		"two ways to keep": func(p *parts) {
			i := dep.NewInner(p.row)
			_ = dep.WrapAny(i)
			_ = dep.WrapInner(i)
			p.same = p.row.N == 0
		},
	} {
		t.Run(name, func(t *testing.T) { reads(t, apart, run, samePart, changedPart) })
	}
}
