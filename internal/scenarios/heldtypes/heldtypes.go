// Package heldtypes exercises interface receivers with identical printed names.
package heldtypes

import far "go.kenn.io/go2tla/internal/scenarios/heldtypes/far/heldtypes"

type Valued interface{ Worth() int }

type Coin struct{ N int }

func (c Coin) Worth() int { return c.N }

type purse struct{ got int }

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
