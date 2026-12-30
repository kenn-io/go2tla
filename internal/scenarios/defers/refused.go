package defers

import "go.kenn.io/go2tla/internal/scenarios/defers/shared"

// Defer forms a scenario check refuses, each with a message.

func (c *counter) inALoop() {
	for i := 0; i < 2; i++ {
		defer c.push(i)
	}
}

func (c *counter) deferInALiteral() {
	defer func() {
		defer c.push(1)
	}()
}

func (c *counter) literalWithAResult() {
	defer func() int { return 1 }()
}

// A function that defers a call of itself, through a helper.
func (c *counter) again() {
	if c.n > 0 {
		defer c.again()
	}
}

func (c *counter) callAgain() { c.again() }

func two() (int, int) { return 1, 2 }

func (c *counter) literalGivenTwoResults() {
	defer func(a, b int) { c.push(a + b) }(two())
}

func (c *counter) packageMutex() {
	shared.Mu.Lock()
	defer shared.Mu.Unlock()
}

func (c *counter) variadicLiteral() {
	defer func(xs ...int) { c.push(len(xs)) }(1)
}
