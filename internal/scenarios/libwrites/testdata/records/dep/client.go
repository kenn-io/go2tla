package dep

import (
	"sync/atomic"
	"time"
)

// Conf is what an option fills.
type Conf struct{ Row *Row }

// Option sets a part of a Conf.
type Option func(*Conf)

// WithRow keeps the row in the Conf.
func WithRow(r *Row) Option { return func(c *Conf) { c.Row = r } }

// Applier is an option with a method.
type Applier interface{ apply(*Conf) }

type rowApplier struct{ row *Row }

func (a rowApplier) apply(c *Conf) { c.Row = a.row }

// Applying keeps the row in the Conf.
func Applying(r *Row) Applier { return rowApplier{r} }

// Client works on the row its options gave it.
type Client struct{ conf Conf }

func NewClient(opts ...Option) *Client {
	c := &Client{}
	for _, o := range opts {
		o(&c.conf)
	}
	return c
}

func NewApplied(opts ...Applier) *Client {
	c := &Client{}
	for _, o := range opts {
		o.apply(&c.conf)
	}
	return c
}

// Do changes the row, and Peek reads it.
func (c *Client) Do()       { c.conf.Row.N++ }
func (c *Client) Peek() int { return c.conf.Row.N }

// RunWith changes the row that the option gives at once.
func RunWith(o Option) {
	var c Conf
	o(&c)
	c.Row.N++
}

// PeekWith reads it.
func PeekWith(o Option) int {
	var c Conf
	o(&c)
	return c.Row.N
}

// RunApplied changes the row that the option gives at once.
func RunApplied(a Applier) {
	var c Conf
	a.apply(&c)
	c.Row.N++
}

// Collect has the function fill a new slice, and changes what it put there.
func Collect(fill func([]*Row)) {
	rows := make([]*Row, 1)
	fill(rows)
	rows[0].N++
}

// CollectMap does the same with a map.
func CollectMap(fill func(map[string]*Row)) {
	rows := map[string]*Row{}
	fill(rows)
	for _, r := range rows {
		r.N++
	}
}

// Count and Flag change an atomic, and Size reads one.
func Count(n *atomic.Int64)      { n.Add(1) }
func Flag(b *atomic.Bool)        { b.Store(true) }
func Size(n *atomic.Int64) int64 { return n.Load() }

// Gauge has an atomic field.
type Gauge struct{ Level atomic.Int64 }

func (g *Gauge) Raise()     { g.Level.Add(1) }
func (g *Gauge) Top() int64 { return g.Level.Load() }

// Stamp sets a time.
func Stamp(t *time.Time)     { *t = time.Unix(1, 0) }
func Look(t *time.Time) bool { return t.IsZero() }

// SetID writes an array as a whole.
func SetID(id *[4]byte) { *id = [4]byte{1} }

// CountAll changes each of the atomics.
func CountAll(ns ...*atomic.Int64) {
	for _, n := range ns {
		n.Add(1)
	}
}

// Quiet changes a field of its own, which no code outside can see.
type Quiet struct {
	Every    int
	interval int
}

func (q *Quiet) Reset() { q.interval++ }
