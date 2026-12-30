package structs

import (
	"sync"
	"time"

	"go.kenn.io/go2tla/internal/scenarios/structs/kept"
)

// The literals below name a field of an embedded struct directly, as Go
// 1.27 allows, so lease's generation is a key of a target literal.

type lease struct {
	generation int
	owner      string
}

type target struct {
	lease
	kind int
}

// removal holds a lease two levels down.
type removal struct {
	target
	tail int
}

// renewal has a field of its own with the name of one of lease's.
type renewal struct {
	lease
	owner int
}

type lockedCount struct {
	mu sync.Mutex
	n  int
}

type lockedStep struct {
	lockedCount
	step int
}

type heldValue[T any] struct{ held T }

type numbered struct {
	heldValue[int]
	id int
}

type labelled[T any] struct {
	heldValue[T]
	id int
}

// label makes the literal in a generic function.
func label[T any](v T) labelled[T] { return labelled[T]{held: v, id: 1} }

type schedule struct {
	wait time.Duration
	from time.Time
}

type job struct {
	schedule
	id int
}

type pointing struct{ to *lease }

type chain struct {
	pointing
	id int
}

// report embeds a struct of another package of the module.
type report struct {
	kept.Summary
	id int
}

// promoted holds what a caller read from such a literal.
type promoted struct {
	calls int
	got   int
	owner string
}

func (p *promoted) next() int {
	p.calls++
	return p.calls
}

func (p *promoted) read(t target) { p.got, p.owner = t.generation*10+t.kind, t.owner }

func (p *promoted) value() { p.read(target{generation: 7, kind: 1}) }

func (p *promoted) pointer() { p.read(*&target{generation: 7, kind: 1, owner: "a"}) }

func (p *promoted) twoLevels() {
	r := removal{tail: 4, owner: "a", generation: 7, kind: 1}
	p.read(r.target)
	p.got += 100 * r.tail
}

// oneLevel names the lease whole, one level down.
func (p *promoted) oneLevel() {
	r := &removal{lease: lease{generation: 7}, tail: 4}
	p.read(r.target)
	p.got += 100 * r.tail
}

func (p *promoted) elements() {
	inSlice := []target{{kind: 1}, {generation: 7}}
	inPointers := []*target{{generation: 3, kind: 2}}
	inMap := map[string]removal{"a": {generation: 5, tail: 4}}
	p.got = inSlice[1].generation + inPointers[0].generation*10 + inMap["a"].generation*100
}

// ownName sets renewal's own owner, and the lease's keeps its zero value.
func (p *promoted) ownName() {
	r := renewal{owner: 4, generation: 7}
	p.got, p.owner = r.owner*10+r.generation, r.lease.owner
}

// inOrder makes three calls, in the order they are written.
func (p *promoted) inOrder() {
	p.read(target{kind: p.next(), generation: p.next()*10 + p.next()})
}

func (p *promoted) locked() {
	c := &lockedStep{n: 7, step: 1}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.n += c.step
	p.got = c.n
}

// addressed points to a field it set through the embedded struct.
func (p *promoted) addressed() {
	r := &removal{generation: 7, tail: 1}
	at := &r.generation
	*at++
	p.got = r.generation
}

func (p *promoted) instance() {
	n := numbered{held: 7, id: 1}
	p.got = n.held + n.id
}

func (p *promoted) genericFunction() {
	n, s := label(7), label("a")
	p.got, p.owner = n.held+n.id, s.held
}

func (p *promoted) duration() {
	j := job{wait: 10 * time.Minute, id: 1}
	p.got = int(j.wait/time.Minute) + j.id
}

func (p *promoted) instant() {
	start := time.Unix(1000, 0)
	j := &job{from: start.Add(time.Hour), id: 1}
	p.got = int(j.from.Sub(start)/time.Minute) + j.id
}

// writtenThrough writes the lease through the pointer the literal keeps.
func (p *promoted) writtenThrough() {
	l := &lease{generation: 1}
	c := chain{to: l, id: 1}
	c.to.generation += 6
	p.got, p.owner = l.generation, l.owner
}

func (p *promoted) anotherPackages() {
	r := report{Total: 7, id: 1}
	p.got = r.Total + r.id
}

var (
	firstTarget  = target{generation: 7, kind: 1}
	firstRemoval = removal{tail: 4, generation: 7}
	targets      = []target{{kind: 2}, {generation: 7, kind: 1}}
	firstJob     = job{id: 1, wait: 10 * time.Minute}
	changedJob   = job{id: 1, wait: 10 * time.Minute}
)

func (p *promoted) packageVariable() { p.read(firstTarget) }

// packageVariableDeep names the promoted field second, where the struct
// has another field.
func (p *promoted) packageVariableDeep() { p.got = firstRemoval.tail*10 + firstRemoval.generation }

func (p *promoted) packageDuration() { p.got = int(firstJob.wait/time.Minute) + firstJob.id }

// packageDurationChanged reads a variable the package changes, which lives
// in an object of its own.
func (p *promoted) packageDurationChanged() {
	id := changedJob.id
	changedJob.id = id
	p.got = int(changedJob.wait/time.Minute) + id
}

func (p *promoted) packageTable() { p.read(targets[1]) }

// pooled embeds a struct the model does not hold.
type pooled struct {
	sync.Pool
	id int
}

func (p *promoted) pool() {
	w := &pooled{New: nil, id: 1}
	p.got = w.id
}
