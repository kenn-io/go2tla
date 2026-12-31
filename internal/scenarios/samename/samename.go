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
	mu  sync.Mutex
	got int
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
