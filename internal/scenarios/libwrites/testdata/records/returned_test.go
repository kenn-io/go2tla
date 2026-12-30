package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"example.com/dep"
	"go.kenn.io/go2tla"
)

// loan holds what a function a library gave back is given.
type loan struct {
	same  bool
	row   *dep.Row
	noisy *caching
	hook  func(*dep.Row)
	own   dep.Row
	data  []byte
	set   func(*dep.Row)
	at    time.Time
	span  time.Duration
}

func lent() *loan {
	return &loan{row: &dep.Row{}, noisy: &caching{}, data: make([]byte, 1), set: dep.Setter(1), at: time.Unix(1000, 0), span: 1500 * time.Millisecond}
}

func (l *loan) setLater() { set := dep.Setter(1); defer set(l.row) }

func sameLoan(l *loan) bool    { return !modelcheck.Done("a") || l.same }
func changedLoan(l *loan) bool { return !modelcheck.Done("a") || !l.same }

// A function a library gives back may change what it is given. The check does
// not know its body, so it asks for a stub of the function that made it.
func TestAFunctionALibraryGaveMayWrite(t *testing.T) {
	setter := func(n int) func(*dep.Row) { return func(r *dep.Row) { r.N = n } }
	for name, tc := range map[string]struct {
		run  func(*loan)
		name string
		stub any
	}{
		"a variable": {func(l *loan) { set := dep.Setter(1); set(l.row); l.same = l.row.N == 0 }, "dep.Setter", setter},
		"at once":    {func(l *loan) { dep.Setter(1)(l.row); l.same = l.row.N == 0 }, "dep.Setter", setter},
		"a field":    {func(l *loan) { l.set(l.row); l.same = l.row.N == 0 }, "dep.Setter", setter},
		"a deferred call": {
			func(l *loan) { l.setLater(); l.same = l.row.N == 0 }, "dep.Setter", setter,
		},
		"an error": {
			func(l *loan) { set := dep.Checked(1); _ = set(l.row); l.same = l.row.N == 0 }, "dep.Checked",
			func(n int) func(*dep.Row) error { return func(r *dep.Row) error { r.N = n; return nil } },
		},
		"an any": {
			func(l *loan) { set := dep.AnySetter(1); set(rowIn(l)); l.same = l.row.N == 0 }, "dep.AnySetter",
			func(n int) func(any) {
				return func(v any) {
					if r, ok := v.(*dep.Row); ok {
						r.N = n
					}
				}
			},
		},
		"an error in a struct": {
			func(l *loan) { l.inspect(); l.same = l.noisy.text == "" }, "dep.Inspector",
			func() func(dep.Memo) int { return func(m dep.Memo) int { return len(m.Err.Error()) } },
		},
		"a function": {
			func(l *loan) { l.runIt(); l.same = l.row.N == 0 }, "loan.runIt",
			func(l *loan) { l.row.N++ },
		},
		"in place of a cancel": {
			func(l *loan) {
				_, tell := context.WithCancelCause(context.Background())
				if l.data[0] == 0 {
					tell = dep.Asker()
				}
				tell(l.noisy)
				l.same = l.noisy.text == ""
			}, "dep.Asker",
			func() context.CancelCauseFunc { return func(err error) { _ = err.Error() } },
		},
		"a slice": {
			func(l *loan) { fill := dep.Filler(); fill(l.data); l.same = l.data[0] == 0 }, "dep.Filler",
			func() func([]byte) int { return func(b []byte) int { b[0] = 'x'; return 1 } },
		},
	} {
		t.Run(name, func(t *testing.T) {
			l := lent()
			if tc.run(l); l.same {
				t.Fatal("Go did not change the value")
			}
			for _, follow := range modes {
				s := scenario(follow, lent, tc.run, sameLoan)
				asks := "add a stub for it, \"" + tc.name + "\""
				if name == "a function" {
					asks = "call it from a function of the package, and give that function a stub"
				}
				if err := s.Check(t.Context(), ""); err == nil || !strings.Contains(err.Error(), asks) {
					t.Fatalf("following %v: want a refusal that says %q, got %v", follow, asks, err)
				}
				s.Stubs = map[string]any{tc.name: tc.stub}
				s.ExpectViolation(t, "", "Same")
				s.Rules = map[string]func(*loan) bool{"Same": changedLoan}
				s.Verify(t, "")
			}
		})
	}
	// One that is given nothing the code reads is taken as before.
	for name, run := range map[string]func(*loan){
		"nothing":  func(l *loan) { stop := dep.Stopper(); stop(); l.same = l.row.N == 0 },
		"a number": func(l *loan) { double := dep.Doubler(); double(l.row.N); l.same = l.row.N == 0 },
		"a cause": func(l *loan) {
			_, cancel := context.WithCancelCause(context.Background())
			cancel(errors.New("text"))
			l.same = l.row.N == 0
		},
		"new memory": func(l *loan) { set := dep.Setter(1); set(&dep.Row{}); l.same = l.row.N == 0 },
	} {
		t.Run(name, func(t *testing.T) {
			scenario(false, lent, run, sameLoan).Verify(t, "")
			scenario(false, lent, run, changedLoan).ExpectViolation(t, "", "Same")
		})
	}
}

// Only the function the variable holds where the call runs counts.
func TestAFunctionALibraryGaveThatIsNotHeld(t *testing.T) {
	run := func(l *loan) {
		set := dep.Setter(1)
		set = func(r *dep.Row) { _ = r.N }
		set(l.row)
		l.same = l.row.N == 0
	}
	l := lent()
	if run(l); !l.same {
		t.Fatal("Go changed the value")
	}
	scenario(false, lent, run, sameLoan).Verify(t, "")
	scenario(false, lent, run, changedLoan).ExpectViolation(t, "", "Same")
	// So does a hook the scenario leaves nil, and not one that it sets.
	hook := func(l *loan) { l.callHook(); l.same = l.row.N == 0 }
	scenario(false, lent, hook, sameLoan).Verify(t, "")
	scenario(false, lent, hook, changedLoan).ExpectViolation(t, "", "Same")
	if err := scenario(false, hooked, hook, sameLoan).Check(t.Context(), ""); err == nil || !strings.Contains(err.Error(), "dep.Setter") {
		t.Fatalf("want the check to end at the hook, got %v", err)
	}
	// Where it may be the one held, the check ends there.
	either := func(l *loan) {
		set := func(r *dep.Row) { _ = r.N }
		if l.data[0] == 0 {
			set = dep.Setter(1)
		}
		set(l.row)
		l.same = l.row.N == 0
	}
	if err := scenario(false, lent, either, sameLoan).Check(t.Context(), ""); err == nil || !strings.Contains(err.Error(), "dep.Setter") {
		t.Fatalf("want the check to end at the call, got %v", err)
	}
}

// A stub may call a method of the value its pointer leads to, as at.Add does.
func TestAStubThatCallsAMethodOfAValue(t *testing.T) {
	for name, tc := range map[string]struct {
		run  func(*loan)
		name string
		stub any
	}{
		"a time": {
			func(l *loan) { dep.Extend(&l.at, time.Hour); l.same = l.at.Equal(time.Unix(1000, 0)) }, "dep.Extend",
			func(at *time.Time, by time.Duration) { *at = at.Add(by) },
		},
		"a struct": {
			func(l *loan) { dep.Double(l.row); l.same = l.row.N == 0 }, "dep.Double",
			func(r *dep.Row) { r.N = r.Total() + 2 },
		},
		"a struct held by value": {
			func(l *loan) { dep.Double(&l.own); l.same = l.own.N == 0 }, "dep.Double",
			func(r *dep.Row) { r.N = r.Total() + 2 },
		},
		"a duration": {
			func(l *loan) { dep.Settle(&l.span); l.same = l.span == 1500*time.Millisecond }, "dep.Settle",
			func(d *time.Duration) { *d = d.Round(time.Second) },
		},
	} {
		t.Run(name, func(t *testing.T) {
			l := lent()
			if tc.run(l); l.same {
				t.Fatal("Go did not change the value")
			}
			s := scenario(false, lent, tc.run, sameLoan)
			if err := s.Check(t.Context(), ""); err == nil || !strings.Contains(err.Error(), "add a stub for it, \""+tc.name+"\"") {
				t.Fatalf("want a refusal that asks for a stub of %s, got %v", tc.name, err)
			}
			s.Stubs = map[string]any{tc.name: tc.stub}
			s.ExpectViolation(t, "", "Same")
			s.Rules = map[string]func(*loan) bool{"Same": changedLoan}
			s.Verify(t, "")
		})
	}
}

func (l *loan) inspect() { look := dep.Inspector(); look(dep.Memo{Err: l.noisy}) }

// hooked is how other code of the package makes one, with a hook of a library.
func hooked() *loan { l := lent(); l.hook = dep.Setter(1); return l }

func (l *loan) callHook() {
	if l.hook != nil {
		l.hook(l.row)
	}
}

func (l *loan) runIt() { run := dep.Runner(); run(func() { l.row.N++ }) }

func rowIn(l *loan) any { return l.row }

func move(at *time.Time) { *at = at.Add(time.Hour) }

// A function of the package that does so is read as Go runs it.
func TestAValueMethodThroughAPointer(t *testing.T) {
	for name, run := range map[string]func(*loan){
		"a time": func(l *loan) {
			move(&l.at)
			move(&l.at)
			l.same = l.at.Equal(time.Unix(1000, 0).Add(2 * time.Hour))
		},
		"a local": func(l *loan) {
			d := 1500 * time.Millisecond
			p := &d
			*p = p.Round(time.Second)
			l.same = d == 2*time.Second && l.span == 1500*time.Millisecond
		},
	} {
		t.Run(name, func(t *testing.T) {
			l := lent()
			if run(l); !l.same {
				t.Fatal("Go gives another value")
			}
			scenario(false, lent, run, sameLoan).Verify(t, "")
			scenario(false, lent, run, changedLoan).ExpectViolation(t, "", "Same")
		})
	}
}
