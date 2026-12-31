package shapes

// reset is in a file of its own, so a check that follows it reads its types
// from a second file of the package.
func (b *onceBox) reset() {
	*b = onceBox{}
}
