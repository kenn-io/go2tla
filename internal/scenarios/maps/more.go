package maps

import "sync"

// This file holds the fixtures added after maps.go.

type tree map[string]tree

// A map may hold maps of its own type.
func (b *box) mapOfItself() {
	t := tree{}
	t["a"] = tree{}
	t["a"]["b"] = nil
	b.out = len(t)*40 + len(t["a"])*2
}

func (b *box) mapOfItselfControl() {
	t := tree{}
	t["a"] = tree{}
	b.out = len(t)*40 + len(t["a"])*2
}

// The map of a place is found before the statement assigns to anything, so
// the 42 goes into the map m held first.
func (b *box) storeBeforeItsMap() {
	old := map[string]int{}
	other := map[string]int{}
	m := old
	m, m["a"] = other, 42
	b.out = old["a"] + len(other) + len(m)
}

func (b *box) storeBeforeItsMapControl() {
	old := map[string]int{}
	other := map[string]int{}
	m := old
	m = other
	m["a"] = 42
	b.out = old["a"] + len(other) + len(m)
}

// The key of a place is found before the statement assigns to anything
// too, so the 42 goes under the key the variable held first.
func (b *box) storeBeforeItsKey() {
	m := map[string]int{}
	key := "a"
	key, m[key] = "b", 42
	b.out = m["a"] - m["b"]
}

func (b *box) storeBeforeItsKeyControl() {
	m := map[string]int{}
	key := "a"
	key = "b"
	m[key] = 42
	b.out = m["a"] - m["b"]
}

// Two entries of a literal with one key: Go does not say which value the
// map keeps.
func (b *box) twoEntriesOneKey() {
	k := "a"
	m := map[string]int{k: 10, k: 20}
	b.out = m["a"]
}

func (b *box) twoEntriesTwoKeys() {
	k := "a"
	j := "b"
	m := map[string]int{k: 42, j: 20}
	b.out = m["a"]
}

type slot struct{ v int }

type shelf struct {
	out   int
	byKey map[string]int
	kept  *slot
}

// drop takes the key a out of the map and returns 0.
func (s *shelf) drop() int {
	delete(s.byKey, "a")
	return 0
}

// dropAndKeep takes the key a out of the map and returns a place.
func (s *shelf) dropAndKeep() *slot {
	delete(s.byKey, "a")
	return s.kept
}

// fillAndKeep puts the key b into the map and returns a place.
func (s *shelf) fillAndKeep() *slot {
	s.byKey["b"] = 7
	return s.kept
}

// swap puts another map in the shelf's place and returns the key a.
func (s *shelf) swap() string {
	s.byKey = map[string]int{"a": 9}
	return "a"
}

// Go does not say whether an entry is read before a call beside it or
// after. Each function below has two results.

func (s *shelf) readBesideADrop() {
	s.out = s.byKey["a"] + s.drop()
}

// lenBesideADrop reads the length before the call: gc reads it where it
// is written among the calls.
func (s *shelf) lenBesideADrop() {
	s.out = len(s.byKey) + s.drop()
}

// lenAfterADrop reads it after the call.
func (s *shelf) lenAfterADrop() {
	s.out = s.drop() + len(s.byKey)
}

// fill puts the key b into the map and returns 0.
func (s *shelf) fill() int {
	s.byKey["b"] = 7
	return 0
}

type counts struct{ before, at, after int }

// lenAmongCalls reads the length between a drop and a fill: it sees the
// first and not the second.
func (s *shelf) lenAmongCalls() {
	c := counts{before: s.fill(), at: len(s.byKey), after: s.drop()}
	s.out = c.at*10 + len(s.byKey)
}

// lenInArguments passes the length beside calls.
func (s *shelf) lenInArguments() {
	s.out = sum3(s.drop(), len(s.byKey)*10, s.fill())
}

func sum3(a, b, c int) int { return a + b + c }

// lenApart reads the length in a statement of its own.
func (s *shelf) lenApart() {
	n := len(s.byKey)
	s.out = n + s.drop()
}

// The call is the index itself, and it replaces the map. The map is found
// after the call, so the entry is read from the new one.
func (s *shelf) indexThatReplacesTheMap() {
	s.out = s.byKey[s.swap()]
}

// The value of an entry and whether the map holds it are read together.
// The results are the value with a 1 after it when the map held the key.

func (s *shelf) readBothBesideADrop() {
	var held bool
	s.dropAndKeep().v, held = s.byKey["a"]
	s.out = s.kept.v * 10
	if held {
		s.out++
	}
}

func (s *shelf) readBothBesideAFill() {
	var held bool
	s.fillAndKeep().v, held = s.byKey["b"]
	s.out = s.kept.v * 10
	if held {
		s.out++
	}
}

type ledger struct {
	mu sync.Mutex
	m  map[string]int
	n  int
}

// churn puts a key in and takes it out, for ever. Each turn ends in the
// state it began in.
func (l *ledger) churn() {
	for {
		l.mu.Lock()
		l.m["a"] = 1
		delete(l.m, "a")
		l.mu.Unlock()
	}
}

// churnAndCount is the control for churn: it counts its turns, so no state
// comes back.
func (l *ledger) churnAndCount() {
	for {
		l.mu.Lock()
		l.m["a"] = 1
		delete(l.m, "a")
		l.n++
		l.mu.Unlock()
	}
}
