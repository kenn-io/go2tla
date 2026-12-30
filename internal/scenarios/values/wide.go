package values

// A sum of two 64-bit integers that passes the top of the type wraps
// around, in Go and in the checker alike.
func (b *box) wideSum() {
	var x int64 = 9223372036854775807
	y := x + x
	b.out = int(y) + 44
}

func (b *box) wideSumControl() {
	var x int64 = 9223372036854775807
	y := x + x
	b.out = int(y) + 45
}

// Go holds this sum in a uint64. The checker does not.
func (b *box) wideUnsignedSum() {
	var x uint64 = 9223372036854775807
	y := x + x
	b.out = int(y % 100)
}
