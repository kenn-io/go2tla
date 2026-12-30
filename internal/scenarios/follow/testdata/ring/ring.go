// Package ring keeps the last entries put in it. It builds on a second
// package, and both are generic.
package ring

import (
	"errors"
	"sync"
	"time"

	"go.kenn.io/go2tla/internal/scenarios/follow/testdata/ring/link"
)

type Ring[K comparable, V any] struct {
	list  *link.List[K, V]
	nodes map[K]*link.Node[K, V]
	size  int
	spare link.Node[K, V]
	lock  sync.RWMutex
	hook  func(K)
}

// Spare passes the address of a field to the other package, which keeps it.
func (r *Ring[K, V]) Spare(v V) (V, bool) {
	link.Loop(&r.spare, v)
	return r.spare.Value, link.Looped(&r.spare)
}

func New[K comparable, V any](size int) *Ring[K, V] {
	return &Ring[K, V]{list: link.New[K, V](), nodes: make(map[K]*link.Node[K, V]), size: size}
}

func (r *Ring[K, V]) Put(k K, v V) (dropped bool) {
	if n, ok := r.nodes[k]; ok {
		n.Value = v
		return
	}
	r.nodes[k] = r.list.Push(k, v)
	if r.list.Size() > r.size {
		last := r.list.Last()
		r.list.Drop(last)
		delete(r.nodes, last.Key)
		dropped = true
	}
	return
}

func (r *Ring[K, V]) Get(k K) (v V, ok bool) {
	if n, ok := r.nodes[k]; ok {
		return n.Value, true
	}
	return
}

// Count is no entry of the opening the tests use.
func (r *Ring[K, V]) Count() int { return len(r.nodes) }

// Each function below holds one thing a followed body may not, because the
// check has no fact about it in this package.
var total int

type reader interface{ Size() int }

func Global[K comparable, V any](r *Ring[K, V]) int { return total + r.size }
func Closure[K comparable, V any](r *Ring[K, V]) int {
	n := 0
	func() { n = r.size }()
	return n
}
func Local[K comparable, V any](r *Ring[K, V]) int { n := r.size; p := &n; return *p }
func Dynamic[K comparable, V any](r *Ring[K, V]) int {
	var s reader = r.list
	return s.Size()
}
func Slices[K comparable, V any](r *Ring[K, V]) int { return len(append([]int{}, r.size)) }
func Seconds[K comparable, V any](r *Ring[K, V]) int {
	return int(time.Duration(r.size).Seconds())
}
func Later[K comparable, V any](r *Ring[K, V]) int {
	time.AfterFunc(0, func() { r.size++ })
	return r.size
}
func Launch[K comparable, V any](r *Ring[K, V]) int { go r.Count(); return r.size }

// Full makes a new error each time.
func (r *Ring[K, V]) Full() error {
	r.lock.Lock()
	full := r.list.Size() == r.size
	r.lock.Unlock()
	if full {
		return errors.New("the ring is full")
	}
	return nil
}

func Guarded[K comparable, V any](r *Ring[K, V]) bool {
	return r.size > 0 && errors.New("made on the right") != nil
}
func Vague[K comparable](r *Ring[K, string], text string) error { return errors.New(text) }
func Reads[K comparable, V any](r *Ring[K, V]) int {
	r.lock.RLock()
	return r.size
}
func Tries[K comparable, V any](r *Ring[K, V]) bool { return r.lock.TryLock() }
func Sets[K comparable, V any](r *Ring[K, V], hook func(K)) int {
	r.hook = hook
	if r.hook != nil {
		total++
	}
	return r.size
}

// Hooked has a function any package can set.
type Hooked struct {
	Hook func()
	size int
}

func Hooks(h *Hooked) int {
	if h.Hook != nil {
		return 0
	}
	return h.size
}

// Sized has a branch the check cannot read, for a size no caller here has.
func Sized(size int) int {
	if size <= 0 || size > 8 {
		total++
		return 0
	}
	return size * 2
}

// Flipped takes that branch, though the size it is given does not say so.
func Flipped(size int) int {
	size = -size
	if size <= 0 {
		total++
	}
	return size
}

// Promoted locks a mutex embedded in a field, which the call does not name.
type Promoted struct{ in inner }
type inner struct {
	size int
	sync.Mutex
}

type extent struct{ low, high int }

type span struct {
	extent
	step int
}

// Width makes a literal that names a field of an embedded struct. Only this
// package can name the field.
func Width(step int) int {
	s := &span{high: 7, step: step}
	return s.extent.high + s.extent.low + s.step
}

func Promotes(p *Promoted) int { p.in.Lock(); return p.in.size }
