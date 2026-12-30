package fieldcells

import (
	"encoding/json"
	"sync/atomic"

	"go.kenn.io/go2tla"
)

// Keeper keeps pointers to the fields of a Box and of its own.
type Keeper struct {
	Box    Box
	P      *int
	Cur    *Org
	AP     atomic.Pointer[int]
	Flag   atomic.Bool
	FP     *atomic.Bool
	Rows   [2]Pair
	RP     *[2]Pair
	v      int
	PP     *Pair
	OP     *Other
	G      Gen[int]
	GP     *Gen[int]
	Arr    [2]int
	ArrP   *[2]int
	Others int
	OK     bool
}

// NewKeeper makes a Keeper.
func NewKeeper() *Keeper { return &Keeper{} }

// addr gives the address of the box's N.
func (k *Keeper) addr() *int { return &k.Box.N }

// row is one line of a table of pointers to fields and what to add.
type row struct {
	dst *int
	add int
}

// Field keeps a pointer to a field in a field, then writes through it.
func (k *Keeper) Field() {
	k.P = &k.Box.N
	*k.P = 5
	k.Others = k.Box.N
	k.OK = k.P == &k.Box.N
}

// Table adds through a table of pointers to fields, as {&dst.X, add.X}.
func (k *Keeper) Table() {
	k.Box.N, k.Box.A.B = 1, 2
	for _, r := range []row{{&k.Box.N, 10}, {&k.Box.A.B, 20}} {
		*r.dst += r.add
	}
	k.Others = k.Box.N*100 + k.Box.A.B
	k.OK = true
}

// Struct keeps a pointer to a struct field and writes its fields.
func (k *Keeper) Struct() {
	k.Cur = &k.Box.Org
	k.Cur.Done = true
	k.Cur.ID = 3
	k.Others = k.Box.Org.ID
	k.OK = k.Box.Org.Done
}

// Returned writes through an address a method returns.
func (k *Keeper) Returned() {
	p := k.addr()
	*p = 6
	k.Others = k.Box.N
	k.OK = k.addr() == p
}

// Two keeps the addresses of a field of two boxes, which differ.
func (k *Keeper) Two() {
	other := NewKeeper()
	k.P = &other.Box.N
	*k.P = 4
	k.Others = other.Box.N*10 + k.Box.N
	k.OK = k.P != &k.Box.N
}

// Local keeps the address of a field of a local box, which then lives in
// an object.
func (k *Keeper) Local() {
	var s Box
	k.P = &s.N
	*k.P = 7
	s.N++
	k.Others = s.N*10 + *k.P
	k.OK = true
}

// Ranged keeps the address of a field of each turn's range variable,
// a copy of the element.
func (k *Keeper) Ranged() {
	boxes := []Box{{N: 1}, {N: 2}}
	var kept []*int
	for _, b := range boxes {
		kept = append(kept, &b.N)
	}
	*kept[0] = 10
	k.Others = *kept[0]*100 + *kept[1]*10 + boxes[0].N
	k.OK = kept[0] != kept[1]
}

// Copied copies the box after keeping a field's address: the copy has
// its own field, and a write through the pointer reaches the box only.
func (k *Keeper) Copied() {
	k.P = &k.Box.N
	c := k.Box
	*k.P = 8
	k.Others = c.N*10 + k.Box.N
	k.OK = true
}

// Decoded keeps N's address, then has a decoder fill N.
func (k *Keeper) Decoded() {
	k.P = &k.Box.N
	_ = json.Unmarshal([]byte("5"), &k.Box.N)
	k.Others = *k.P
	k.OK = true
}

// Filled is a rule: what Decoded reads through the kept pointer is N.
func Filled(k *Keeper) bool { return !k.OK || k.Others == k.Box.N }

// Unfilled is Filled's control: it expects N never filled.
func Unfilled(k *Keeper) bool { return !k.OK || k.Box.N == 0 }

// Element keeps the address of a field of an element of a slice, which
// has no object.
func (k *Keeper) Element() {
	boxes := []Box{{N: 1}}
	k.P = &boxes[0].N
	k.OK = true
}

// Atomic stores N's address in a typed atomic pointer and writes through
// what it loads.
func (k *Keeper) Atomic() {
	k.AP.Store(&k.Box.N)
	*k.AP.Load() = 9
	k.Others = k.Box.N
	k.OK = true
}

// Pair is a row of an array field.
type Pair struct{ N int }

// Wrap embeds a pointer to a Box, whose fields it promotes.
type Wrap struct{ *Box }

// Flagged keeps the address of a typed atomic field and stores through it.
func (k *Keeper) Flagged() {
	k.FP = &k.Flag
	k.FP.Store(true)
	k.OK = k.Flag.Load()
	k.Others = 1
}

// Rowed keeps the address of an array field and of fields of its rows,
// which have no cell of their own.
func (k *Keeper) Rowed() {
	k.RP = &k.Rows
	p0, p1 := &k.Rows[0].N, &k.Rows[1].N
	k.OK = p0 != p1
}

// Embedded keeps the address of a field a struct promotes from the Box it
// points to, in a loop: the field is the Box's, and nothing new is made.
func (k *Keeper) Embedded() {
	for i := 0; i < 20; i++ {
		w := Wrap{Box: &k.Box}
		k.P = &w.N
		*k.P += 1
	}
	k.Others = k.Box.N
	k.OK = true
}

// NoneDone is a rule: no Org is done.
func NoneDone(k *Keeper) bool {
	for _, o := range modelcheck.All[*Org]() {
		if o.Done {
			return false
		}
	}
	return true
}

// SmallIDs is a rule: every Org's ID is at most 3.
func SmallIDs(k *Keeper) bool {
	for _, o := range modelcheck.All[*Org]() {
		if o.ID > 3 {
			return false
		}
	}
	return true
}

// Payload keeps the address of a field named v, the name a cell gives its
// value.
func (k *Keeper) Payload() {
	k.P = &k.v
	*k.P = 2
	k.Others = k.v
	k.OK = true
}

// Gen is a generic struct whose instance is held as a field.
type Gen[T any] struct{ V T }

// Anonymous keeps the addresses of same-named fields of two structs with
// no name, of different types.
func (k *Keeper) Anonymous() {
	a := &struct{ X Org }{}
	b := &struct{ X Pair }{}
	k.Cur = &a.X
	k.Cur.ID = 2
	k.PP = &b.X
	k.PP.N = 5
	k.Others = a.X.ID*10 + b.X.N
	k.OK = true
}

// Generic keeps the address of a field of a generic instance's type.
func (k *Keeper) Generic() {
	k.GP = &k.G
	k.GP.V = 4
	k.Others = k.G.V
	k.OK = true
}

// AllFour is a rule: every Gen[int] holds 4 once Generic ran.
func AllFour(k *Keeper) bool {
	for _, g := range modelcheck.All[*Gen[int]]() {
		if k.OK && g.V != 4 {
			return false
		}
	}
	return true
}

// NoneFour is AllFour's control.
func NoneFour(k *Keeper) bool {
	for _, g := range modelcheck.All[*Gen[int]]() {
		if g.V == 4 {
			return false
		}
	}
	return true
}

// Paired keeps the addresses of same-named fields of two local structs
// with no name declared by one statement.
func (k *Keeper) Paired() {
	a, b := struct{ X Org }{}, struct{ X Other }{}
	k.Cur = &a.X
	k.Cur.ID = 1
	k.OP = &b.X
	k.OP.ID = 7
	k.Others = a.X.ID*10 + b.X.ID
	k.OK = true
}

// Other is a struct with a field of Org's name, ID.
type Other struct{ ID int }

// NoSeven is a rule: no Org has ID 7, which only an Other has.
func NoSeven(k *Keeper) bool {
	for _, o := range modelcheck.All[*Org]() {
		if o.ID == 7 {
			return false
		}
	}
	return true
}

// NoTwo is a rule: no Org has ID 2, which Anonymous gives one.
func NoTwo(k *Keeper) bool {
	for _, o := range modelcheck.All[*Org]() {
		if o.ID == 2 {
			return false
		}
	}
	return true
}

// NoOne is a rule: no Org has ID 1, which Paired gives one.
func NoOne(k *Keeper) bool {
	for _, o := range modelcheck.All[*Org]() {
		if o.ID == 1 {
			return false
		}
	}
	return true
}

// Shadowed keeps the address of a struct field of a local struct whose
// type's name is that of a type of the package.
func (k *Keeper) Shadowed() {
	type Other struct {
		ID int
		X  Org
	}
	o := Other{ID: 7}
	k.Cur = &o.X
	k.Cur.ID = 1
	k.Others = o.ID
	k.OK = true
}

// NoOtherSeven is a rule: no Other of the package has ID 7.
func NoOtherSeven(k *Keeper) bool {
	for _, o := range modelcheck.All[*Other]() {
		if o.ID == 7 {
			return false
		}
	}
	return true
}

// Arrayed keeps the address of an array field and writes an element.
func (k *Keeper) Arrayed() {
	k.ArrP = &k.Arr
	k.Arr[0] = 7
	k.Others = (*k.ArrP)[0]
	k.OK = true
}
