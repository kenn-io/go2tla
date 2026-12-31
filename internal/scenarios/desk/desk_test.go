package desk

import (
	"strings"
	"testing"
	"time"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func newDesk() *Desk {
	return &Desk{byName: map[string]int{}, byRow: map[int]int{}, open: map[string]time.Time{}, ends: time.Now().Add(time.Hour), now: time.Now}
}

// Each step names the line that made a change and no other, and gives a
// variable a value only where the step did.
func TestAStepNamesOnlyLinesThatRan(t *testing.T) {
	for name, test := range map[string]struct {
		run  func(*Desk)
		rule func(*Desk) bool
		want string
	}{
		"a receiver held by value": {(*Desk).Put, func(d *Desk) bool { return d.front.books == 0 }, `
Ann  desk.go:37:1  starts
          Ann enters Desk.Put(d: Desk)
          Ann enters shelf.put(s)
Ann  desk.go:16:2  s.mu.Lock
          Desk.front.books: 0 -> 1  (desk.go:18)
          Desk.front.mu: unlocked -> locked by Ann
          Ann defers s.mu.Unlock()  (desk.go:17)
`},
		"two maps": {(*Desk).Count, func(d *Desk) bool { return d.byRow[7] == 0 }, `
Ann  desk.go:39:1  starts
          Ann enters Desk.Count(d: Desk)
Ann  desk.go:40:2  d.mu.Lock
          Desk.byName["ann"] = 1  (desk.go:42)
          Desk.byRow[7] = 1  (desk.go:43)
          Desk.mu: unlocked -> locked by Ann
          Ann defers d.mu.Unlock() with d = Desk  (desk.go:41)
`},
		"a comparison of times": {(*Desk).Close, func(d *Desk) bool { return !d.closed }, `
Ann  desk.go:46:1  starts
          Ann enters Desk.Close(d: Desk)
Ann  desk.go:47:2  d.mu.Lock
          Desk.closed: false -> true  (desk.go:49)
          Desk.mu: unlocked -> locked by Ann
`},
		"a loop that never ran": {(*Desk).Sweep, func(*Desk) bool { return !go2tla.Done("Ann") }, `
Ann  desk.go:54:1  starts
          Ann enters Desk.Sweep(d: Desk)
Ann  desk.go:55:2  d.mu.Lock
          Desk.mu: unlocked -> locked by Ann
          Ann defers d.mu.Unlock() with d = Desk  (desk.go:56)
Ann  desk.go:56:8  d.mu.Unlock
          Desk.mu: locked by Ann -> unlocked
          Ann returns
`},
		"the machine's clock": {(*Desk).Overdue, func(d *Desk) bool { return d.late == 0 }, `
Ann  desk.go:64:1  starts
          Ann enters Desk.Overdue(d: Desk)
          Ann's started: 0001-01-01T00:00:00Z -> <the clock reading of Ann at desk.go:65:13>
Ann  desk.go:66:2  d.mu.Lock
          Desk.late: 0 -> 5  (desk.go:67)
          Desk.mu: unlocked -> locked by Ann
`},
		"variables with an address": {(*Desk).Swap, func(d *Desk) bool { return d.late == 0 }, `
Ann  desk.go:75:1  starts
          new int#Ann.1 = 0  (desk.go:76)
          new int#Ann.2 = 0  (desk.go:76)
          Ann enters Desk.Swap(d: Desk)
          Ann's a is int#Ann.1  (desk.go:76)
          Ann's b is int#Ann.2  (desk.go:76)
          Ann's p: nil -> int#Ann.1  (desk.go:77)
          Ann's q: nil -> int#Ann.2  (desk.go:77)
Ann  desk.go:78:2  d.mu.Lock
          int#Ann.1: 0 -> 1  (desk.go:79)
          int#Ann.2: 0 -> 2  (desk.go:80)
          Desk.mu: unlocked -> locked by Ann
Ann  desk.go:81:2  d.mu.Unlock
          Desk.mu: locked by Ann -> unlocked
Ann  desk.go:82:2  d.mu.Lock
          Desk.late: 0 -> 3  (desk.go:83)
          Desk.mu: unlocked -> locked by Ann
`},
		"an assignment not reached": {(*Desk).Look, func(d *Desk) bool { return d.late == 0 }, `
Ann  desk.go:88:1  starts
          Ann enters Desk.Look(d: Desk)
Ann  desk.go:89:2  d.mu.Lock
          Desk.mu: unlocked -> locked by Ann
          Ann's ok is false  (desk.go:90)
Ann  desk.go:94:2  d.mu.Unlock
          Desk.mu: locked by Ann -> unlocked
Ann  desk.go:95:2  d.mu.Lock
          Desk.late: 0 -> 1  (desk.go:97)
          Desk.mu: unlocked -> locked by Ann
`},
		"fields with an address": {(*Desk).Load, func(d *Desk) bool { return d.late == 0 }, `
Ann  desk.go:122:1  starts
          new []any#Ann.1 [*int(card.id), *int(card.year), *string(card.name)]  (desk.go:124)
          new card {}  (desk.go:123)
          new card.id = 7  (desk.go:113)
          new card.name = "ann"  (desk.go:116)
          Ann enters Desk.Load(d: Desk)
          Ann's c is card  (desk.go:123)
Ann  desk.go:125:2  d.mu.Lock
          Desk.late: 0 -> 7  (desk.go:126)
          Desk.mu: unlocked -> locked by Ann
`},
	} {
		t.Run(name, func(t *testing.T) {
			v := scenariotest.Printed(t, go2tla.Scenario[*Desk]{
				Setup: newDesk, Actors: map[string]func(*Desk){"Ann": test.run}, Rules: map[string]func(*Desk) bool{"Rule": test.rule},
			}, "Rule")
			if got, want := strings.Join(v.Steps[1:], "\n"), strings.TrimSpace(test.want); got != want {
				t.Errorf("got steps\n%s\nwant\n%s", got, want)
			}
		})
	}
}

// Two ways through a step can leave the same memory. The line is that of the
// way it went, which who is woken tells apart.
func TestTheLineIsThatOfTheWayTaken(t *testing.T) {
	for name, test := range map[string]struct {
		rule         func(*Desk) bool
		took, passed string
	}{
		"left":  {func(d *Desk) bool { return d.got != 1 || d.late == 0 }, "Desk.late: 0 -> 5  (desk.go:135)", "(desk.go:137)"},
		"right": {func(d *Desk) bool { return d.got != 2 || d.late == 0 }, "Desk.late: 0 -> 5  (desk.go:137)", "(desk.go:135)"},
	} {
		t.Run(name, func(t *testing.T) {
			v := scenariotest.Printed(t, go2tla.Scenario[*Desk]{
				Setup:  func() *Desk { return &Desk{left: make(chan int), right: make(chan int)} },
				Actors: map[string]func(*Desk){"Offer": (*Desk).Offer, "Take": (*Desk).Take},
				Rules:  map[string]func(*Desk) bool{"Rule": test.rule},
			}, "Rule")
			text := strings.Join(v.Steps, "\n")
			if !strings.Contains(text, test.took) || strings.Contains(text, test.passed) {
				t.Errorf("want the line of the case taken, %s:\n%s", test.took, text)
			}
		})
	}
}

// Which goroutines a step started tells two ways apart too.
func TestTheLineIsThatOfTheWayThatStartsAGoroutine(t *testing.T) {
	v := scenariotest.Printed(t, go2tla.Scenario[*Desk]{
		Setup: func() *Desk {
			d := &Desk{left: make(chan int), right: make(chan int)}
			close(d.left)
			close(d.right)
			return d
		},
		Actors: map[string]func(*Desk){"Ann": (*Desk).Start},
		Rules:  map[string]func(*Desk) bool{"Rule": func(d *Desk) bool { return d.got != 2 }},
	}, "Rule")
	if text := strings.Join(v.Steps, "\n"); !strings.Contains(text, "Desk.late: 0 -> 5  (desk.go:159)") {
		t.Errorf("want the line before the go statement:\n%s", text)
	}
}

// A step can use a character that no state of the trace has.
func TestAStepWithATextOfItsOwnIsFollowed(t *testing.T) {
	v := scenariotest.Printed(t, go2tla.Scenario[*Desk]{
		Setup:  func() *Desk { return &Desk{raw: []byte("é")} },
		Actors: map[string]func(*Desk){"Ann": (*Desk).Measure},
		Rules:  map[string]func(*Desk) bool{"Rule": func(d *Desk) bool { return d.late == 0 }},
	}, "Rule")
	scenariotest.Followed(t, v)
	if text := strings.Join(v.Steps, "\n"); !strings.Contains(text, "Desk.late: 0 -> 5  (desk.go:175)") {
		t.Errorf("the step names no line:\n%s", text)
	}
}
