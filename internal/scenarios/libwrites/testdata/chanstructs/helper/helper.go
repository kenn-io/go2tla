// Package helper gives the library structs it is given, which may hold
// the scenario's channel.
package helper

import "example.com/dep"

// Drain gives the library the struct it is given.
func Drain(v dep.Events) { dep.Consume(v) }

// DrainGeneric gives it as a value of a type parameter.
func DrainGeneric[T ~struct{ Ch chan int }](v T) { dep.Take(v) }

// Counted gives the library a struct of a number.
func Counted(v dep.Tally) int { return dep.Count(v) }
