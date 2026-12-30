// Package given calls functions that may give an object, and give nil.
package given

import (
	"encoding/json"

	"go.kenn.io/go2tla/internal/scenarios/given/lib"
)

type box struct {
	// p is a node a library may have given.
	p    *node
	size int
	// none is set where the call gave nil.
	none, done bool
}

func fresh() *box { return &box{} }

// node is a struct of this package, which a rule can list.
type node struct{ N int }

func (b *box) keep(p *node) {
	b.p, b.none = p, p == nil
	b.done = true
}

// The functions below hold the node a library gives, or nil.

func (b *box) decodeNode() {
	var p *node
	_ = json.Unmarshal([]byte("null"), &p)
	b.keep(p)
}

// dropNode keeps only whether it was given one.
func (b *box) dropNode() {
	var p *node
	_ = json.Unmarshal([]byte("null"), &p)
	b.none = p == nil
	b.done = true
}

func (b *box) getNode()  { b.keep(lib.Get[node]()) }
func (b *box) findNode() { p, _ := lib.Find[node](); b.keep(p) }
func (b *box) readNode() { p, _ := lib.Read[node](); b.keep(p) }

func (b *box) noNode()  { b.keep(nil) }
func (b *box) ownNode() { b.keep(&node{N: 1}) }

// The functions below are given nil where a library may give an object of
// another kind.

func (b *box) finish(none bool) { b.none, b.done = none, true }

func (b *box) row()     { b.finish(lib.Load() == nil) }
func (b *box) numbers() { b.finish(lib.Numbers() == nil) }
func (b *box) table()   { b.finish(lib.Table() == nil) }
func (b *box) lists()   { b.finish(lib.Lists() == nil) }
func (b *box) level()   { b.finish(lib.Level() == nil) }

// spans and scan are given two objects that hold values of two types.
func (b *box) spans() {
	spans, names := lib.Spans()
	b.finish(spans == nil && names == nil)
}

func (b *box) scan() {
	var n *int
	var name *string
	_ = lib.Query().Scan(&n, &name)
	b.finish(n == nil && name == nil)
}

func (b *box) next() { b.finish(lib.Open().Next() == nil) }

func (b *box) decodeRow() {
	var p *lib.Row
	_ = json.Unmarshal(nil, &p)
	b.finish(p == nil)
}

func (b *box) decodeTable() {
	var table map[string]int
	_ = json.Unmarshal(nil, &table)
	b.finish(table == nil)
}

func (b *box) decodeTableBehindAny() {
	var table map[string]int
	decode(&table)
	b.finish(table == nil)
}

func decode(dst any) { _ = json.Unmarshal(nil, dst) }

// both is given a slice and a map, each of which may be nil.
func (b *box) both() {
	numbers, table := lib.Both()
	b.size = len(numbers) + len(table)
	b.done = true
}

// decodeTen takes a struct from one caller and maps of ten types from others.
func decodeTen(dst any) { _ = json.Unmarshal(nil, dst) }

type (
	m0 map[string]int
	m1 map[string]int
	m2 map[string]int
	m3 map[string]int
	m4 map[string]int
	m5 map[string]int
	m6 map[string]int
	m7 map[string]int
	m8 map[string]int
	m9 map[string]int
)

// tenMaps is not run: the check counts the types it gives decodeTen.
func tenMaps() {
	decodeTen(new(m0))
	decodeTen(new(m1))
	decodeTen(new(m2))
	decodeTen(new(m3))
	decodeTen(new(m4))
	decodeTen(new(m5))
	decodeTen(new(m6))
	decodeTen(new(m7))
	decodeTen(new(m8))
	decodeTen(new(m9))
}

func (b *box) nodeOfTen() {
	var n node
	decodeTen(&n)
	b.size = n.N
	b.done = true
}

// mapOfTen gives the helper the last of its ten maps.
func (b *box) mapOfTen() {
	var table m9
	decodeTen(&table)
	b.size = len(table)
	b.done = true
}
