package inits

func init() { order = order*10 + 2 }

var _ = register(2)

func readRegistrations(b *box) { b.out = registrations + 30 }

func readReversed(b *box) { b.out = registrations + 21 }
