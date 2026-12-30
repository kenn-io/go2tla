package keys

import "unique"

// Interned writes the counter through the handle unique.Make gives back,
// whose Value is the counter.
func Interned(c *Counter) { interned(c) }

func interned(c *Counter) {
	h := unique.Make(c)
	h.Value().N = 0
}
