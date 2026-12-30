package structs

import "sync"

// This file holds the fixtures with locks and with calls beside a read.

// guarded embeds its mutex, so the lock is taken as g.Lock().
type guarded struct {
	sync.Mutex
	n int
}

func (g *guarded) add() {
	g.Lock()
	n := g.n
	g.n = n + 1
	g.Unlock()
}

// addRelocked is the control for add: it lets go of the lock between the
// read and the write.
func (g *guarded) addRelocked() {
	g.Lock()
	n := g.n
	g.Unlock()
	g.Lock()
	g.n = n + 1
	g.Unlock()
}

// vault keeps its mutex in a struct it holds by value.
type vault struct {
	in struct {
		mu sync.Mutex
		n  int
	}
}

func (v *vault) add() {
	v.in.mu.Lock()
	n := v.in.n
	v.in.n = n + 1
	v.in.mu.Unlock()
}

func (v *vault) addRelocked() {
	v.in.mu.Lock()
	n := v.in.n
	v.in.mu.Unlock()
	v.in.mu.Lock()
	v.in.n = n + 1
	v.in.mu.Unlock()
}

type cell struct{ n int }

func (c cell) twice() int { return c.n * 2 }

type desk struct {
	cur *cell
	in  cell
	out int
}

// set changes the cell the desk points to, and the one it holds.
func (d *desk) set() int {
	d.cur.n = 5
	d.in.n = 5
	return 0
}

// The copy for a value receiver is made after the calls before the
// method's own, so twice gets the cell as set left it.
func (d *desk) copyBesideACall() {
	d.out = d.set() + d.cur.twice()
}

// So is a field of a struct held by value in an object read.
func (d *desk) fieldBesideACall() {
	d.out = d.in.n + d.set()
}

// A struct in a local variable is the function's own, and no call changes
// it: its field has one value all through the statement.
func (d *desk) localBesideACall() {
	c := cell{n: 3}
	d.out = c.n + d.set() + c.twice()
}

type slot struct{ cur *cell }

type rack struct {
	at  slot
	out int
}

// replace changes the cell the rack points to, then points the rack at
// another cell.
func (r *rack) replace() int {
	r.at.cur.n = 5
	r.at.cur = &cell{n: 9}
	return 0
}

// The pointer is read and followed after the call.
func (r *rack) pointerThenField() {
	r.out = r.at.cur.n + r.replace()
}

// The same for the copy a method with a value receiver gets.
func (r *rack) pointerThenCopy() {
	r.out = r.replace() + r.at.cur.twice()
}

// tray embeds the pointer, so the cell's field and method are used by
// their own names: t.n is t.cell.n, and t.twice() is t.cell.twice().
type tray struct {
	*cell
	old *cell
	out int
}

func (t *tray) replace() int {
	t.cell.n = 5
	t.cell = &cell{n: 9}
	return 0
}

// The short forms read the embedded pointer and follow it, at two moments,
// as the forms that name it do.
func (t *tray) shortField() {
	t.out = t.n + t.replace()
}

func (t *tray) shortCopy() {
	t.out = t.replace() + t.twice()
}

// set points the tray at another cell and returns 7.
func (t *tray) set() int {
	t.cell = &cell{n: 9}
	return 7
}

// The 7 goes into the cell set put in its place: the cell is found after
// the call.
func (t *tray) assignByShortName() {
	t.old = t.cell
	t.n = t.set()
	t.out = t.old.n*100 + t.cell.n
}
