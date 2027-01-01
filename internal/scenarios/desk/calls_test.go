package desk

import (
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func newHall() *Hall { return &Hall{items: []int{1, 2, 3}} }

// What a line shows was so at the line it names: a second call of a function
// starts with variables of its own, a slice and a struct name each line that
// gave them a part, and a result goes to a variable only where the code gives it
// to one.
func TestALineShowsWhatWasSoThere(t *testing.T) {
	done := func(*Hall) bool { return !go2tla.Done("Ann") }
	for name, test := range map[string]struct {
		run  func(*Hall)
		want string
	}{
		"calls in a loop": {(*Hall).Rounds, `
Ann  calls.go:16:1  starts
          Ann enters Hall.Rounds(h: Hall)
          Ann's n in Hall.Rounds: 0 -> 1  (calls.go:17)
          Ann enters Hall.round(h: Hall, n: 1)  (calls.go:18)
Ann  calls.go:23:2  h.mu.Lock
          Hall.count: 0 -> 1  (calls.go:27)
          Hall.mu: unlocked -> locked by Ann
          Ann's ok: false -> true  (calls.go:24)
          Ann's at: nil -> Hall  (calls.go:25)
Ann  calls.go:29:2  h.mu.Unlock
          Hall.mu: locked by Ann -> unlocked
          Ann's n in Hall.Rounds: 1 -> 2  (calls.go:17)
          Ann returns from Hall.round  (calls.go:18)
          Ann enters Hall.round(h: Hall, n: 2)  (calls.go:18)
Ann  calls.go:23:2  h.mu.Lock
          Hall.count: 1 -> 2  (calls.go:27)
          Hall.mu: unlocked -> locked by Ann
          Ann's ok: false -> true  (calls.go:24)
          Ann's at: nil -> Hall  (calls.go:25)
Ann  calls.go:29:2  h.mu.Unlock
          Hall.mu: locked by Ann -> unlocked
          Ann's n in Hall.Rounds: 2 -> 3  (calls.go:17)
          Ann returns from Hall.round  (calls.go:18)
          Ann enters Hall.round(h: Hall, n: 3)  (calls.go:18)
Ann  calls.go:23:2  h.mu.Lock
          Hall.count: 2 -> 3  (calls.go:27)
          Hall.mu: unlocked -> locked by Ann
          Ann's ok: false -> true  (calls.go:24)
          Ann's at: nil -> Hall  (calls.go:25)
Ann  calls.go:29:2  h.mu.Unlock
          Hall.mu: locked by Ann -> unlocked
          Ann returns
`},
		"calls with a defer": {(*Hall).Visits, `
Ann  calls.go:33:1  starts
          Ann enters Hall.Visits(h: Hall)
          Ann's n in Hall.Visits: 0 -> 1  (calls.go:34)
          Ann enters Hall.visit(h: Hall, n: 1)  (calls.go:35)
Ann  calls.go:40:2  h.mu.Lock
          Hall.count: 0 -> 1  (calls.go:43)
          Hall.mu: unlocked -> locked by Ann
          Ann defers h.mu.Unlock() with h = Hall  (calls.go:41)
          Ann's seen: 0 -> 1  (calls.go:42)
Ann  calls.go:41:8  h.mu.Unlock
          Hall.mu: locked by Ann -> unlocked
          Ann's n in Hall.Visits: 1 -> 2  (calls.go:34)
          Ann returns from Hall.visit  (calls.go:35)
          Ann enters Hall.visit(h: Hall, n: 2)  (calls.go:35)
Ann  calls.go:40:2  h.mu.Lock
          Hall.count: 1 -> 3  (calls.go:43)
          Hall.mu: unlocked -> locked by Ann
          Ann defers h.mu.Unlock() with h = Hall  (calls.go:41)
          Ann's seen: 0 -> 3  (calls.go:42)
Ann  calls.go:41:8  h.mu.Unlock
          Hall.mu: locked by Ann -> unlocked
          Ann's n in Hall.Visits: 2 -> 3  (calls.go:34)
          Ann returns from Hall.visit  (calls.go:35)
          Ann enters Hall.visit(h: Hall, n: 3)  (calls.go:35)
Ann  calls.go:40:2  h.mu.Lock
          Hall.count: 3 -> 6  (calls.go:43)
          Hall.mu: unlocked -> locked by Ann
          Ann defers h.mu.Unlock() with h = Hall  (calls.go:41)
          Ann's seen: 0 -> 6  (calls.go:42)
Ann  calls.go:41:8  h.mu.Unlock
          Hall.mu: locked by Ann -> unlocked
          Ann returns
`},
		"contents on several lines": {(*Hall).Rewrite, `
Ann  calls.go:47:1  starts
          Ann enters Hall.Rewrite(h: Hall)
Ann  calls.go:48:2  h.mu.Lock
          Hall.items: [1, 2, 3] of []int#1 -> []int#1[0:2]  (calls.go:50)
          Hall.word: {} -> {a: 4, b: 7}  (calls.go:52, 53)
          Hall.items[0]: 1 -> 8  (calls.go:49)
          Hall.items[1]: 2 -> 9  (calls.go:51)
          Hall.mu: unlocked -> locked by Ann
Ann  calls.go:54:2  h.mu.Unlock
          Hall.mu: locked by Ann -> unlocked
          Ann returns
`},
		"a result in a sum": {(*Hall).Sum, `
Ann  calls.go:58:1  starts
          Ann enters Hall.Sum(h: Hall)
          Ann enters Hall.fetch(h: Hall)  (calls.go:59)
Ann  calls.go:64:2  h.mu.Lock
          Hall.mu: unlocked -> locked by Ann
          Ann is about to return 1 from Hall.fetch  (calls.go:66)
          Ann defers h.mu.Unlock() with h = Hall  (calls.go:65)
Ann  calls.go:65:8  h.mu.Unlock
          Hall.mu: locked by Ann -> unlocked
          Ann has the result of h.fetch(), not used yet: 1  (calls.go:59)
          Ann enters Hall.zero(h: Hall)  (calls.go:59)
Ann  calls.go:70:2  h.mu.Lock
          Hall.mu: unlocked -> locked by Ann
Ann  calls.go:71:2  h.mu.Unlock
          Hall.count: 0 -> 4  (calls.go:59)
          Hall.code: 0 -> 1  (calls.go:60)
          Hall.mu: locked by Ann -> unlocked
          Ann returns
`},
		"a parameter that is zero": {(*Hall).Offers, `
Ann  calls.go:123:1  starts
          Ann enters Hall.Offers(h: Hall)
Ann  calls.go:124:2  h.mu.Lock
          Hall.mu: unlocked -> locked by Ann
          Ann enters Hall.offer(h: Hall, n)  (calls.go:125)
          Ann's n is 0  (calls.go:125)
Ann  calls.go:132:2  h.mu.Unlock
          Hall.mu: locked by Ann -> unlocked
          Ann returns
`},
		"a file named like another": {(*Hall).Fill, `
Ann  own_hall.go:10:1  starts
          Ann enters Hall.Fill(h: Hall)
Ann  own_hall.go:11:2  h.mu.Lock
          Hall.count: 0 -> 5  (hall.go:11)
          Hall.code: 0 -> 3  (hall.go:10)
          Hall.mu: unlocked -> locked by Ann
Ann  own_hall.go:13:2  h.mu.Unlock
          Hall.mu: locked by Ann -> unlocked
          Ann returns
`},
		"a lock in a variable": {(*Hall).Private, `
Ann  calls.go:76:1  starts
          Ann enters Hall.Private(h: Hall)
Ann  calls.go:78:2  mu.Lock  (waits for the readers)
          Ann's mu: unlocked -> Ann waits to write
Ann  calls.go:78:2  mu.Lock  (has the lock)
          Hall.count: 0 -> 1  (calls.go:79)
          Ann's mu: Ann waits to write -> locked by Ann
Ann  calls.go:80:2  mu.Unlock
          Ann returns
`},
	} {
		t.Run(name, func(t *testing.T) {
			v := scenariotest.Printed(t, go2tla.Scenario[*Hall]{
				Setup: newHall, Actors: map[string]func(*Hall){"Ann": test.run}, Rules: map[string]func(*Hall) bool{"Rule": done},
			}, "Rule")
			if got, want := strings.Join(v.Steps[1:], "\n"), strings.TrimSpace(test.want); got != want {
				t.Errorf("got steps\n%s\nwant\n%s", got, want)
			}
		})
	}
}

// A read that has no name yet when its step ends shows, also where it is zero:
// that the two do not belong together is the whole bug.
func TestAnUnusedReadShows(t *testing.T) {
	v := scenariotest.Printed(t, go2tla.Scenario[*Hall]{
		Setup: newHall, Actors: map[string]func(*Hall){"Ann": (*Hall).Compare, "Bob": (*Hall).Raise},
		Rules: map[string]func(*Hall) bool{"Rule": func(h *Hall) bool { return h.code == 0 }},
	}, "Rule")
	text := strings.Join(v.Steps, "\n")
	for _, want := range []string{"Ann has the result of h.first(), not used yet: 0", "Ann is about to return 1 from Hall.last"} {
		if !strings.Contains(text, want) {
			t.Errorf("the text has no %q:\n%s", want, text)
		}
	}
}

// A writer that waits for the readers has not got the lock, also where it reaches
// it through a struct of its own.
func TestAWaitingWriterHasNoLock(t *testing.T) {
	// A caller may be called what the model calls Setup.
	for _, writer := range []string{"Writer", "Setup"} {
		v := scenariotest.Printed(t, go2tla.Scenario[*vault]{
			Setup: func() *vault { return &vault{} }, Actors: map[string]func(*vault){"Reader": (*vault).Look, writer: (*vault).Store},
			Rules: map[string]func(*vault) bool{"Rule": func(v *vault) bool { return v.gold < 2 }},
		}, "")
		want := "Reader waits at calls.go:159:2  v.mu.RLock, which " + writer + " has asked for\n" + writer + " waits at calls.go:145:2  k.to.mu.Lock, for the readers to leave"
		if got := strings.Join(v.Waiting, "\n"); got != want {
			t.Errorf("got\n%s\nwant\n%s", got, want)
		}
		if text := strings.Join(v.Steps, "\n"); strings.Contains(text, "locked by "+writer) {
			t.Errorf("the writer has the lock too early:\n%s", text)
		}
	}
}

// A caller can have the name the model has for Setup, which can leave a lock
// taken.
func TestWhoHasALock(t *testing.T) {
	for name, test := range map[string]struct {
		setup  func() *Hall
		actors map[string]func(*Hall)
		want   string
	}{
		"a variable's": {newHall, map[string]func(*Hall){"Ann": (*Hall).Twice}, "Ann waits at calls.go:87:2  mu.Lock, which Ann itself holds"},
		"Setup's": {func() *Hall { h := newHall(); h.Enter(); return h }, map[string]func(*Hall){"Setup": (*Hall).Enter},
			"Setup waits at calls.go:91:26  h.mu.Lock, held by Setup"},
	} {
		t.Run(name, func(t *testing.T) {
			v := scenariotest.Printed(t, go2tla.Scenario[*Hall]{
				Setup: test.setup, Actors: test.actors, Rules: map[string]func(*Hall) bool{"Rule": func(h *Hall) bool { return h != nil }},
			}, "")
			if got := strings.Join(v.Waiting, "\n"); got != test.want {
				t.Errorf("got %s, want %s", got, test.want)
			}
		})
	}
}
