package main

type State struct {
	Seen    [2]bool
	Charges int
}

func Deliver(s State, key int) State {
	if !s.Seen[key] {
		s.Charges++
		s.Seen[key] = true
	}
	return s
}
