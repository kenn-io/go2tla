//go:build conformancetag && !locked

package tagged

// work takes no lock. A run of this body never reaches the probes of the
// other one.
func (c *thing) work() {
	c.n++
}
