// Package heldtypes has the name of the scenario's package.
package heldtypes

// Coin prints as the Coin of the scenario's package does, and its Worth is
// another.
type Coin struct{ N int }

func (c Coin) Worth() int { return c.N + 4 }
