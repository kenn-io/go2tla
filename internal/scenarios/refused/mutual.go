package refused

// ping and pong reach each other. A check reads a call in place, so it
// cannot read a function that is already being read.

func ping(t *thing, by int) {
	if t.n < 3 {
		pong(t, by)
	}
}

func pong(t *thing, by int) {
	t.n += by
	ping(t, by)
}

func mutual(t *thing) { ping(t, 1) }
