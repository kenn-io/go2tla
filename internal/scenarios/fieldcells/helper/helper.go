// Package helper writes a field of what it is given, as a function of
// another package of the module.
package helper

// Fill writes N.
func Fill(p *struct{ N int }) { p.N = 7 }
