// Package variadic holds the fixtures for calls of functions of the
// package that take a variable number of arguments.
package variadic

type box struct {
	names []string
	n     int
	ok    bool
	done  bool
}

func fresh() *box { return &box{names: []string{"a", "b"}} }

// count gives how many names it is given, after a fixed first one.
func count(first string, rest ...string) int { return len(rest) + len(first) }

// first sets the first name it is given, through the slice.
func first(names ...string) {
	if len(names) > 0 {
		names[0] = "z"
	}
}

// some passes two names past the fixed one.
func (b *box) some() {
	b.n = count("x", "y", "z")
	b.done = true
}

// none passes only the fixed one: the rest is nil.
func (b *box) none() {
	b.n = count("x")
	b.done = true
}

// spread passes the box's own slice with ..., which the call shares.
func (b *box) spread() {
	first(b.names...)
	b.ok = b.names[0] == "z"
	b.done = true
}

// listed passes names one by one, in a slice of their own.
func (b *box) listed() {
	first(b.names[0], b.names[1])
	b.ok = b.names[0] == "z"
	b.done = true
}

// joined gives the first two names it is given, in order.
func joined(names ...string) string {
	if len(names) < 2 {
		return ""
	}
	return names[0] + names[1]
}

// isNil says whether the names are a nil slice.
func isNil(names ...string) bool { return names == nil }

type pairs struct {
	text string
	ok   bool
	done bool
}

func freshPairs() *pairs { return &pairs{} }

// ordered passes two names one by one.
func (p *pairs) ordered() {
	p.text = joined("x", "y")
	p.done = true
}

// empty passes none, which Go gives as nil.
func (p *pairs) empty() {
	p.ok = isNil()
	p.done = true
}

// emptySpread passes an empty slice with ..., which is not nil.
func (p *pairs) emptySpread() {
	p.ok = isNil([]string{}...)
	p.done = true
}

func pair() (string, string) { return "a", "b" }

// fromPair passes another call's two results, which Go packs as it does
// two arguments.
func (p *pairs) fromPair() {
	p.text = joined(pair())
	p.done = true
}

// pastFirst passes them where the first goes to the fixed parameter.
func (b *box) pastFirst() {
	b.n = count(pair())
	b.done = true
}
