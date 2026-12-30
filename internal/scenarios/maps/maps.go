// Package maps is a fixture for scenario checks: code that keeps its data
// in maps. Each method stores a number in out, and comes with a control
// that changes one thing and stores another number. The test runs every
// method for real, and requires the model to store what Go stored.
package maps

type box struct {
	out   int
	byKey map[string]int
}

type entry struct{ n int }

// A key the map does not hold reads as zero.
func (b *box) missingKey() {
	m := map[string]int{"a": 40}
	b.out = m["a"] + m["b"] + 2
}

func (b *box) missingKeyControl() {
	m := map[string]int{"a": 40, "b": 1}
	b.out = m["a"] + m["b"] + 2
}

// The second value of a read says whether the map holds the key.
func (b *box) commaOk() {
	m := map[string]int{"a": 0}
	_, held := m["a"]
	v, missing := m["b"]
	if held && !missing {
		b.out = v + 42
	}
}

func (b *box) commaOkControl() {
	m := map[string]int{"a": 0, "b": 0}
	_, held := m["a"]
	v, missing := m["b"]
	if held && !missing {
		b.out = v + 42
	}
}

// A write adds a key or changes its value, and delete takes it away.
func (b *box) writeAndDelete() {
	m := make(map[int]int)
	m[1] = 20
	m[2] = 30
	m[1] = 12
	delete(m, 3)
	b.out = m[1] + m[2] + len(m) - 2
	delete(m, 2)
	b.out += m[2]
}

func (b *box) writeAndDeleteControl() {
	m := make(map[int]int)
	m[1] = 20
	m[2] = 30
	m[1] = 12
	b.out = m[1] + m[2] + len(m) - 2
	b.out += m[2]
}

// A map held in two variables is one map.
func (b *box) shared() {
	m := map[string]int{}
	other := m
	other["a"] = 42
	b.out = m["a"]
}

func (b *box) sharedControl() {
	m := map[string]int{}
	other := map[string]int{}
	other["a"] = 42
	b.out = m["a"]
}

// A nil map reads as an empty one, and compares equal to nil.
func (b *box) nilMap() {
	var m map[string]int
	delete(m, "a")
	if m == nil && b.byKey == nil {
		b.out = m["a"] + len(m) + 42
	}
}

func (b *box) nilMapControl() {
	m := map[string]int{}
	if m == nil && b.byKey == nil {
		b.out = m["a"] + len(m) + 42
	}
}

// A map kept in a field, with pointers as its values.
func (b *box) inAField() {
	b.byKey = map[string]int{"a": 2}
	b.byKey["b"] += 30
	b.byKey["a"]++
	entries := map[int]*entry{1: {n: 4}}
	entries[1].n += 5
	b.out = b.byKey["a"] + b.byKey["b"] + entries[1].n
}

func (b *box) inAFieldControl() {
	b.byKey = map[string]int{"a": 2}
	b.byKey["b"] += 30
	entries := map[int]*entry{1: {n: 4}}
	entries[1].n += 5
	b.out = b.byKey["a"] + b.byKey["b"] + entries[1].n
}

// clear empties a map for every variable that holds it.
func (b *box) cleared() {
	m := map[string]int{"a": 1, "b": 2}
	other := m
	clear(other)
	b.out = len(m) + m["a"] + 42
}

func (b *box) clearedControl() {
	m := map[string]int{"a": 1, "b": 2}
	other := map[string]int{}
	clear(other)
	b.out = len(m) + m["a"] + 42
}

// A write to a nil map stops the program.
func (b *box) writeToNil() {
	var m map[string]int
	m["a"] = 1
	b.out = 42
}

// A read through a nil pointer kept in a map stops the program.
func (b *box) nilInAMap() {
	entries := map[int]*entry{}
	b.out = entries[1].n
}
