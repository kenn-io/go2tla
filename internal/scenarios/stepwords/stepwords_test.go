package stepwords

import (
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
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
A  stepwords.go:47:1  starts
          A enters desk.appends(d: desk)
A  stepwords.go:48:2  d.mu.Lock
          desk.ids: [5] -> [5, 6] ([]int#1 -> []int#A.1)  (stepwords.go:49)
          desk.mu: unlocked -> locked by A
A  stepwords.go:50:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
A  stepwords.go:51:2  d.mu.Lock
          desk.old: nil -> [6] of []int#A.1 from element 1  (stepwords.go:52)
          desk.mu: unlocked -> locked by A
A  stepwords.go:53:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
          A returns
`},
		"slice write": {map[string]func(*desk){"A": (*desk).sets}, `
A  stepwords.go:56:1  starts
          A enters desk.sets(d: desk)
A  stepwords.go:57:2  d.mu.Lock
          desk.ids[0]: 5 -> 9  (stepwords.go:58)
          desk.mu: unlocked -> locked by A
A  stepwords.go:59:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
          A returns
`},
		"map": {map[string]func(*desk){"A": (*desk).tally}, `
A  stepwords.go:74:1  starts
          A enters desk.tally(d: desk)
A  stepwords.go:75:2  d.mu.Lock
          desk.count["a"]: 1 -> 2  (stepwords.go:76)
          desk.byID[1] = job  (stepwords.go:77)
          desk.mu: unlocked -> locked by A
          new job {id: 7}  (stepwords.go:77)
A  stepwords.go:78:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
A  stepwords.go:79:2  d.mu.Lock
          desk.count["a"] deleted, was 2  (stepwords.go:80)
          desk.mu: unlocked -> locked by A
A  stepwords.go:81:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
          A returns
`},
		"channel": {map[string]func(*desk){"A": (*desk).send, "B": (*desk).receive}, `
A  stepwords.go:84:1  starts; B  stepwords.go:89:1  starts
          A enters desk.send(d: desk)
          B enters desk.receive(d: desk)
A  stepwords.go:85:2  d.calls <- 3
          desk.calls buffer: [] -> [3]
A  stepwords.go:86:2  close(d.calls)
          desk.calls closed: false -> true
          A returns
`},
		"two objects": {map[string]func(*desk){"A": (*desk).link}, `
A  stepwords.go:62:1  starts
          new job@stepwords.go:63 {id: 1}
          new job@stepwords.go:64 {id: 2, next: job@stepwords.go:63}
          A enters desk.link(d: desk)
          A's a: nil -> job@stepwords.go:63
          A's b: nil -> job@stepwords.go:64
A  stepwords.go:65:2  d.mu.Lock
          desk.first: nil -> job@stepwords.go:64  (stepwords.go:66)
          desk.mu: unlocked -> locked by A
A  stepwords.go:67:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
A  stepwords.go:68:2  d.mu.Lock
          desk.first: job@stepwords.go:64 -> nil  (stepwords.go:70)
          job@stepwords.go:63.next: nil -> job@stepwords.go:64  (stepwords.go:69)
          desk.mu: unlocked -> locked by A
A  stepwords.go:71:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
          A returns
`},
		"values": {map[string]func(*desk){"A": (*desk).values}, `
A  stepwords.go:96:1  starts
          new variable d = desk
          A enters desk.values(d)
          A's d is variable d
A  stepwords.go:97:2  d.mu.Lock
          desk.in.pair[1]: 0 -> 4  (stepwords.go:98)
          desk.any: nil -> inner{pair: [0, 4]}  (stepwords.go:99)
          desk.err: nil -> errClosed  (stepwords.go:100)
          desk.run: nil -> func literal at stepwords.go:104:10 with variable d
          desk.at: 0001-01-01T00:00:00Z -> 1970-01-01T00:16:40Z  (stepwords.go:101)
          desk.wait: 0s -> 1m30s  (stepwords.go:102)
          desk.big: 0 -> 5000000000  (stepwords.go:103)
          desk.mu: unlocked -> locked by A
A  stepwords.go:105:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
A  stepwords.go:106:2  d.mu.Lock
          desk.any: inner{pair: [0, 4]} -> int(3)  (stepwords.go:107)
          desk.err: errClosed -> error  (stepwords.go:108)
          desk.wait: 1m30s -> 30s  (stepwords.go:109)
          desk.big: 5000000000 -> 5000000001  (stepwords.go:110)
          desk.mu: unlocked -> locked by A
          new error "desk: closed" wrapping errClosed  (stepwords.go:108)
A  stepwords.go:111:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
          A returns
`},
		"atomics": {map[string]func(*desk){"A": (*desk).atomics}, `
A  stepwords.go:114:1  starts
          A enters desk.atomics(d: desk)
A  stepwords.go:115:2  d.hits.Add
          desk.hits: 0 -> 2
A  stepwords.go:116:2  d.open.Store
          desk.open: false -> true
          A returns
`},
		"read lock": {map[string]func(*desk){"A": (*desk).reads, "B": (*desk).writes}, `
A  stepwords.go:119:1  starts; B  stepwords.go:125:1  starts
          A enters desk.reads(d: desk)
          B enters desk.writes(d: desk)
A  stepwords.go:120:2  d.rw.RLock
          desk.rw: unlocked -> 1 reading
          A defers d.rw.RUnlock() with d = desk  (stepwords.go:121)
A  stepwords.go:122:11  d.open.Load
A  stepwords.go:121:8  d.rw.RUnlock
          desk.rw: 1 reading -> unlocked
          A returns
`},
		"closure": {map[string]func(*desk){"A": (*desk).capture}, `
A  stepwords.go:130:1  starts
          new variable n = 1  (stepwords.go:131)
          A enters desk.capture(d: desk)
          A's n is variable n  (stepwords.go:131)
          A's add: nil -> func literal at stepwords.go:132:9 with variable n
A  stepwords.go:133:2  d.mu.Lock
          variable n: 1 -> 2  (stepwords.go:132)
          desk.mu: unlocked -> locked by A
A  stepwords.go:135:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
A  stepwords.go:136:2  d.mu.Lock
          desk.done: false -> true  (stepwords.go:137)
          desk.mu: unlocked -> locked by A
A  stepwords.go:138:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
          A returns
`},
		"cut expression": {map[string]func(*desk){"A": (*desk).split}, `
A  stepwords.go:143:1  starts
          A enters desk.split(d: desk)
          A enters desk.locked(d: desk)  (stepwords.go:144)
A  stepwords.go:151:2  d.mu.Lock
          desk.mu: unlocked -> locked by A
          A is about to return 1 from desk.locked  (stepwords.go:153)
          A defers d.mu.Unlock() with d = desk  (stepwords.go:152)
A  stepwords.go:152:8  d.mu.Unlock
          desk.in.pair[0]: 0 -> 1  (stepwords.go:144)
          desk.mu: locked by A -> unlocked
A  stepwords.go:145:2  d.mu.Lock
          desk.done: false -> true  (stepwords.go:146)
          desk.mu: unlocked -> locked by A
A  stepwords.go:147:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
          A returns
`},
		"long string": {map[string]func(*desk){"A": (*desk).rename}, `
A  stepwords.go:158:1  starts
          A enters desk.rename(d: desk)
A  stepwords.go:159:2  d.mu.Lock
          desk.in.name: "" -> "` + long + `one"  (stepwords.go:160)
          desk.mu: unlocked -> locked by A
A  stepwords.go:161:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
A  stepwords.go:162:2  d.mu.Lock
          desk.in.name: "` + long + `one" -> "` + long + `two"  (stepwords.go:163)
          desk.mu: unlocked -> locked by A
A  stepwords.go:164:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
          A returns
`},
		"one new array in two fields": {map[string]func(*desk){"A": (*desk).share}, `
A  stepwords.go:171:1  starts
          A enters desk.share(d: desk)
          A's ids: nil -> [1]  (stepwords.go:172)
A  stepwords.go:173:2  d.mu.Lock
          desk.ids: [5] -> [1] ([]int#1 -> []int#A.1)  (stepwords.go:174)
          desk.old: nil -> [1] of []int#A.1  (stepwords.go:174)
          desk.mu: unlocked -> locked by A
A  stepwords.go:175:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
          A returns
`},
		"two new arrays": {map[string]func(*desk){"A": (*desk).own}, `
A  stepwords.go:178:1  starts
          A enters desk.own(d: desk)
A  stepwords.go:179:2  d.mu.Lock
          desk.ids: [5] -> [1] ([]int#1 -> []int@stepwords.go:180:27#A.1)
          desk.old: nil -> [1]  (stepwords.go:180)
          desk.mu: unlocked -> locked by A
A  stepwords.go:181:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
          A returns
`},
		"changed parameter": {map[string]func(*desk){"A": (*desk).bumps}, `
A  stepwords.go:194:1  starts
          A enters desk.bumps(d: desk)
          A enters desk.bump(d: desk, n)
          A's n is 2  (stepwords.go:186)
          A's sum: 0 -> 3  (stepwords.go:187)
A  stepwords.go:188:2  d.mu.Lock
          desk.in.pair[0]: 0 -> 3  (stepwords.go:189)
          desk.mu: unlocked -> locked by A
A  stepwords.go:190:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
          A returns
`},
		"slice in a map": {map[string]func(*desk){"A": (*desk).inMap}, `
A  stepwords.go:196:1  starts
          A enters desk.inMap(d: desk)
A  stepwords.go:197:2  d.mu.Lock
          desk.named: nil -> map[string][]int#A.1  (stepwords.go:198)
          desk.mu: unlocked -> locked by A
          new map[string][]int#A.1 {"a": [1]}  (stepwords.go:198)
A  stepwords.go:199:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
A  stepwords.go:200:2  d.mu.Lock
          []int#A.1[0]: 1 -> 2  (stepwords.go:201)
          desk.mu: unlocked -> locked by A
A  stepwords.go:202:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
          A returns
`},
		"slice moved on": {map[string]func(*desk){"A": (*desk).shift}, `
A  stepwords.go:206:1  starts
          A enters desk.shift(d: desk)
A  stepwords.go:207:2  d.mu.Lock
          desk.ids: [5] -> [1] ([]int#1 -> []int#A.1)  (stepwords.go:208)
          desk.mu: unlocked -> locked by A
          new []int#A.1 [1, 2]  (stepwords.go:208)
A  stepwords.go:209:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
A  stepwords.go:210:2  d.mu.Lock
          desk.ids: [1] of []int#A.1 -> []int#A.1[1:2]  (stepwords.go:211)
          []int#A.1[1]: 2 -> 1  (stepwords.go:212)
          desk.mu: unlocked -> locked by A
A  stepwords.go:213:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
          A returns
`},
		"two captured variables": {map[string]func(*desk){"A": (*desk).captureTwo}, `
A  stepwords.go:216:1  starts
          new int#A.1 = 1  (stepwords.go:217)
          new int#A.2 = 2  (stepwords.go:217)
          A enters desk.captureTwo(d: desk)
          A's a is int#A.1  (stepwords.go:217)
          A's b is int#A.2  (stepwords.go:217)
          A's add: nil -> func literal at stepwords.go:218:9 with int#A.1, int#A.2
A  stepwords.go:219:2  d.mu.Lock
          int#A.1: 1 -> 2  (stepwords.go:218)
          int#A.2: 2 -> 4  (stepwords.go:218)
          desk.mu: unlocked -> locked by A
A  stepwords.go:221:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
          A returns
`},
		"slice in an interface": {map[string]func(*desk){"A": (*desk).boxed}, `
A  stepwords.go:231:1  starts
          A enters desk.boxed(d: desk)
          A's ids: nil -> [1]  (stepwords.go:232)
A  stepwords.go:233:2  d.mu.Lock
          desk.any: nil -> []int([1] of []int#A.1)  (stepwords.go:234)
          desk.mu: unlocked -> locked by A
A  stepwords.go:235:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
A  stepwords.go:236:2  d.mu.Lock
          A's ids[0] ([]int#A.1): 1 -> 2  (stepwords.go:237)
          desk.mu: unlocked -> locked by A
A  stepwords.go:238:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
          A returns
`},
		"address argument": {map[string]func(*desk){"A": (*desk).raises}, `
A  stepwords.go:249:1  starts
          A enters desk.raises(d: desk)
          A enters raise(d: desk, in, by: 2)
A  stepwords.go:244:2  d.mu.Lock
          desk.in.pair[0]: 0 -> 2  (stepwords.go:245)
          desk.mu: unlocked -> locked by A
A  stepwords.go:246:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
          A returns
`},
		"table read": {map[string]func(*desk){"A": (*desk).label}, `
A  stepwords.go:224:1  starts
          A enters desk.label(d: desk)
A  stepwords.go:225:2  d.mu.Lock
          desk.in.name: "" -> "small"  (stepwords.go:226)
          desk.mu: unlocked -> locked by A
A  stepwords.go:227:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
          A returns
`},
		"nil argument": {map[string]func(*desk){"A": (*desk).givesNil}, `
A  stepwords.go:257:1  starts
          A enters desk.givesNil(d: desk)
          A enters desk.none(d: desk, j: nil)
A  stepwords.go:252:2  d.mu.Lock
          desk.mu: unlocked -> locked by A
A  stepwords.go:254:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
          A returns
`},
		"slice argument written": {map[string]func(*desk){"A": (*desk).fills}, `
A  stepwords.go:268:1  starts
          new []int#A.1 [2]  (stepwords.go:268, 262)
          A enters desk.fills(d: desk)
          A enters desk.fill(d: desk, ids)
          A's ids is []int#A.1[0:1]
A  stepwords.go:263:2  d.mu.Lock
          desk.ids: [5] -> [2] ([]int#1 -> []int#A.1)  (stepwords.go:264)
          desk.mu: unlocked -> locked by A
A  stepwords.go:265:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
          A returns
`},
		"slice argument read": {map[string]func(*desk){"A": (*desk).looks}, `
A  stepwords.go:277:1  starts
          A enters desk.looks(d: desk)
          A enters desk.look(d: desk, ids)
          A's ids is [5] of []int#1
A  stepwords.go:272:2  d.mu.Lock
          desk.done: false -> true  (stepwords.go:273)
          desk.mu: unlocked -> locked by A
A  stepwords.go:274:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
          A returns
`},
		"deferred slice": {map[string]func(*desk){"A": (*desk).later}, `
A  stepwords.go:282:1  starts
          new []int#A.1 [2]  (stepwords.go:283, 285)
          A enters desk.later(d: desk)
          A's ids in desk.later: nil -> []int#A.1[0:1]  (stepwords.go:283)
          A keeps for a deferred call ids: nil -> []int#A.1[0:1]  (stepwords.go:284)
          A defers d.keep(ids, d.in.pair[0] + 3) with d.keep = desk, d.in.pair[0] + 3 = 3  (stepwords.go:284)
A  stepwords.go:286:2  d.mu.Lock
          desk.mu: unlocked -> locked by A
A  stepwords.go:287:2  d.mu.Unlock
          desk.mu: locked by A -> unlocked
          A returns
`},
	} {
		t.Run(name, func(t *testing.T) {
			v := scenariotest.Printed(t, go2tla.Scenario[*desk]{
				Setup: newDesk, Actors: test.actors,
				Rules: map[string]func(*desk) bool{"Never": func(d *desk) bool { return !go2tla.Done("A") }},
			}, "Never")
			if got := strings.Join(v.Steps[1:], "\n"); got != strings.TrimSpace(test.want) {
				t.Errorf("got steps\n%s\nwant\n%s", got, strings.TrimSpace(test.want))
			}
		})
	}
}

// The final state has a line for each object that a step changed, and counts
// the others. State keeps the checker's text.
func TestTheFinalStateInGo(t *testing.T) {
	v := scenariotest.Printed(t, go2tla.Scenario[*desk]{
		Setup: newDesk, Actors: map[string]func(*desk){"A": func(d *desk) { d.appends(); d.tally(); d.send() }},
		Rules: map[string]func(*desk) bool{"Never": func(d *desk) bool { return !go2tla.Done("A") }},
	}, "Never")
	final := strings.Join(v.Final, "\n")
	for _, want := range []string{"[]int#A.1 [5, 6]", "ids: [5, 6]", "old: [6] of []int#A.1 from element 1", "chan int#1 {buffer: [3], capacity: 1", "map[string]int#1 {}", "map[int]*job#1 {1: job}", "(objects that no step changed, not shown: 1)"} {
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
