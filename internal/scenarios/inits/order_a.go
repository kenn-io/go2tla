package inits

func init() { order = order*10 + 1 }

// Two independent initializers register in file order.
var registrations int

func register(n int) bool {
	registrations = registrations*10 + n
	return true
}

var _ = register(1)
