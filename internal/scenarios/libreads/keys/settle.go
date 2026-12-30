package keys

// Result is an outcome with a slice of items beside its values.
type Result struct {
	Outcome string
	Count   int
	Items   []int
}

// Settle stores an outcome and a count into the result it is given, and
// leaves its items alone, as a function that settles a restart does.
func Settle(r *Result, ok bool) {
	if len(r.Items) > 0 && !ok {
		r.Outcome = "failed"
		r.Count++
	}
}

// Grow writes through the slice the result holds.
func Grow(r *Result) { r.Items[0] = 1 }

// Forwarded passes the result on to Settle.
func Forwarded(r *Result) { Settle(r, false) }

// Later keeps the result in a closure that stores into it.
func Later(r *Result) func() { return func() { r.Count = 1 } }

// Stats is embedded by value in Tallied.
type Stats struct{ Count int }

// Tallied brings Count along from the Stats it embeds.
type Tallied struct {
	Stats
	Items []int
}

// Tally stores a count into the stats the tally embeds.
func Tally(t *Tallied) { t.Count = 1 }
