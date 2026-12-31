// Package box has a type that a package of the same name has too.
package box

// T prints as box.T, whichever package it is of.
type T struct{ N int }

// Error makes a T an error.
func (t T) Error() string { return "y" }
