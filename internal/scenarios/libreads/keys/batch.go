package keys

import "sort"

// Batch holds counts by reference: a copy of it shares the counts.
type Batch struct{ Counts []int }

// Mark adds one to the first count, through the copy it is called on,
// which shares the counts with the batch it was copied from.
func (b Batch) Mark() { b.Counts[0]++ }

// Total sums the counts.
func (b Batch) Total() int {
	n := 0
	for _, c := range b.Counts {
		n += c
	}
	return n
}

// Tally holds a count by value: a copy of it shares nothing.
type Tally2 struct{ N int }

// Bump adds one to its own copy of the tally.
func (t Tally2) Bump() int {
	t.N++
	return t.N
}

// Handler marks a batch it is given.
type Handler struct{}

// Handle marks the batch.
func (Handler) Handle(b Batch) { b.Mark() }

// MarkBatch calls Mark on the batch it is given.
func MarkBatch(b Batch) { b.Mark() }

// MarkFirst calls Mark on the first batch it is given.
func MarkFirst(bs []Batch) { bs[0].Mark() }

// HandleBatch gives the batch to a handler it makes.
func HandleBatch(b Batch) {
	worker := Handler{}
	worker.Handle(b)
}

// SumBatch calls Total on the batch it is given, which only reads.
func SumBatch(b Batch) int { return b.Total() }

// BumpTally calls Bump on the tally it is given, which changes its own
// copy only.
func BumpTally(t Tally2) int { return t.Bump() }

// Getter is an interface of the module.
type Getter interface{ Get() int }

// Get reads the counter.
func (c *Counter) Get() int { return c.N }

// Fetch calls a method of an interface of the module on what it is given,
// which the policy takes to read, as before.
func Fetch(g Getter) int { return g.Get() }

// MarkStored calls Mark through a method value it keeps in a local.
func MarkStored(b Batch) {
	run := b.Mark
	run()
}

// ClearStored calls Clear through a method value it keeps in a local.
func ClearStored(c *Counter) {
	var run = c.Clear
	run()
}

// SumStored calls Total, which only reads, through a method value it keeps
// in a local. The scan does not tell which value a local holds where it is
// called, so it takes the call to write.
func SumStored(b Batch) int {
	total := b.Total
	return total()
}

// CopyStored calls Clear through a method value it copies to a second
// local.
func CopyStored(c *Counter) {
	saved := c.Clear
	run := saved
	run()
}

// ClearNamed calls Clear through a local spelled as the built-in clear.
func ClearNamed(c *Counter) {
	clear := c.Clear
	clear()
}

// MarkLocal builds a batch of the counts it is given and marks it, which
// writes the counts.
func MarkLocal(xs []int) {
	b := Batch{Counts: xs}
	b.Mark()
}

// MarkBuilt passes a batch it builds of the counts it is given to
// MarkBatch.
func MarkBuilt(xs []int) { MarkBatch(Batch{Counts: xs}) }

// MarkAssigned stores the counts it is given into a batch it declares,
// and marks it.
func MarkAssigned(xs []int) {
	var b Batch
	b.Counts = xs
	b.Mark()
}

// MarkRange ranges over a slice it builds of the counter it is given, and
// adds one to each.
func MarkRange(c *Counter) {
	for _, one := range []*Counter{c} {
		one.N++
	}
}

// Counts are counts of the module's own type.
type Counts []int

// Bump adds one to the first count.
func (c Counts) Bump() { c[0]++ }

// BumpConverted converts the counts it is given to Counts, which shares
// their array, and bumps them.
func BumpConverted(xs []int) {
	cs := Counts(xs)
	cs.Bump()
}

// TallyFirst builds a tally of the first count it is given, a copy, and
// changes only that. It keeps the counts in a name of its own, which the
// read test does not follow, so only the write scan accepts it.
func TallyFirst(xs []int) int {
	kept := xs
	_ = kept
	t := Tally2{N: xs[0]}
	return t.Bump()
}

// MarkKey ranges over the keys of a map it builds of the counter it is
// given, and adds one to each.
func MarkKey(c *Counter) {
	for k := range map[*Counter]bool{c: true} {
		k.N++
	}
}

// MarkProjected takes the counts back out of a batch it builds of them,
// and adds one to the first.
func MarkProjected(xs []int) {
	ys := Batch{Counts: xs}.Counts
	ys[0]++
}

// SortedFirst converts the counts it is given to a sort.IntSlice, which
// shares their array, and adds one to the first.
func SortedFirst(xs []int) {
	ys := sort.IntSlice(xs)
	ys[0]++
}

// Vals are values of an integer type.
type Vals[T ~int] []T

// BumpGeneric converts the counts it is given to an instance of a generic
// type, which shares their array, and adds one to the first.
func BumpGeneric(xs []int) {
	vs := Vals[int](xs)
	vs[0]++
}

// Labels holds labels under a field spelled as LabelCount's parameter.
type Labels struct{ labels map[string]bool }

// LabelCount builds labels of a map of its own, under a field spelled as
// its parameter, and stores into that map: it writes nothing it is given.
func LabelCount(labels []string) int {
	l := Labels{labels: map[string]bool{}}
	for _, label := range labels {
		l.labels[label] = true
	}
	return len(l.labels)
}

// BumpDirect adds one to the first count through a conversion of the
// counts it is given, with no local between.
func BumpDirect(xs []int) { Counts(xs)[0]++ }

// MarkDirect adds one to the first count through a batch it builds of
// them, with no local between.
func MarkDirect(xs []int) { Batch{Counts: xs}.Counts[0]++ }

// Scratch holds counts of its own under a field spelled as Scratched's
// parameter.
type Scratch struct{ xs []int }

// Scratched changes counts of its own, read through a selector spelled as
// its parameter. It keeps its parameter in a name of its own, which the
// read test does not follow, so only the write scan accepts it.
func Scratched(xs []int) int {
	kept := xs
	_ = kept
	tmp := Scratch{xs: make([]int, 1)}
	own := tmp.xs
	own[0]++
	return own[0]
}
