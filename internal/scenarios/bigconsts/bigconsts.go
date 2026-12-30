// Package bigconsts holds the fixtures for constants above the largest
// integer the checker holds, as math.MaxUint64.
package bigconsts

import "math"

type device struct {
	generation uint64
	// What the rules read.
	out int
}

func fresh() *device { return &device{generation: 3} }

// exhausted compares with constants past the checker's range, on either
// side, as Go does: the generation is never the largest uint64.
func (d *device) exhausted() {
	if d.generation == math.MaxUint64 {
		d.out += 1
	}
	if d.generation != math.MaxUint64 {
		d.out += 10
	}
	if d.generation < math.MaxUint64 && math.MaxUint64 > d.generation && d.generation <= math.MaxUint64 {
		d.out += 100
	}
	if math.MaxUint64 <= d.generation || d.generation >= math.MaxUint64 {
		d.out += 1000
	}
}

// adds does arithmetic with one whose answer is past the range too, which
// is refused.
func (d *device) adds() {
	d.generation += max(1, math.MaxUint64-d.generation)
}

// saturates adds and stops at the largest uint64, which the generation is
// far below, so it adds 39 and stores 42.
func (d *device) saturates() {
	d.generation += min(39, math.MaxUint64-d.generation)
	d.out = int(d.generation)
}

// saturatesControl adds 40.
func (d *device) saturatesControl() {
	d.generation += min(40, math.MaxUint64-d.generation)
	d.out = int(d.generation)
}

// saturatesNil reads what it subtracts through a nil pointer, which stops
// the program as in Go.
func (d *device) saturatesNil() {
	var p *device
	d.generation += min(1, math.MaxUint64-p.generation)
}

// nilGeneration compares through a nil pointer, which stops the program
// as in Go.
func (d *device) nilGeneration() {
	var p *device
	if p.generation == math.MaxUint64 {
		d.out = 1
	}
}
