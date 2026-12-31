package desk

import (
	"strings"
	"testing"
	"time"

	"go.kenn.io/go2tla"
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
Ann  desk.go:33:1  starts
          Ann enters Desk.Put(d: Desk)
          Ann enters shelf.put(s)
Ann  desk.go:16:2  s.mu.Lock
          Desk.front.books: 0 -> 1  (desk.go:18)
          Desk.front.mu: unlocked -> locked by Ann
          Ann defers s.mu.Unlock() with s  (desk.go:17)
`},
		"two maps": {(*Desk).Count, func(d *Desk) bool { return d.byRow[7] == 0 }, `
Ann  desk.go:35:1  starts
          Ann enters Desk.Count(d: Desk)
Ann  desk.go:36:2  d.mu.Lock
          Desk.byName["ann"] = 1  (desk.go:38)
          Desk.byRow[7] = 1  (desk.go:39)
          Desk.mu: unlocked -> locked by Ann
          Ann defers d.mu.Unlock() with d = Desk  (desk.go:37)
`},
		"a comparison of times": {(*Desk).Close, func(d *Desk) bool { return !d.closed }, `
Ann  desk.go:42:1  starts
          Ann enters Desk.Close(d: Desk)
Ann  desk.go:43:2  d.mu.Lock
          Desk.closed: false -> true  (desk.go:45)
          Desk.mu: unlocked -> locked by Ann
`},
		"a loop that never ran": {(*Desk).Sweep, func(*Desk) bool { return !go2tla.Done("Ann") }, `
Ann  desk.go:50:1  starts
          Ann enters Desk.Sweep(d: Desk)
Ann  desk.go:51:2  d.mu.Lock
          Desk.mu: unlocked -> locked by Ann
          Ann defers d.mu.Unlock() with d = Desk  (desk.go:52)
Ann  desk.go:52:8  d.mu.Unlock
          Desk.mu: locked by Ann -> unlocked
          Ann returns
`},
		"the machine's clock": {(*Desk).Overdue, func(d *Desk) bool { return d.late == 0 }, `
Ann  desk.go:60:1  starts
          Ann enters Desk.Overdue(d: Desk)
          Ann's started: 0001-01-01T00:00:00Z -> <the clock reading of Ann at desk.go:61:13>
Ann  desk.go:62:2  d.mu.Lock
          Desk.late: 0 -> 5  (desk.go:63)
          Desk.mu: unlocked -> locked by Ann
`},
		"variables with an address": {(*Desk).Swap, func(d *Desk) bool { return d.late == 0 }, `
Ann  desk.go:71:1  starts
          new int#Ann.1 = 0  (desk.go:72)
          new int#Ann.2 = 0  (desk.go:72)
          Ann enters Desk.Swap(d: Desk)
          Ann's a is int#Ann.1  (desk.go:72)
          Ann's b is int#Ann.2  (desk.go:72)
          Ann's p: nil -> int#Ann.1  (desk.go:73)
          Ann's q: nil -> int#Ann.2  (desk.go:73)
Ann  desk.go:74:2  d.mu.Lock
          int#Ann.1: 0 -> 1  (desk.go:75)
          int#Ann.2: 0 -> 2  (desk.go:76)
          Desk.mu: unlocked -> locked by Ann
Ann  desk.go:77:2  d.mu.Unlock
          Desk.mu: locked by Ann -> unlocked
Ann  desk.go:78:2  d.mu.Lock
          Desk.late: 0 -> 3  (desk.go:79)
          Desk.mu: unlocked -> locked by Ann
`},
		"an assignment not reached": {(*Desk).Look, func(d *Desk) bool { return d.late == 0 }, `
Ann  desk.go:84:1  starts
          Ann enters Desk.Look(d: Desk)
Ann  desk.go:85:2  d.mu.Lock
          Desk.mu: unlocked -> locked by Ann
          Ann's ok is false  (desk.go:86)
Ann  desk.go:90:2  d.mu.Unlock
          Desk.mu: locked by Ann -> unlocked
Ann  desk.go:91:2  d.mu.Lock
          Desk.late: 0 -> 1  (desk.go:93)
          Desk.mu: unlocked -> locked by Ann
`},
		"fields with an address": {(*Desk).Load, func(d *Desk) bool { return d.late == 0 }, `
Ann  desk.go:118:1  starts
          new []any#Ann.1 [*int(card.id), *int(card.year), *string(card.name)]  (desk.go:120)
          new card {}  (desk.go:119)
          new card.id = 7  (desk.go:109)
          new card.name = "ann"  (desk.go:112)
          Ann enters Desk.Load(d: Desk)
          Ann's c is card  (desk.go:119)
Ann  desk.go:121:2  d.mu.Lock
          Desk.late: 0 -> 7  (desk.go:122)
          Desk.mu: unlocked -> locked by Ann
`},
	} {
		t.Run(name, func(t *testing.T) {
			v := go2tla.Scenario[*Desk]{
				Setup: newDesk, Actors: map[string]func(*Desk){"Ann": test.run}, Rules: map[string]func(*Desk) bool{"Rule": test.rule},
			}.ExpectViolation(t, "Rule")
			if got, want := strings.Join(v.Steps[1:], "\n"), strings.TrimSpace(test.want); got != want {
				t.Errorf("got steps\n%s\nwant\n%s", got, want)
			}
		})
	}
}
