// Command delivery is a research experiment and not part of the go2tla library
// API. It enumerates the deterministic Deliver handler over finite inputs and
// prints a TLA+ Graph module (States and Edges) that Refines.tla checks
// against Billing.tla.
package main

// State holds which delivery keys have been seen and how many charges occurred.
type State struct {
	Seen    [2]bool
	Charges int
}

// Deliver records a delivery for key and increments Charges if key was not
// already seen.
func Deliver(s State, key int) State {
	if !s.Seen[key] {
		s.Charges++
		s.Seen[key] = true
	}
	return s
}
