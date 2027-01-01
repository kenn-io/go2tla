// Package box has a type that a package of the same name has too.
package box

// T prints as box.T, whichever package it is of.
type T struct{ N int }

// Count prints as box.Count, whichever package it is of.
type Count int

// Make gives a Count. A check that follows library source reads its body.
func Make() Count { return 1 }

// Error makes a T an error.
func (t T) Error() string { return "y" }
