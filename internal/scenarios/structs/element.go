package structs

// entry is an element of a slice a table holds.
type entry struct {
	name string
	n    int
}

type table struct {
	lines []entry
	keep  *entry
	n     int
	done  bool
}

func freshTable() *table { return &table{lines: []entry{{name: "a"}, {name: "b"}}} }

func markEntry(r *entry) { r.n = 7 }

func relay(r *entry) { markEntry(r) }

// each sets every entry through a pointer to it.
func (t *table) each() {
	for i := range t.lines {
		r := &t.lines[i]
		r.n = i + 1
	}
	t.n = t.lines[0].n*10 + t.lines[1].n
	t.done = true
}

// passed marks every entry through a function given its address.
func (t *table) passed() {
	for i := range t.lines {
		markEntry(&t.lines[i])
	}
	t.n = t.lines[0].n + t.lines[1].n
	t.done = true
}

// relayed passes the address on through a second function.
func (t *table) relayed() {
	relay(&t.lines[0])
	t.n = t.lines[0].n
	t.done = true
}

// frozen changes the index after taking the address: the pointer stays
// where it was.
func (t *table) frozen() {
	i := 0
	r := &t.lines[i]
	i = 1
	r.n = 5
	t.n = t.lines[0].n*10 + t.lines[1].n + i
	t.done = true
}

// copied changes a copy of a entry, which leaves the entry.
func (t *table) copied() {
	r := t.lines[0]
	r.n = 9
	t.n = t.lines[0].n
	t.done = true
}

// field writes through the address of a field.
func (t *table) field() {
	p := &t.n
	*p = 4
	t.done = true
}

// outside takes the address of a entry past the end.
func (t *table) outside() {
	r := &t.lines[5]
	r.n = 1
}

// stored keeps the address of a entry.
func (t *table) stored() { t.keep = &t.lines[0] }

// first gives the address of the first entry back.
func (t *table) first() *entry { return &t.lines[0] }

func (t *table) returned() { t.first().n = 1 }

// moved points at one entry, then at another.
func (t *table) moved() {
	r := &t.lines[0]
	r = &t.lines[1]
	r.n = 1
}

// captured writes through the pointer from a closure.
func (t *table) captured() {
	r := &t.lines[0]
	set := func() { r.n = 1 }
	set()
}

// rebased takes the address of a field through a local pointer, then
// points the local elsewhere: the address stays with the first.
func (t *table) rebased() {
	other := &table{}
	obj := t
	p := &obj.n
	obj = other
	*p = 7
	t.done = obj != t
}

// fieldOfEntry takes the address of a field of an entry, then changes the
// index.
func (t *table) fieldOfEntry() {
	i := 0
	p := &t.lines[i].n
	i = 1
	*p = 5
	t.n = t.lines[0].n*10 + t.lines[1].n + i
	t.done = true
}

func readEntry(r *entry) int { return r.n }

// readBack reads fields through the pointer, here and in a function.
func (t *table) readBack() {
	r := &t.lines[0]
	r.n = 3
	t.n = r.n + readEntry(&t.lines[0])
	t.done = true
}

// started passes the pointer to a goroutine.
func (t *table) started() {
	r := &t.lines[0]
	go markEntry(r)
}

// stubbedMark passes the pointer to a function a stub stands in for.
func (t *table) stubbedMark() {
	r := &t.lines[0]
	markEntry(r)
}

func zero() int { return 0 }

// called finds the entry through a call.
func (t *table) called() {
	r := &t.lines[zero()]
	r.n = 1
}

// last takes the address of the last entry, found with len.
func (t *table) last() {
	r := &t.lines[len(t.lines)-1]
	r.n = 2
	t.n = t.lines[1].n
	t.done = true
}
