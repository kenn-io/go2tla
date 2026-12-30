package values

// retry holds float settings, as a backoff's Multiplier is.
type retry struct {
	multiplier float64
	jitter     float32
}

// floatsHeld stores, copies and compares floats: a constant written as an
// integer is the same float, a copy keeps its value, and a store through a
// *float64 reaches the variable.
func (b *box) floatsHeld() {
	r := retry{multiplier: 2, jitter: 0.5}
	kept := r
	r.multiplier = 1.5
	rate := 2.0
	p := &rate
	*p = 3.25
	rates := []float64{1.5, same(rate)}
	if kept.multiplier == 2.0 && r.multiplier != kept.multiplier && rate == 3.25 && kept.jitter == 0.5 && rates[1] == 3.25 {
		b.out = 42
	}
}

// same gives back the float it is given.
func same(f float64) float64 { return f }

// floatsHeldControl changes the copy instead.
func (b *box) floatsHeldControl() {
	r := retry{multiplier: 2, jitter: 0.5}
	kept := r
	kept.multiplier = 1.5
	rate := 2.0
	p := &rate
	*p = 3.25
	rates := []float64{1.5, same(rate)}
	if kept.multiplier == 2.0 && r.multiplier != kept.multiplier && rate == 3.25 && kept.jitter == 0.5 && rates[1] == 3.25 {
		b.out = 42
	}
}
