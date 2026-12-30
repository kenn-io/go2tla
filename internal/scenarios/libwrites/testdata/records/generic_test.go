package app

import (
	"strings"
	"testing"

	"example.com/dep"
	"go.kenn.io/go2tla"
)

type numbers struct {
	same   bool
	number dep.Number[int]
	slice  []dep.Number[int]
	each   map[int]dep.Number[int]
	rows   dep.Numbers
	total  *dep.Total
}

func fresh() *numbers {
	return &numbers{slice: make([]dep.Number[int], 1), each: map[int]dep.Number[int]{1: {}}, rows: dep.Numbers{Rows: make([]dep.Number[int], 1)}, total: &dep.Total{}}
}

func kept(b *numbers) bool { return !modelcheck.Done("a") || b.same }

// The check holds a generic record field by field, so it refuses the calls
// that could change one as it does for any other record.
func TestALibraryThatMayWriteAGenericRecord(t *testing.T) {
	for name, run := range map[string]func(*numbers){
		"method":        func(b *numbers) { b.number.Inc(); b.same = b.number == dep.Number[int]{} },
		"local":         func(b *numbers) { var n dep.Number[int]; n.Inc(); b.same = n == dep.Number[int]{} },
		"read back":     func(b *numbers) { b.number.Inc(); b.same = b.number.Get() == 0 },
		"address":       func(b *numbers) { dep.ResetNumber(&b.number); b.same = b.number == dep.Number[int]{} },
		"slice":         func(b *numbers) { dep.IncNumbers(b.slice); b.same = b.slice[0] == dep.Number[int]{} },
		"map":           func(b *numbers) { dep.IncEach(b.each); b.same = b.each[1] == dep.Number[int]{} },
		"field slice":   func(b *numbers) { b.rows.Inc(); b.same = b.rows.Rows[0] == dep.Number[int]{} },
		"field pointer": func(b *numbers) { dep.IncTotal(b.total); b.same = b.total.Count == dep.Number[int]{} },
	} {
		t.Run(name, func(t *testing.T) {
			b := fresh()
			if run(b); b.same {
				t.Fatal("Go did not change the record")
			}
			refused(t, scenario(true, fresh, run, kept).Check(t.Context(), ""))
			// Only a check that follows library source holds a generic record.
			err := scenario(false, fresh, run, kept).Check(t.Context(), "")
			if err == nil || !strings.Contains(err.Error(), "does not read generic types") {
				t.Fatalf("want a refusal of the type, got %v", err)
			}
		})
	}
}

// A generic record that promotes a method is not one the check holds.
func TestAPromotedMethodOfAGenericRecord(t *testing.T) {
	for name, run := range map[string]func(*box){
		"field": func(b *box) {
			var held struct{ tally dep.Tally[int] }
			held.tally.Inc()
			b.same = held.tally == dep.Tally[int]{}
		},
		"local": func(b *box) {
			var tally dep.Tally[int]
			tally.Inc()
			b.same = tally == dep.Tally[int]{}
		},
		"pointer": func(b *box) {
			var tally dep.Tally[int]
			p := &tally
			p.Inc()
			b.same = tally == dep.Tally[int]{}
		},
	} {
		t.Run(name, func(t *testing.T) {
			b := setup()
			if run(b); b.same {
				t.Fatal("Go did not change the record")
			}
			for _, follow := range modes {
				err := scenario(follow, setup, run, same).Check(t.Context(), "")
				if err == nil || !strings.Contains(err.Error(), "does not read generic types") {
					t.Fatalf("want a refusal of the type, got %v", err)
				}
			}
		})
	}
}

// A generic function may store and receive through a type parameter.
func TestAGenericCallThatWritesThroughATypeParameter(t *testing.T) {
	for name, run := range map[string]func(*box){
		"store":  func(b *box) { dep.StoreIn(b.row, dep.Row{N: 1}); b.same = b.row.N == 0 },
		"select": func(b *box) { dep.Fetch(b.row); b.same = b.row.N == 0 },
	} {
		t.Run(name, func(t *testing.T) {
			b := setup()
			if run(b); b.same {
				t.Fatal("Go did not change the row")
			}
			for _, follow := range modes {
				refused(t, scenario(follow, setup, run, same).Check(t.Context(), ""))
			}
		})
	}
	reads(t, setup, func(b *box) { dep.LoadFrom(b.row); b.same = b.row.N == 0 }, same, changed)
}
