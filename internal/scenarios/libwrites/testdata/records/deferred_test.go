package app

import (
	"strings"
	"testing"

	"example.com/dep"
	"go.kenn.io/go2tla"
)

// moved holds two rows, one by value, and says which was written.
type moved struct {
	same          bool
	row           dep.Row
	first, second *dep.Row
	at            *int
}

func moving() *moved {
	m := &moved{first: &dep.Row{}, second: &dep.Row{}}
	m.at = &m.row.N
	return m
}

func (m *moved) replaceRow() {
	defer dep.Assign(&m.row.N)
	m.row = dep.Row{N: 5}
}

func (m *moved) changePointer() {
	r := m.first
	defer r.Zero()
	r = m.second
	_ = r
}

func (m *moved) changeField() {
	p := m.first
	defer dep.Assign(&p.N)
	p = m.second
	_ = p
}

func (m *moved) changeOwner() {
	p := m.first
	defer p.Count.Inc()
	p = m.second
	_ = p
}

func samePlace(m *moved) bool  { return !modelcheck.Done("a") || m.same }
func otherPlace(m *moved) bool { return !modelcheck.Done("a") || !m.same }

// A deferred call takes its operands where it is written, so a stub for it
// writes the place they led to then.
func TestADeferredStubWritesThePlaceItWasGiven(t *testing.T) {
	stubs := map[string]any{
		"dep.Assign":   func(n *int) { *n = 1 },
		"dep.Row.Zero": func(r *dep.Row) { r.N = 1 },
		"dep.Own.Inc":  func(o *dep.Own) { *o = dep.New(1) },
	}
	for name, run := range map[string]func(*moved){
		"replaced value": func(m *moved) { m.replaceRow(); m.same = m.row.N == 1 },
		"receiver":       func(m *moved) { m.changePointer(); m.same = m.first.N == 1 && m.second.N == 0 },
		"receiver in a field": func(m *moved) {
			m.changeOwner()
			none := dep.Own{}
			m.same = m.first.Count != none && m.second.Count == none
		},
		"field": func(m *moved) { m.changeField(); m.same = m.first.N == 1 && m.second.N == 0 },
	} {
		t.Run(name, func(t *testing.T) {
			m := moving()
			if run(m); !m.same {
				t.Fatal("Go wrote another place")
			}
			for _, follow := range modes {
				s := scenario(follow, moving, run, samePlace)
				s.Stubs = stubs
				if name == "receiver in a field" {
					if err := s.Check(t.Context(), ""); err == nil || !strings.Contains(err.Error(), "takes its address") {
						t.Fatalf("want a refusal of the address, got %v", err)
					}
					continue
				}
				s.Verify(t, "")
				s.Rules = map[string]func(*moved) bool{"Same": otherPlace}
				s.ExpectViolation(t, "", "Same")
			}
		})
	}
}
