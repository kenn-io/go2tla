package fieldcells

// chain is a list whose sentinel is a field of a generic type, so the
// field's type has the arguments of the chain it is in.
type chain[K comparable] struct {
	root link[K]
	size int
}

type link[K comparable] struct {
	next *link[K]
	key  K
}

func newChain[K comparable]() *chain[K] {
	c := &chain[K]{}
	c.root.next = &c.root
	return c
}

func (c *chain[K]) push(k K) { c.root.next, c.size = &link[K]{next: c.root.next, key: k}, c.size+1 }

func (c *chain[K]) closes() bool {
	at := &c.root
	for range c.size + 1 {
		at = at.next
	}
	return at == &c.root
}

type generic struct{ ok bool }

func (g *generic) chains() {
	words, numbers := newChain[string](), newChain[int]()
	words.push("one")
	numbers.push(1)
	numbers.push(2)
	g.ok = words.closes() && numbers.closes() && numbers.root.next.key == 2
}

// loose drops the link back to the sentinel.
func (g *generic) loose() {
	c := newChain[int]()
	c.push(1)
	c.root.next = &link[int]{next: c.root.next}
	g.ok = c.closes()
}
