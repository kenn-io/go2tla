package structs

import "go.kenn.io/go2tla/internal/scenarios/structs/kept"

// artifact is a struct of strings, as one row of a fixed table.
type artifact struct {
	os, url string
	size    int
}

// manifest holds a fixed number of artifacts beside its other fields.
type manifest struct {
	version   string
	artifacts [2]artifact
}

type shelf struct {
	index    manifest
	n        int
	ok, done bool
}

func newShelf() *shelf { return &shelf{} }

func indexOf(version string) manifest {
	var m manifest
	m.version = version
	m.artifacts[0] = artifact{os: "linux", url: "a", size: 3}
	m.artifacts[1] = artifact{os: "darwin", url: "b"}
	return m
}

func matches(a, b artifact) bool { return a.os == b.os && a.url == b.url }

// fill writes elements whole and by field, then reads them back through a
// copy, which Go makes of an array.
func (s *shelf) fill() {
	s.index = indexOf("1")
	s.index.artifacts[1].size = 4
	copied := s.index
	copied.artifacts[0].size = 9
	s.n = s.index.artifacts[0].size*10 + s.index.artifacts[1].size
	s.ok = matches(copied.artifacts[1], s.index.artifacts[1]) && copied.artifacts != s.index.artifacts
	s.done = true
}

// fillControl reads the copy where fill reads the original.
func (s *shelf) fillControl() {
	s.index = indexOf("1")
	s.index.artifacts[1].size = 4
	copied := s.index
	copied.artifacts[0].size = 9
	s.n = copied.artifacts[0].size*10 + s.index.artifacts[1].size
	s.ok = matches(copied.artifacts[1], s.index.artifacts[1]) && copied.artifacts != s.index.artifacts
	s.done = true
}

// each ranges over a slice and indexes the array beside it, as a check of
// one table against another does.
func (s *shelf) each() {
	s.index = indexOf("2")
	listed := []artifact{{os: "linux", url: "a"}, {os: "darwin", url: "b", size: 2}}
	s.ok = true
	for i, a := range listed {
		s.n += s.index.artifacts[i].size
		if !matches(a, s.index.artifacts[i]) {
			s.ok = false
		}
	}
	s.done = true
}

// outOfRange indexes past the array's end.
func (s *shelf) outOfRange(i int) {
	s.index = indexOf("3")
	s.n = s.index.artifacts[i].size
	s.done = true
}

func (s *shelf) pastEnd() { s.outOfRange(2) }

// localArray keeps the array in a variable of its own.
func (s *shelf) localArray() {
	var table [3]artifact
	table[2] = artifact{os: "plan9", size: 5}
	table[0].size = 1
	s.n = table[0].size + table[2].size
	s.ok = table[1] == artifact{}
	s.done = true
}

func (a *artifact) grow() { a.size++ }

// addressed changes an element through a pointer to it.
func (s *shelf) addressed() {
	s.index = indexOf("4")
	p := &s.index.artifacts[0]
	p.size = 8
	s.n = s.index.artifacts[0].size
	s.done = true
}

// grown changes an element through a method with a pointer receiver.
func (s *shelf) grown() {
	s.index = indexOf("5")
	s.index.artifacts[0].grow()
	s.n = s.index.artifacts[0].size
	s.done = true
}

// literal writes the array as a literal of literals.
func (s *shelf) literal() {
	table := [2]artifact{{os: "linux", size: 2}, {size: 5}}
	s.n = table[0].size + table[1].size
	s.ok = table == [2]artifact{{os: "linux", size: 2}, {size: 5}}
	s.done = true
}

// keyed keys a map by such an array.
func (s *shelf) keyed() {
	seen := map[[2]artifact]int{}
	seen[indexOf("6").artifacts] = 7
	s.n = seen[indexOf("6").artifacts]
	s.done = true
}

// pointered holds an array of structs with a pointer in them, which the
// model does not hold whole.
func (s *shelf) pointered() {
	var links [1]struct{ next *shelf }
	s.ok = links[0].next == nil
	s.done = true
}

// fieldAddressed changes a field of an element through a pointer to it,
// taken before the index moves on.
func (s *shelf) fieldAddressed() {
	s.index = indexOf("7")
	i := 0
	p := &s.index.artifacts[i].size
	i = 1
	*p = 8
	s.n = s.index.artifacts[0].size*10 + s.index.artifacts[1].size + i
	s.done = true
}

// genericRows holds an array of an instance of another package's generic
// struct, which the model does not read.
func (s *shelf) genericRows() {
	var rows [1]kept.Row[int]
	s.n = rows[0].Value
	s.done = true
}

// fieldAddressedConst changes a field of an element through a pointer
// taken with a constant index.
func (s *shelf) fieldAddressedConst() {
	s.index = indexOf("8")
	p := &s.index.artifacts[1].size
	*p = 8
	s.n = s.index.artifacts[0].size*10 + s.index.artifacts[1].size
	s.done = true
}

// viaArray takes a pointer to an element of a slice whose index an array
// gives, then moves on the index into that array: the pointer keeps the
// element it was taken to.
func (t *table) viaArray() {
	order := [2]int{1, 0}
	i := 0
	p := &t.lines[order[i]].n
	i = 1
	*p = 7
	t.n = t.lines[1].n*10 + t.lines[0].n + i
	t.done = true
}

// labeled is a row with a field of an instance of another package's
// generic string type.
type labeled struct {
	n     int
	label kept.Label[int]
}

// labels compares two arrays of such rows, which Go finds different.
func (s *shelf) labels(a, b [1]labeled) {
	s.ok = a == b
	s.done = true
}

func (s *shelf) labelsDiffer() {
	s.labels([1]labeled{{n: 1, label: "x"}}, [1]labeled{{n: 1, label: "y"}})
}

// named is a row with a field of a named string type of the package,
// which the record holds as a string.
type named string

type namedRow struct {
	n    int
	name named
}

// namedRows compares two arrays that differ only in that field.
func (s *shelf) namedRows() {
	a := [1]namedRow{{n: 1, name: "x"}}
	b := [1]namedRow{{n: 1, name: "y"}}
	s.ok = a == b
	s.n = len(a[0].name)
	s.done = true
}

// looped is a row that reaches an array of itself.
type looped struct{ next *[1]looped }

// loops holds an array of it.
func (s *shelf) loops() {
	var rows [1]looped
	s.ok = rows[0].next == nil
	s.done = true
}
