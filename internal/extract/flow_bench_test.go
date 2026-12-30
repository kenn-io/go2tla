package extract

import (
	"fmt"
	"strings"
	"testing"
)

// BenchmarkFlow writes the model of a caller with more and more calls, each
// with a lock and an object of its own. Each call adds one of everything the
// writer goes through: a frame, stops and a place that makes objects.
func BenchmarkFlow(b *testing.B) {
	for _, calls := range []int{50, 100, 200, 400} {
		b.Run(fmt.Sprintf("calls=%d", calls), func(b *testing.B) {
			var source strings.Builder
			source.WriteString(`package p

import "sync"

type note struct{ n int }

type desk struct {
	mu   sync.Mutex
	last *note
}

func (d *desk) keep(n *note) {
	d.mu.Lock()
	old := d.last
	if old == nil || old.n < n.n {
		d.last = n
	}
	d.mu.Unlock()
}

func setup() *desk { return &desk{} }

func (d *desk) run() {
`)
			for i := range calls {
				fmt.Fprintf(&source, "\td.keep(&note{n: %d})\n", i)
			}
			source.WriteString("}\n")
			pkg := typed(b, source.String())
			s := scenarioOf(b, pkg, "run")
			b.ReportAllocs()
			for b.Loop() {
				b.StopTimer()
				p, err := Compile(b.Context(), pkg, s)
				if err != nil {
					b.Fatal(err)
				}
				b.StartTimer()
				b.ReportMetric(float64(len(p.Flow("", ""))), "model-bytes/op")
			}
		})
	}
}
