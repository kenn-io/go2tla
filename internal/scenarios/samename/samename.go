// Package samename holds the fixtures for two types that Go prints alike. The
// packages in its directories have the names of packages of the library.
package samename

import (
	"context"
	"sync"
	stduuid "uuid"

	"github.com/google/uuid"

	xbox "go.kenn.io/go2tla/internal/scenarios/samename/x/box"
	ybox "go.kenn.io/go2tla/internal/scenarios/samename/y/box"
)

type desk struct {
	mu   sync.Mutex
	got  int
	kept any
}

func fresh() *desk { return &desk{} }

func (d *desk) note(yes bool) {
	d.mu.Lock()
	if yes {
		d.got = 1
	} else {
		d.got = 2
	}
	d.mu.Unlock()
}

func (d *desk) sameUUID()   { d.note(any(uuid.UUID{}) == any(uuid.UUID{})) }
func (d *desk) otherUUID()  { d.note(any(uuid.UUID{}) == any(stduuid.UUID{})) }
func (d *desk) sameBox()    { d.note(any(xbox.T{N: 1}) == any(xbox.T{N: 1})) }
func (d *desk) otherBox()   { d.note(any(xbox.T{N: 1}) == any(ybox.T{N: 1})) }
func (d *desk) sameLocal()  { d.note(firstLocal() == firstLocal()) }
func (d *desk) otherLocal() { d.note(firstLocal() == secondLocal()) }

// Two types made of others are one where all their parts are.
func (d *desk) sameSlice()  { d.note(isBoxes([]xbox.T{})) }
func (d *desk) otherSlice() { d.note(isBoxes([]ybox.T{})) }

func isBoxes(x any) bool {
	_, ok := x.([]xbox.T)
	return ok
}

func (d *desk) sameMap()  { d.note(isBoxMap(map[string]xbox.T{})) }
func (d *desk) otherMap() { d.note(isBoxMap(map[string]ybox.T{})) }

func isBoxMap(x any) bool {
	_, ok := x.(map[string]xbox.T)
	return ok
}

func (d *desk) samePointer()  { d.note(isBoxPointer(&xbox.T{})) }
func (d *desk) otherPointer() { d.note(isBoxPointer(&ybox.T{})) }

func isBoxPointer(x any) bool {
	_, ok := x.(*xbox.T)
	return ok
}

func (d *desk) sameStruct()  { d.note(any(struct{ T xbox.T }{}) == any(struct{ T xbox.T }{})) }
func (d *desk) otherStruct() { d.note(any(struct{ T xbox.T }{}) == any(struct{ T ybox.T }{})) }

func isGoogles(x any) bool {
	switch x.(type) {
	case stduuid.UUID:
		return false
	case uuid.UUID:
		return true
	}
	return false
}

func (d *desk) switchGoogles() { d.note(isGoogles(uuid.UUID{})) }
func (d *desk) switchOwn()     { d.note(isGoogles(stduuid.UUID{})) }

// keepGoogles and keepOwn put one UUID in a field, beside a switch on both.
func (d *desk) keepGoogles() {
	d.mu.Lock()
	d.kept = uuid.UUID{}
	d.mu.Unlock()
	d.note(isGoogles(d.kept))
}

func (d *desk) keepOwn() {
	d.mu.Lock()
	d.kept = stduuid.UUID{}
	d.mu.Unlock()
	d.note(isGoogles(d.kept))
}

// swapUUID and swapBox put a value of one type in the place of an equal one of
// the other.
func (d *desk) swapUUID() { d.swap(uuid.UUID{}, stduuid.UUID{}) }
func (d *desk) swapBox()  { d.swap(xbox.T{N: 1}, ybox.T{N: 1}) }
func (d *desk) swapHere() { d.swap(firstLocal(), secondLocal()) }

func (d *desk) swap(from, to any) {
	d.mu.Lock()
	d.kept = from
	d.mu.Unlock()
	d.mu.Lock()
	d.kept = to
	d.got = 1
	d.mu.Unlock()
}

func (d *desk) sameKey() {
	d.note(context.WithValue(context.Background(), uuid.UUID{}, "x").Value(uuid.UUID{}) != nil)
}

func (d *desk) otherKey() {
	d.note(context.WithValue(context.Background(), uuid.UUID{}, "x").Value(stduuid.UUID{}) != nil)
}

func firstLocal() any {
	type local struct{ n int }
	return local{1}
}

func secondLocal() any {
	type local struct{ n int }
	return local{1}
}
