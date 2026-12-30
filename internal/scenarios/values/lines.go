package values

// A line directive that gives two allocations one position is refused:
// the model names an object by where it is made. The function starts and
// ends in this file, which is the file a scenario reads.
func (b *box) onePositionForTwo() {
	b.out = 0
	first := /*line generated.go:10:2*/ &node{value: 40}
	second := /*line generated.go:10:2*/ &node{value: 2}
	b.out = first.value + second.value
	/*line lines.go:12:1*/
}
