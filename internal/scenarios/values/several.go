package values

// Go reads every right side of an assignment, and finds every place on its
// left, before it assigns anything. The assignments then happen left to
// right.

type point struct{ x, y int }

// Two variables trade their values.
func (b *box) swapped() {
	x, y := 2, 40
	x, y = y, x
	b.out = x - y + 4
}

func (b *box) swappedControl() {
	x, y := 2, 40
	x, y = y, y+1
	b.out = x - y + 4
}

// Two fields of one object trade their values.
func (b *box) swappedFields() {
	p := &point{x: 2, y: 40}
	p.x, p.y = p.y, p.x
	b.out = p.x - p.y + 4
}

func (b *box) swappedFieldsControl() {
	p := &point{x: 2, y: 40}
	p.x, p.y = p.y, p.y+1
	b.out = p.x - p.y + 4
}

// The object a field is in is found before the pointer to it is assigned,
// so the 42 goes to the object p pointed to first.
func (b *box) placeBeforeTheAssignment() {
	old := &point{}
	other := &point{x: 7}
	p := old
	p, p.x = other, 42
	b.out = old.x + p.x - 7
}

func (b *box) placeBeforeTheAssignmentControl() {
	old := &point{}
	other := &point{x: 7}
	p := old
	p = other
	p.x = 42
	b.out = old.x + p.x - 7
}

// Several variables declared with their values, both ways Go writes it.
func (b *box) declaredTogether() {
	var x, y = 30, 2
	u, v := 6, 4
	b.out = x + y + u + v
}

func (b *box) declaredTogetherControl() {
	var x, y = 30, 2
	u, v := 6, 5
	b.out = x + y + u + v
}

// A value nothing keeps is still read: the division stops the program.
func (b *box) severalWithOneDropped() {
	zero := 0
	x := 1
	_, x = 1/zero, 2
	b.out = x
}

// The first assignment is done when the second stops the program.
func (b *box) severalThenStop() {
	var p *point
	b.out, p.x = 41, 1
}
