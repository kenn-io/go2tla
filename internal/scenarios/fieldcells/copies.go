package fieldcells

// snapshot gives a copy of the box.
func (k *Keeper) snapshot() Box { return k.Box }

// through writes through p after taking b by value, and gives b's N.
func through(b Box, p *int) int {
	*p = 9
	return b.N
}

// CopyAfter writes through the kept address, then copies: the copy has
// the new value, and a change to the copy leaves the box.
func (k *Keeper) CopyAfter() {
	k.P = &k.Box.N
	*k.P = 3
	c := k.Box
	c.N++
	k.Others = c.N*10 + k.Box.N
	k.OK = true
}

// ByValue passes the box by value, then writes through the kept address:
// the callee's copy keeps the old value.
func (k *Keeper) ByValue() {
	k.P = &k.Box.N
	k.Box.N = 2
	old := through(k.Box, k.P)
	k.Others = old*10 + k.Box.N
	k.OK = true
}

// Equal compares copies with == before and after a write through the
// kept address.
func (k *Keeper) Equal() {
	k.P = &k.Box.N
	c := k.Box
	before := c == k.Box
	*k.P = 4
	after := c == k.Box
	d := k.Box
	k.OK = before && !after && d == k.Box
	k.Others = c.N*10 + d.N
}

// Returned copies the box out through a result, then writes through the
// kept address.
func (k *Keeper) ReturnedCopy() {
	k.P = &k.Box.N
	*k.P = 1
	c := k.snapshot()
	*k.P = 6
	k.Others = c.N*10 + k.Box.N
	k.OK = true
}

// IntoObject copies the box into another object's field, then writes
// through the kept address: the other object keeps its copy.
func (k *Keeper) IntoObject() {
	k.P = &k.Box.N
	*k.P = 5
	other := NewKeeper()
	other.Box = k.Box
	other.P = &other.Box.N
	*k.P = 8
	*other.P += 1
	k.Others = other.Box.N*10 + k.Box.N
	k.OK = other.P != k.P
}

// IntoValues copies the box into a slice and a map, then writes through
// the kept address.
func (k *Keeper) IntoValues() {
	k.P = &k.Box.N
	*k.P = 2
	boxes := []Box{k.Box}
	byKey := map[int]Box{1: k.Box}
	*k.P = 7
	k.Others = boxes[0].N*100 + byKey[1].N*10 + k.Box.N
	k.OK = true
}

// Holder holds a box by value, as a struct a copy takes whole.
type Holder struct {
	Box Box
	Tag int
}

// WholeHolder copies a whole struct whose box holds a field in a cell,
// then writes through the kept address.
func (k *Keeper) WholeHolder() {
	h := &Holder{Tag: 1}
	k.P = &h.Box.N
	*k.P = 3
	c := *h
	*k.P = 4
	k.Others = c.Box.N*10 + h.Box.N
	k.OK = c.Tag == h.Tag
}

// StructCopy keeps the address of a struct field, copies the box, then
// writes through it.
func (k *Keeper) StructCopy() {
	k.Cur = &k.Box.Org
	k.Cur.ID = 1
	c := k.Box
	k.Cur.ID = 2
	k.Cur.Done = true
	k.Others = c.Org.ID*10 + k.Box.Org.ID
	k.OK = !c.Org.Done && k.Box.Org.Done
}

// RangedTurns keeps the address of each turn's range variable's field,
// writes through it, and compares the turns' copies with the elements.
func (k *Keeper) RangedTurns() {
	boxes := []Box{{N: 1}, {N: 2}, {N: 3}}
	var kept []*int
	var copies []Box
	for _, b := range boxes {
		kept = append(kept, &b.N)
		*kept[len(kept)-1] += 10
		copies = append(copies, b)
	}
	k.Others = copies[0].N + copies[1].N + copies[2].N + boxes[1].N*100
	k.OK = copies[2] != boxes[2] && *kept[0] == 11
}

// Boxed puts a copy in an interface and sends one on a channel, then
// writes through the kept address.
func (k *Keeper) Boxed() {
	k.P = &k.Box.N
	*k.P = 2
	before := k.Box
	var held any = k.Box
	sent := make(chan Box, 1)
	sent <- k.Box
	*k.P = 5
	got := <-sent
	k.Others = got.N*10 + k.Box.N
	k.OK = held == any(before) && held != any(k.Box)
}

// record keeps b's N beside the box's.
func (k *Keeper) record(b Box) { k.Others = b.N*10 + k.Box.N }

// Deferred gives a copy to a deferred call, then writes through the kept
// address before the call runs.
func (k *Keeper) Deferred() {
	k.P = &k.Box.N
	*k.P = 3
	k.deferWrite()
	k.OK = true
}

// deferWrite defers record of a copy, then writes through the kept
// address.
func (k *Keeper) deferWrite() {
	defer k.record(k.Box)
	*k.P = 6
}
