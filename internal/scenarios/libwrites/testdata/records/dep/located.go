package dep

// Rack holds counts in a struct in a struct.
type Rack struct{ First, Second Shelf }

// Shelf holds a count.
type Shelf struct{ Count Mark }

// Mark is a count a caller reads by its field.
type Mark struct{ Tallied int }

// Clear writes the rack as a whole, and Look reads it.
func (r *Rack) Clear()    { *r = Rack{} }
func (r *Rack) Look() int { return r.First.Count.Tallied }

// Swap writes a whole row.
func (r *Rack) Swap() { r.First, r.Second = r.Second, r.First }

// SetTo writes a value of any type.
func SetTo[T any](to *T, v T) { *to = v }

// Each gives what it is given to a function nobody can tell.
func Each(ts ...*Mark) {
	for _, t := range ts {
		each(t)
	}
}

var each = func(t *Mark) { t.Tallied++ }

// OnEach replaces the function.
func OnEach(f func(*Mark)) { each = f }

// Sum only reads.
func Sum(ts ...*Mark) int {
	n := 0
	for _, t := range ts {
		n += t.Tallied
	}
	return n
}
