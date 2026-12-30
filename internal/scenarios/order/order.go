// Package order is a fixture for scenario checks: statements with calls.
// The model follows the order gc gives a statement: the calls in the order
// they are written, and every other operand read where it is used, after
// them.
package order

type cell struct{ n int }

type box struct {
	n, first, second int
	cur, old, none   *cell
	holder           *holder
}

type holder struct{ cell *cell }

// bump adds one to n and returns it.
func (b *box) bump() int {
	b.n++
	return b.n
}

// both returns n and what bump makes of it. n is read after bump runs.
func (b *box) both() (int, int) {
	return b.n, b.bump()
}

func (b *box) readBesideACall() {
	first, second := b.both()
	b.first = first
	b.second = second
}

// replace puts a new cell in cur, keeps the one that was there in old, and
// returns 7.
func (b *box) replace() int {
	b.old = b.cur
	b.cur = &cell{}
	return 7
}

// The cell cur points to is found after replace runs, so the 7 goes to the
// new cell.
func (b *box) placeTheCallMoves() {
	b.cur.n = b.replace()
}

// x op= y reads x after the call on the right.
func (b *box) addToWhatACallChanges() {
	b.n += b.bump()
}

// holder is nil, so reading holder.cell stops the program, after bump.
func (b *box) stopBesideACall() {
	b.holder.cell.n = b.bump()
}

func pair() (int, int) { return 1, 2 }

// Go carries out the assignments left to right, so first is stored before
// the store through the nil pointer stops the program.
func (b *box) storeThenStop() {
	var p *cell
	b.first, p.n = pair()
}

// The store through the nil pointer comes after the call has run.
func (b *box) callThenStop() {
	var p *cell
	p.n = b.bump()
}

// pick returns the cell cur points to, and keeps in first what n was when
// it ran.
func (b *box) pick() *cell {
	b.first = b.n
	return b.cur
}

// The call in the place is written before the call in the value, so Go
// runs pick before bump.
func (b *box) callInThePlace() {
	b.pick().n = b.bump()
}

// touch counts in second and reports true.
func (b *box) touch() bool {
	b.second++
	return true
}

// Go runs the call on the right of && only when the left side is true, and
// the one on the right of || only when the left side is false.
func (b *box) andStops() {
	ok := b.n > 0 && b.touch()
	if ok {
		b.first = 1
	}
}

func (b *box) andGoesOn() {
	b.n = 1
	ok := b.n > 0 && b.touch()
	if ok {
		b.first = 1
	}
}

func (b *box) orStops() {
	ok := b.n == 0 || b.touch()
	if ok {
		b.first = 1
	}
}

func (b *box) orGoesOn() {
	b.n = 1
	ok := b.n == 0 || b.touch()
	if ok {
		b.first = 1
	}
}

func (b *box) idle() {}

// setupTwoStops stops on a nil pointer in a statement on two lines. The
// message of a stop in Setup says where it happened.
func setupTwoStops() *box {
	b := &box{}
	b.first = b.none.n +
		b.holder.cell.n
	return b
}

// A closure that is stored is not run.
func (b *box) storeAClosure() {
	f := func() { b.bump() }
	_ = f
	b.first = 1
}

// A constant is computed by the compiler, whatever calls it names.
func (b *box) aConstant() {
	b.first = 1 + min(2, 3)
}
