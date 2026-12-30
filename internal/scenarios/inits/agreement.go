package inits

// The caller reaches deliver directly. Initialization reaches it through dispatch.
var delivered = newCounter(5)
var deliver = func() { delivered.add(3) }

func dispatch() { deliver() }

func init() { dispatch() }

var quota = newCounter(9)
var quotaAlias = quota
var _ = raiseQuota(quotaAlias)

func raiseQuota(c *counter) int {
	c.add(4)
	return c.n
}

var issue = newProblem()

func init() { annotate(issue) }

func annotate(err error) {
	if p, ok := err.(*problem); ok {
		p.code += 7
	}
}

// Go initializes pending before this read even though it is declared later.
var beforeInit = plusTwo(pending)
var pending = newCounter(40)

func init() { pending.add(2) }

var hookCount = 40
var registerHook = func() { hookCount += 2 }

func init() { registerHook() }
