package longsteps

import (
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func lines(text string) string { return strings.TrimSpace(text) }

func compare(t testing.TB, what string, got []string, want string) {
	t.Helper()
	if text := strings.Join(got, "\n"); text != lines(want) {
		t.Errorf("got %s\n%s\nwant\n%s", what, text, lines(want))
	}
}

// The whole text of a failure in a service with large values, two copies of
// one caller and a read-write lock.
func TestALongFailureKeepsWhatAReaderNeeds(t *testing.T) {
	v := scenariotest.Printed(t, go2tla.Scenario[*service]{
		Setup:  newService,
		Actors: map[string]func(*service){"Client": client, "Second": client, "Admin": admin},
		Rules:  map[string]func(*service) bool{"NoTunnelOnAGoneLease": noTunnelOnAGoneLease},
	}, "NoTunnelOnAGoneLease")
	compare(t, "steps", v.Steps[1:], `
Admin  longsteps.go:149:1  starts; Client  longsteps.go:144:1  starts; Second  longsteps.go:144:1  starts
          Admin enters admin(s: service)
          Admin enters service.revoke(s: service, name: "eu")
          Admin enters service.move(s: service, to: draining (4))  (longsteps.go:130)
          Client enters client(s: service)
          Client's ctx in client: nil -> context with peerKey{} = "client"  (longsteps.go:145)
          Client enters service.open(s: service, ctx: context with peerKey{} = "client",
              r: {name: "eu", peer: "client", wanted: 1})  (longsteps.go:146)
          Client enters service.admit(s: service, ctx: context with peerKey{} = "client",
              r: {name: "eu", peer: "client", wanted: 1})  (longsteps.go:118)
          Client enters service.lookup(s: service, r: {name: "eu", peer: "client", wanted: 1})  (longsteps.go:108)
          Second enters client(s: service)
          Second's ctx in client: nil -> context with peerKey{} = "client"  (longsteps.go:145)
          Second enters service.open(s: service, ctx: context with peerKey{} = "client",
              r: {name: "eu", peer: "client", wanted: 1})  (longsteps.go:146)
          Second enters service.admit(s: service, ctx: context with peerKey{} = "client",
              r: {name: "eu", peer: "client", wanted: 1})  (longsteps.go:118)
          Second enters service.lookup(s: service, r: {name: "eu", peer: "client", wanted: 1})  (longsteps.go:108)
Admin  longsteps.go:139:2  s.mu.Lock  (waits for the readers)
          service.mu: unlocked -> Admin waits to write
Admin  longsteps.go:139:2  s.mu.Lock  (has the lock)
          service.phase: ready (3) -> draining (4)  (longsteps.go:141)
          service.mu: Admin waits to write -> locked by Admin
          Admin defers s.mu.Unlock() with s = service  (longsteps.go:140)
Admin  longsteps.go:140:8  s.mu.Unlock
          service.mu: locked by Admin -> unlocked
Client  longsteps.go:97:2  s.mu.RLock
          service.mu: unlocked -> 1 reading
          Client is about to return {owner: "eu", version: 3, limit: 2, ttl: 1m0s} from service.lookup  (longsteps.go:103)
          Client defers s.mu.RUnlock() with s = service  (longsteps.go:98)
          Client's found: nil -> lease  (longsteps.go:99)
          Client's ok: false -> true  (longsteps.go:99)
Admin  longsteps.go:131:2  s.mu.Lock  (waits for the readers)
          service.mu: 1 reading -> 1 reading, Admin waits to write
Client  longsteps.go:98:8  s.mu.RUnlock
          service.mu: 1 reading, Admin waits to write -> Admin waits to write
          Client's a: {} -> {lease: {owner: "eu", version: 3, attempt: 1, limit: 2, ttl: 1m0s}, granted: true}  (longsteps.go:118)
Admin  longsteps.go:131:2  s.mu.Lock  (has the lock)
          service.leases["eu"] deleted, was lease  (longsteps.go:132)
          service.mu: Admin waits to write -> locked by Admin
Admin  longsteps.go:134:2  s.mu.Unlock
          service.mu: locked by Admin -> unlocked
          Admin enters service.move(s: service, to: checking (2))  (longsteps.go:135)
Client  longsteps.go:119:2  s.mu.Lock  (waits for the readers)
          service.mu: unlocked -> Client waits to write
Client  longsteps.go:119:2  s.mu.Lock  (has the lock)
          service.tunnels: 0 -> 1  (longsteps.go:125)
          service.mu: Client waits to write -> locked by Client
          Client defers s.mu.Unlock() with s = service  (longsteps.go:120)
`)
	compare(t, "the final state", v.Final, `
map[string]*lease#1 {}
service {mu: locked by Client, phase: draining (4), leases: map[string]*lease#1, tunnels: 1,
          stop: func sync.OnceFunc at longsteps.go:87:126 with sync.OnceFunc, func literal at longsteps.go:87:140}
(objects that no step changed, not shown: 3)
`)
}

// Two callers read that there is room before either takes it. Each read gives
// the zero value, and is all there is to see of the bug.
func TestAReadOfAZeroValueShows(t *testing.T) {
	v := scenariotest.Printed(t, twoClaims(), "OneSeat")
	compare(t, "steps", v.Steps[1:], `
A  fakes_test.go:45:9  starts; B  fakes_test.go:46:9  starts
          A enters function literal(s: seats)
          A enters seats.claim(s: seats, name: "a")
          B enters function literal(s: seats)
          B enters seats.claim(s: seats, name: "b")
A  seats.go:20:2  s.mu.Lock
          seats.mu: unlocked -> locked by A
          A's full is false  (seats.go:21)
          A's held is false  (seats.go:22)
A  seats.go:23:2  s.mu.Unlock
          seats.mu: locked by A -> unlocked
B  seats.go:20:2  s.mu.Lock
          seats.mu: unlocked -> locked by B
          B's full is false  (seats.go:21)
          B's held is false  (seats.go:22)
B  seats.go:23:2  s.mu.Unlock
          seats.mu: locked by B -> unlocked
A  seats.go:27:2  s.mu.Lock
          seats.taken: nil -> ["a"]  (seats.go:28)
          seats.mu: unlocked -> locked by A
A  seats.go:30:2  s.mu.Unlock
          seats.mu: locked by A -> unlocked
          A returns
B  seats.go:27:2  s.mu.Lock
          seats.taken: ["a"] -> ["a", "b"]  (seats.go:28)
          seats.over: false -> true  (seats.go:29)
          seats.mu: unlocked -> locked by B
`)
}

// A variable that got a zero says so only where its assignment ran.
func TestAnAssignmentThatDidNotRunIsNotStated(t *testing.T) {
	for _, test := range []struct {
		run  func(*seats)
		says bool
	}{
		{func(s *seats) { s.resize(false) }, false},
		{func(s *seats) { s.resize(true) }, true},
	} {
		v := scenariotest.Printed(t, go2tla.Scenario[*seats]{
			Setup:  func() *seats { return &seats{max: 1} },
			Actors: map[string]func(*seats){"A": test.run},
			Rules:  map[string]func(*seats) bool{"Never": func(*seats) bool { return !go2tla.Done("A") }},
		}, "Never")
		if text := strings.Join(v.Steps, "\n"); strings.Contains(text, "A's by is 0  (seats.go:69)") != test.says || strings.Contains(text, "A's by") != test.says {
			t.Errorf("want a line for by: %v\n%s", test.says, text)
		}
	}
}

// The locks of a fake are lines of the test. Each names the call in the code
// under check that leads to it, and so does what the fake writes. The fake's
// own variables that hold zero stay out.
func TestAStepInAFakeNamesTheCallThatLeadsThere(t *testing.T) {
	v := scenariotest.Printed(t, twoCounts(), "BothCount")
	compare(t, "steps", v.Steps[1:], `
A  fakes_test.go:56:9  starts
          A enters function literal(c: tally)
          A enters counts.add(c: counts, key: "a")
          A enters fakeTable.read(f: fakeTable, key: "a")  (seats.go:43)
A  fakes_test.go:19:2  f.mu.Lock  (called from seats.go:43:7)
          fakeTable.mu: unlocked -> locked by A
          A defers f.mu.Unlock() with f = fakeTable
A  fakes_test.go:20:8  f.mu.Unlock  (called from seats.go:43:7)
          fakeTable.mu: locked by A -> unlocked
          A's n in counts.add is 0
          A enters fakeTable.write(f: fakeTable, key: "a", n: 1)  (seats.go:44)
B  fakes_test.go:57:9  starts
          B enters function literal(c: tally)
          B enters counts.add(c: counts, key: "a")
          B enters fakeTable.read(f: fakeTable, key: "a")  (seats.go:43)
B  fakes_test.go:19:2  f.mu.Lock  (called from seats.go:43:7)
          fakeTable.mu: unlocked -> locked by B
          B defers f.mu.Unlock() with f = fakeTable
B  fakes_test.go:20:8  f.mu.Unlock  (called from seats.go:43:7)
          fakeTable.mu: locked by B -> unlocked
          B's n in counts.add is 0
          B enters fakeTable.write(f: fakeTable, key: "a", n: 1)  (seats.go:44)
A  fakes_test.go:26:2  f.mu.Lock  (called from seats.go:44:2)
          fakeTable.rows["a"]: 0 -> 1
          fakeTable.mu: unlocked -> locked by A
A  fakes_test.go:28:2  f.mu.Unlock  (called from seats.go:44:2)
          fakeTable.mu: locked by A -> unlocked
          A returns
B  fakes_test.go:26:2  f.mu.Lock  (called from seats.go:44:2)
          fakeTable.mu: unlocked -> locked by B
B  fakes_test.go:28:2  f.mu.Unlock  (called from seats.go:44:2)
          fakeTable.mu: locked by B -> unlocked
          B returns
`)
	compare(t, "the final state", v.Final, `
fakeTable {rows: map[string]int#1}
map[string]int#1 {"a": 1}
(objects that no step changed, not shown: 2)
`)
}

// A deadlock names who has the lock, and says where no caller is left to let
// go of it.
func TestADeadlockSaysWhoHasTheLock(t *testing.T) {
	spend := func(callers ...string) func(testing.TB) *go2tla.Violation {
		return func(t testing.TB) *go2tla.Violation {
			actors := map[string]func(*quota){
				"A":     func(q *quota) { q.spend() },
				"B":     func(q *quota) { q.spend() },
				"Twice": func(q *quota) { q.spend(); q.spend() },
			}
			for name := range actors {
				if !slices.Contains(callers, name) {
					delete(actors, name)
				}
			}
			return go2tla.Scenario[*quota]{
				Setup: func() *quota { return &quota{} }, Actors: actors,
				Rules: map[string]func(*quota) bool{"NoDebt": func(q *quota) bool { return q.left >= 0 }},
			}.ExpectViolation(t, "")
		}
	}
	for name, test := range map[string]struct {
		run  func(testing.TB) *go2tla.Violation
		want string
	}{
		"a caller that returned": {spend("A", "B"), `B waits at seats.go:55:2  q.mu.Lock, held by A, which has returned`},
		"the caller itself":      {spend("Twice"), `Twice waits at seats.go:55:2  q.mu.Lock, which Twice itself holds`},
		"a writer that waits": {func(t testing.TB) *go2tla.Violation {
			return go2tla.Scenario[*board]{
				Setup: func() *board { return &board{} },
				Actors: map[string]func(*board){
					"Reader": func(b *board) { b.readTwice() },
					"Writer": func(b *board) { b.write("new") },
				},
				Rules: map[string]func(*board) bool{"Known": func(b *board) bool { return b.text == "" || b.text == "new" }},
			}.ExpectViolation(t, "")
		}, `
Reader waits at seats.go:85:2  b.mu.RLock, which Writer has asked for
Writer waits at seats.go:91:2  b.mu.Lock, for the readers to leave`},
		"a writer that waits for another lock": {func(t testing.TB) *go2tla.Violation {
			v := scenariotest.Printed(t, go2tla.Scenario[*pair]{
				Setup: func() *pair { return &pair{} },
				Actors: map[string]func(*pair){
					"Down": func(p *pair) { p.down() },
					"Up":   func(p *pair) { p.up() },
				},
				Rules: map[string]func(*pair) bool{"Any": func(p *pair) bool { return p != nil }},
			}, "")
			compare(t, "the final state", v.Final, `pair {outer: locked by Down, inner: 1 reading, Down waits to write}`)
			return v
		}, `
Down waits at seats.go:121:2  p.inner.Lock, for the readers to leave
Up waits at seats.go:128:2  p.outer.RLock, held by Down`},
	} {
		t.Run(name, func(t *testing.T) { compare(t, "callers", test.run(t).Waiting, test.want) })
	}
}

// A caller in a loop can end a step where it began. Its reads show in its own
// steps, and none shows in the step of another caller.
func TestAReadShowsInTheStepThatMadeIt(t *testing.T) {
	check := go2tla.Scenario[*poll]{
		Setup:  func() *poll { return &poll{} },
		Actors: map[string]func(*poll){"A": (*poll).wait, "B": (*poll).hit},
		Rules:  map[string]func(*poll) bool{"Never": func(*poll) bool { return !go2tla.Done("A") || !go2tla.Done("B") }},
	}
	compare(t, "steps", scenariotest.Printed(t, check, "Never").Steps[1:], `
B  seats.go:111:1  starts
          B enters poll.hit(p: poll)
A  seats.go:102:1  starts
          A enters poll.wait(p: poll)
B  seats.go:112:2  p.ended.Store
          poll.ended: false -> true
B  seats.go:113:2  p.hits.Add
          poll.hits: 0 -> 1
          B returns
A  seats.go:104:11  p.hits.Load
          A returns
`)
	check.Actors = map[string]func(*poll){"A": (*poll).wait}
	check.Rules = map[string]func(*poll) bool{"Never": func(*poll) bool { return !go2tla.Done("A") }}
	compare(t, "steps", scenariotest.Printed(t, check, "Never").Steps[1:], `
A  seats.go:102:1  starts
          A enters poll.wait(p: poll)
A  seats.go:104:11  p.hits.Load
          A's seen is 0
A  seats.go:104:11  p.hits.Load
          A's seen is 0
A  seats.go:104:11  p.hits.Load
          A returns
`)
}

// A rule that Setup breaks has no steps, so the final state shows all there is.
func TestARuleSetupBreaksShowsTheState(t *testing.T) {
	v := go2tla.Scenario[*quota]{
		Setup:  func() *quota { return &quota{left: -1} },
		Actors: map[string]func(*quota){"A": func(q *quota) { q.spend() }},
		Rules:  map[string]func(*quota) bool{"NoDebt": func(q *quota) bool { return q.left >= 0 }},
	}.ExpectViolation(t, "NoDebt")
	compare(t, "the final state", v.Final, `quota {left: -1}`)
}

// The steps of an expected violation name no Go lines, and do not change. Its
// text has them, whoever asks for it and when: twice, from several goroutines,
// and after the test that found it. It is that of a check nobody expected to fail.
func TestAnExpectedViolationIsToldWhenPrinted(t *testing.T) {
	var v *go2tla.Violation
	if !t.Run("the test that finds it", func(t *testing.T) { v = twoClaims().ExpectViolation(t, "OneSeat") }) || v == nil {
		return
	}
	steps, final := slices.Clone(v.Steps), slices.Clone(v.Final)
	placed := regexp.MustCompile(` -> .*  \(seats\.go:`)
	if text := strings.Join(slices.Concat(steps, final), "\n"); placed.MatchString(text) ||
		!strings.Contains(text, " -> ") || !strings.Contains(text, "The text of Error has them") {
		t.Errorf("want the changes, no line, and where to find those:\n%s", text)
	}
	var texts [4]string
	var all sync.WaitGroup
	for i := range texts {
		all.Go(func() { texts[i] = v.Error() })
	}
	all.Wait()
	want := scenariotest.Printed(t, twoClaims(), "OneSeat").Error()
	if !placed.MatchString(want) {
		t.Errorf("no line in\n%s", want)
	}
	for _, text := range texts {
		if text != want {
			t.Errorf("got\n%s\nwant\n%s", text, want)
		}
	}
	if !slices.Equal(v.Steps, steps) || !slices.Equal(v.Final, final) {
		t.Errorf("the fields changed:\n%s", strings.Join(v.Steps, "\n"))
	}
}
