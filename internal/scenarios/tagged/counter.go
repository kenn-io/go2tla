//go:build feature

package tagged

type counter struct{ n int }

func (c *counter) add()  { c.n++ }
func (c *counter) idle() {}
