// Package dep is a library that receives from the channels it is given
// in a struct.
package dep

// Events holds a channel.
type Events struct{ Ch chan int }

// Consume receives from the events' channel.
func Consume(e Events) { <-e.Ch }

// Take receives from the channel of e, of a type whose core is Events'.
func Take[T ~struct{ Ch chan int }](e T) { <-struct{ Ch chan int }(e).Ch }

// Tally holds a count.
type Tally struct{ N int }

// Count reads the tally.
func Count(t Tally) int { return t.N }
