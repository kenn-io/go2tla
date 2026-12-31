package steptext

import (
	"slices"
	"strconv"
	"strings"

	"go.kenn.io/go2tla/internal/tla"
)

// node is a value as the checker prints it. The checker prints a function
// from 1 to n as a tuple, and one from names as a record, whatever the model
// calls them, so a map can come in each of the three forms.
type node struct {
	text string
	kind kind
	// keys are the keys of a record or a function, each as TLA+ writes the
	// value: "a" in quotes for the field a. A tuple has none.
	keys  []string
	items []*node
	// lock is set for a sync.RWMutex and for what holds one. The text tells two
	// locks apart by their nodes, also where both hold the same.
	lock bool
}

type kind byte

const (
	leaf kind = iota
	record
	function
	tuple
)

// parsed keeps the values read so far by their texts. Most of a state is as it was
// in the one before it. A value from there does not change. A lock is read anew.
type parsed map[string]*node

// parse reads a value. What it does not know is a leaf, which is shown as the
// checker prints it.
func parse(text string) *node { return parsed(nil).parse(text) }

func (p parsed) parse(text string) *node {
	text = strings.TrimSpace(text)
	if n, ok := p[text]; ok {
		return n
	}
	n := p.read(text)
	if n.kind == record && len(n.keys) == 2 {
		_, _, n.lock = n.writerAndReaders()
	}
	for _, item := range n.items {
		n.lock = n.lock || item.lock
	}
	if p != nil && n.kind != leaf && !n.lock {
		p[text] = n
	}
	return n
}

func (p parsed) read(text string) *node {
	n := &node{text: text}
	whole := func(open int) bool { return tla.Closing(text, open) == len(text)-1 }
	switch {
	case strings.HasPrefix(text, "<<") && whole(0):
		if body := strings.TrimSpace(text[2 : len(text)-2]); body != "" {
			for item := range tla.Split(body, ",") {
				n.items = append(n.items, p.parse(item))
			}
		}
		n.kind = tuple
	case strings.HasPrefix(text, "[") && whole(0):
		if n.entries(p, text[1:len(text)-1], ",", "|->", strconv.Quote) {
			n.kind = record
		}
	case strings.HasPrefix(text, "(") && whole(0):
		if n.entries(p, text[1:len(text)-1], "@@", ":>", nil) {
			n.kind = function
		}
	}
	return n
}

func (n *node) entries(p parsed, body, between, arrow string, spell func(string) string) bool {
	for item := range tla.Split(body, between) {
		key, value, ok := tla.Cut(item, arrow)
		if !ok {
			n.keys, n.items = nil, nil
			return false
		}
		key = strings.TrimSpace(key)
		if spell != nil {
			key = spell(key)
		}
		n.keys = append(n.keys, key)
		n.items = append(n.items, p.parse(value))
	}
	return true
}

// at gives the entry under a key, which is the text of a name.
func (n *node) at(name string) (*node, bool) { return n.entry(strconv.Quote(name)) }

// entry gives the entry under a key as TLA+ writes it.
func (n *node) entry(key string) (*node, bool) {
	if n != nil {
		if i := slices.Index(n.keys, key); i >= 0 {
			return n.items[i], true
		}
	}
	return nil, false
}

// writerAndReaders reads the two parts of a sync.RWMutex.
func (n *node) writerAndReaders() (writer, readers *node, ok bool) {
	f, ok := n.fields("w", "r")
	if !ok {
		return nil, nil, false
	}
	return f[0], f[1], true
}

// nth gives an element of a tuple, counted from 1.
func (n *node) nth(i int) (*node, bool) {
	if n == nil || n.kind != tuple || i < 1 || i > len(n.items) {
		return nil, false
	}
	return n.items[i-1], true
}

// asMap gives the entries of a map, whose keys the checker leaves out where
// they are 1 to n.
func (n *node) asMap() (keys []string, items []*node, ok bool) {
	switch n.kind {
	case tuple:
		for i := range n.items {
			keys = append(keys, strconv.Itoa(i+1))
		}
		return keys, n.items, true
	case record, function:
		return n.keys, n.items, true
	}
	return nil, nil, false
}

// fields reports a record, or a function from names, that has exactly the
// fields given, and gives them in that order.
func (n *node) fields(names ...string) ([]*node, bool) {
	if len(n.keys) != len(names) {
		return nil, false
	}
	out := make([]*node, len(names))
	for i, name := range names {
		var ok bool
		if out[i], ok = n.at(name); !ok {
			return nil, false
		}
	}
	return out, true
}

// same compares two values. The checker may order the fields of one record
// in two ways.
func same(a, b *node) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return a == b
	}
	if a.text == b.text {
		return true
	}
	if a.kind != b.kind || a.kind == leaf || len(a.items) != len(b.items) || len(a.keys) != len(b.keys) {
		return false
	}
	for i, item := range a.items {
		other := b.items[i]
		if a.kind != tuple {
			var ok bool
			if other, ok = b.entry(a.keys[i]); !ok {
				return false
			}
		}
		if !same(item, other) {
			return false
		}
	}
	return true
}
