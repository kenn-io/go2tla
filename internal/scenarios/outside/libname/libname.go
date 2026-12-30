// Package renamed is a package of the module whose name is not the last
// element of its path.
package renamed

// Fill writes into a slice's first element.
func Fill(xs []string) { xs[0] = "x" }
