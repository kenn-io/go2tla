package maps

import "sync"

// This file holds the fixtures of loops that range over a map or a number.

type roster struct {
	mu    sync.Mutex
	byKey map[string]int
	first string
	n     int
}

// firstKey keeps the first key its loop produces.
func (r *roster) firstKey() {
	for k := range r.byKey {
		if r.first == "" {
			r.first = k
		}
	}
}

// sumValues adds up the values its loop produces.
func (r *roster) sumValues() {
	for _, v := range r.byKey {
		r.n += v
	}
}

// dropOther deletes the other key on its first turn, so the loop has one.
func (r *roster) dropOther() {
	for k := range r.byKey {
		r.n++
		if k == "a" {
			delete(r.byKey, "b")
		} else {
			delete(r.byKey, "a")
		}
	}
}

// countKeys is the control for dropOther: it deletes nothing.
func (r *roster) countKeys() {
	for range r.byKey {
		r.n++
	}
}

// addWhileRanging puts a new key into the map its loop ranges over. Go may
// produce that entry in the loop or skip it.
func (r *roster) addWhileRanging() {
	for range r.byKey {
		r.byKey["new"] = 1
		r.n++
	}
}

// changeWhileRanging is the control for addWhileRanging: it stores under a
// key the map holds, which creates no entry.
func (r *roster) changeWhileRanging() {
	for k := range r.byKey {
		r.byKey[k] = 7
		r.n++
	}
}

// addThenRange creates its entry before the loop starts.
func (r *roster) addThenRange() {
	r.byKey["new"] = 1
	for range r.byKey {
		r.n++
	}
}

// countLocked counts the keys under the lock, in one step.
func (r *roster) countLocked() {
	r.mu.Lock()
	for range r.byKey {
		r.n++
	}
	r.mu.Unlock()
}

// breakOut leaves its first loop after one key. The entry it creates then
// is one of the keys of its second loop.
func (r *roster) breakOut() {
	for k := range r.byKey {
		r.first = k
		r.n++
		break
	}
	r.byKey["later"] = 1
	for range r.byKey {
		r.n++
	}
}

// stayIn is the control for breakOut: its first loop has every turn.
func (r *roster) stayIn() {
	for k := range r.byKey {
		r.first = k
		r.n++
	}
	r.byKey["later"] = 1
	for range r.byKey {
		r.n++
	}
}

// A loop over a number has that many turns, counted from 0.
func (b *box) overANumber() {
	for i := range 4 {
		b.out += i * 7
	}
}

func (b *box) overANumberControl() {
	for i := range 3 {
		b.out += i * 7
	}
}

// The number is read once, before the first turn.
func (b *box) numberReadOnce() {
	n := 3
	for range n {
		n = 10
		b.out += 14
	}
}

func (b *box) numberReadOnceControl() {
	n := 3
	for i := 0; i < n; i++ {
		n = 4
		b.out += 14
	}
}

// What the body stores in the loop's variable does not change the turns.
func (b *box) variableOfItsOwn() {
	for i := range 3 {
		i = 9
		b.out += i + 5
	}
}

func (b *box) variableOfItsOwnControl() {
	for i := 0; i < 3; i++ {
		i = 9
		b.out += i + 5
	}
}

// A nil map has no turns, and neither has a number below 1.
func (b *box) noTurns() {
	var m map[string]int
	for range m {
		b.out++
	}
	for range -2 {
		b.out++
	}
	b.out += 42
}

func (b *box) noTurnsControl() {
	m := map[string]int{"a": 1}
	for range m {
		b.out++
	}
	b.out += 42
}
