// Package heldtypes exercises interface receivers with identical printed names.
package heldtypes

import far "go.kenn.io/go2tla/internal/scenarios/heldtypes/far/heldtypes"

type Valued interface{ Worth() int }

type Coin struct{ N int }

func (c Coin) Worth() int { return c.N }

type purse struct {
	got  int
	kept any
}

func empty() *purse { return &purse{} }

func (p *purse) fromPackage() {
	var v Valued = Coin{3}
	p.got = v.Worth()
}

func (p *purse) fromAlike() {
	var v Valued = far.Coin{N: -1}
	p.got = v.Worth()
}

func fetch() Valued { return far.Coin{N: -1} }

func (p *purse) fromCall() { p.got = fetch().Worth() }

type value struct{ n int }

func (v *value) Worth() int { return v.n }

func (p *purse) fromLocal() {
	type Coin struct{ *value }
	var v Valued = Coin{&value{3}}
	p.got = v.Worth()
}

// Poker has a method that takes and gives nothing, so only what it does shows.
type Poker interface{ Poke() }

// Count prints as far's Count does.
type Count int

// Poke raises a variable of the package, and stops the program for 0.
func (c Count) Poke() { pokes += 1 / int(c) }

var pokes int

// poke calls the method ahead of the code that puts the other type of the name
// in an interface.
func (p *purse) poke() { p.pokeWith(1) }

func (p *purse) pokeNothing() { p.pokeWith(0) }

func (p *purse) pokeWith(c Count) {
	before := pokes
	var own Poker = c
	own.Poke()
	p.got = pokes - before + 2
	p.kept = far.Count(1)
}
