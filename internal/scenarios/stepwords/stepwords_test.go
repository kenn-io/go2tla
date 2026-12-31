package stepwords

import (
	"strings"
	"testing"

	"go.kenn.io/go2tla"
)

func newDesk() *desk {
	return &desk{ids: []int{5}, count: map[string]int{"a": 1}, byID: map[int]*job{}, calls: make(chan int, 1)}
}

// Each kind of change in Go's words, in the shortest run in which A returns.
// That the text hides no change is tested on generated states in
// internal/steptext.
func TestStepsSayWhatChangedInGo(t *testing.T) {
	for name, test := range map[string]struct {
		actors map[string]func(*desk)
		want   string
	}{
		"slice append": {map[string]func(*desk){"A": (*desk).appends}, `
A  stepwords.go:46:1  starts
          A enters desk.appends(d: desk)
A  stepwords.go:47:2  d.mu.Lock
          desk.mu: unlocked -> locked by A
          desk.ids: [5] -> [5, 6] ([]int#1 -> []int#A.1)
A  stepwords.go:49:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
A  stepwords.go:50:2  d.mu.Lock
          desk.mu: unlocked -> locked by A
          desk.old: nil -> [6] of []int#A.1 from element 1
A  stepwords.go:52:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
          A returns
`},
		"slice write": {map[string]func(*desk){"A": (*desk).sets}, `
A  stepwords.go:55:1  starts
          A enters desk.sets(d: desk)
A  stepwords.go:56:2  d.mu.Lock
          desk.mu: unlocked -> locked by A
          desk.ids[0]: 5 -> 9
A  stepwords.go:58:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
          A returns
`},
		"map": {map[string]func(*desk){"A": (*desk).tally}, `
A  stepwords.go:73:1  starts
          A enters desk.tally(d: desk)
A  stepwords.go:74:2  d.mu.Lock
          desk.mu: unlocked -> locked by A
          new job {id: 7, next: nil}
          desk.count["a"]: 1 -> 2
          desk.byID[1] = job
A  stepwords.go:77:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
A  stepwords.go:78:2  d.mu.Lock
          desk.mu: unlocked -> locked by A
          desk.count["a"] deleted, was 2
A  stepwords.go:80:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
          A returns
`},
		"channel": {map[string]func(*desk){"A": (*desk).send, "B": (*desk).receive}, `
A  stepwords.go:83:1  starts; B  stepwords.go:88:1  starts
          A enters desk.send(d: desk)
          A holds 1.chan#2 = chan int#1
          A holds 1.sent#3: 0 -> 3
          B enters desk.receive(d: desk)
          B holds 1.chan#2 = chan int#1
A  stepwords.go:84:2  d.calls <- 3
          desk.calls buffer: [] -> [3]
          A holds 1.closing#4 = chan int#1
A  stepwords.go:85:2  close(d.calls)
          desk.calls closed: false -> true
          A returns
`},
		"two objects": {map[string]func(*desk){"A": (*desk).link}, `
A  stepwords.go:61:1  starts
          new job@stepwords.go:62 {id: 1, next: nil}
          new job@stepwords.go:63 {id: 2, next: job@stepwords.go:62}
          A enters desk.link(d: desk)
          A's a: nil -> job@stepwords.go:62
          A's b: nil -> job@stepwords.go:63
A  stepwords.go:64:2  d.mu.Lock
          desk.mu: unlocked -> locked by A
          desk.first: nil -> job@stepwords.go:63
A  stepwords.go:66:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
A  stepwords.go:67:2  d.mu.Lock
          desk.mu: unlocked -> locked by A
          desk.first: job@stepwords.go:63 -> nil
          job@stepwords.go:62.next: nil -> job@stepwords.go:63
A  stepwords.go:70:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
          A returns
`},
		"values": {map[string]func(*desk){"A": (*desk).values}, `
A  stepwords.go:95:1  starts
          new variable d = desk
          A enters desk.values(d: variable d)
          A holds 1.at = desk
A  stepwords.go:96:2  d.mu.Lock
          desk.mu: unlocked -> locked by A
          desk.in.pair[1]: 0 -> 4
          desk.any: nil -> stepwords.inner({pair: [0, 4], name: ""})
          desk.err: nil -> errClosed
          desk.run: nil -> func literal at stepwords.go:103:10 with variable d
          desk.at: 0001-01-01T00:00:00Z -> 1970-01-01T00:16:40Z
          desk.wait: 0s -> 1m30s
          desk.big: 0 -> 5000000000
          A holds 1.at#2 = desk
A  stepwords.go:104:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
          A holds 1.at#3 = desk
A  stepwords.go:105:2  d.mu.Lock
          desk.mu: unlocked -> locked by A
          desk.any: stepwords.inner({pair: [0, 4], name: ""}) -> int(3)
          desk.err: errClosed -> error
          desk.wait: 1m30s -> 30s
          desk.big: 5000000000 -> 5000000001
          new error "desk: closed" wrapping errClosed
          A holds 1.at#4 = desk
A  stepwords.go:110:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
          A returns
`},
		"atomics": {map[string]func(*desk){"A": (*desk).atomics}, `
A  stepwords.go:113:1  starts
          A enters desk.atomics(d: desk)
A  stepwords.go:114:2  d.hits.Add
          desk.hits: 0 -> 2
A  stepwords.go:115:2  d.open.Store
          desk.open: false -> true
          A returns
`},
		"read lock": {map[string]func(*desk){"A": (*desk).reads, "B": (*desk).writes}, `
A  stepwords.go:118:1  starts; B  stepwords.go:124:1  starts
          A enters desk.reads(d: desk)
          B enters desk.writes(d: desk)
A  stepwords.go:119:2  d.rw.RLock
          desk.rw: unlocked -> 1 reading
          A defers d.rw.RUnlock() with d = desk
A  stepwords.go:121:11  d.open.Load
A  stepwords.go:120:8  d.rw.RUnlock
          desk.rw: 1 reading -> unlocked
          A returns
`},
		"closure": {map[string]func(*desk){"A": (*desk).capture}, `
A  stepwords.go:129:1  starts
          new variable n = 1
          A enters desk.capture(d: desk)
          A's n is variable n
          A's add: nil -> func literal at stepwords.go:131:9 with variable n
A  stepwords.go:132:2  d.mu.Lock
          desk.mu: unlocked -> locked by A
          variable n: 1 -> 2
A  stepwords.go:134:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
A  stepwords.go:135:2  d.mu.Lock
          desk.mu: unlocked -> locked by A
          desk.done: false -> true
A  stepwords.go:137:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
          A returns
`},
		"cut expression": {map[string]func(*desk){"A": (*desk).split}, `
A  stepwords.go:142:1  starts
          A enters desk.split(d: desk)
          A enters desk.locked(d: desk)
A  stepwords.go:150:2  d.mu.Lock
          desk.mu: unlocked -> locked by A
          A holds 2.result: 0 -> 1
          A defers d.mu.Unlock() with d = desk
A  stepwords.go:151:8  d.mu.Unlock
          desk.mu: locked by A -> unlocked
          desk.in.pair[0]: 0 -> 1
A  stepwords.go:144:2  d.mu.Lock
          desk.mu: unlocked -> locked by A
          desk.done: false -> true
A  stepwords.go:146:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
          A returns
`},
		"long string": {map[string]func(*desk){"A": (*desk).rename}, `
A  stepwords.go:157:1  starts
          A enters desk.rename(d: desk)
A  stepwords.go:158:2  d.mu.Lock
          desk.mu: unlocked -> locked by A
          desk.in.name: "" -> "` + long + `one"
A  stepwords.go:160:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
A  stepwords.go:161:2  d.mu.Lock
          desk.mu: unlocked -> locked by A
          desk.in.name: "` + long + `one" -> "` + long + `two"
A  stepwords.go:163:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
          A returns
`},
	} {
		t.Run(name, func(t *testing.T) {
			v := go2tla.Scenario[*desk]{
				Setup: newDesk, Actors: test.actors,
				Rules: map[string]func(*desk) bool{"Never": func(d *desk) bool { return !go2tla.Done("A") }},
			}.ExpectViolation(t, "Never")
			if got := strings.Join(v.Steps[1:], "\n"); got != strings.TrimSpace(test.want) {
				t.Errorf("got steps\n%s\nwant\n%s", got, strings.TrimSpace(test.want))
			}
		})
	}
}

// The final state has a line for each object. State keeps the checker's text.
func TestTheFinalStateInGo(t *testing.T) {
	v := go2tla.Scenario[*desk]{
		Setup: newDesk, Actors: map[string]func(*desk){"A": (*desk).appends},
		Rules: map[string]func(*desk) bool{"Never": func(d *desk) bool { return !go2tla.Done("A") }},
	}.ExpectViolation(t, "Never")
	final := strings.Join(v.Final, "\n")
	for _, want := range []string{"[]int#A.1 [5, 6]", "ids: [5, 6]", "old: [6] of []int#A.1 from element 1", "chan int#1 {buffer: [], capacity: 1}", `map[string]int#1 {"a": 1}`} {
		if !strings.Contains(final, want) {
			t.Errorf("the final state has no %q:\n%s", want, final)
		}
		if !strings.Contains(v.Error(), want) {
			t.Errorf("the error has no %q:\n%s", want, v)
		}
	}
	if !strings.Contains(v.State["goHeap"], "e |-> <<5, 6>>") {
		t.Errorf("State does not hold the checker's text: %s", v.State["goHeap"])
	}
}
