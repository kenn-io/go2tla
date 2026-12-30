package refused

import "time"

// threeAtOnce is the refusal docs/reference.md shows: one run reports every
// refusal, so the author sees the whole distance to a function the check
// can read. It has a file of its own, so that the lines the reference
// quotes stay where they are when the fixture beside it changes.
func threeAtOnce(t *thing) {
	t.n = len(time.After(0))
	t.ratio = 2
	t.n = cap(t.list)
}
