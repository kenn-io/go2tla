package stubs

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// dials calls operations the check gives a meaning of its own.
type dials struct {
	setting atomic.Pointer[event]
	count   atomic.Int64
	mu      sync.Mutex
	group   sync.WaitGroup
	once    sync.Once
	got     int
}

func freshDials() *dials { return &dials{} }

// setting reads a pointer in generic code, and fetch does in ordinary code.
func setting[T any](p *atomic.Pointer[T]) *T { return p.Load() }

func (g *dials) take(e *event) {
	if e != nil {
		g.got = e.n
	}
}

func (g *dials) fetch() *event { return g.setting.Load() }

func (g *dials) inGeneric()    { g.take(setting(&g.setting)) }
func (g *dials) inMethod()     { g.take(g.fetch()) }
func (g *dials) byValue()      { load := g.setting.Load; g.take(load()) }
func (g *dials) byExpression() { g.take((*atomic.Pointer[event]).Load(&g.setting)) }
func (g *dials) counted()      { g.got = int(g.count.Load()) }
func (g *dials) locked()       { g.mu.Lock(); g.mu.Unlock() }
func (g *dials) unlocksLater() { g.mu.Lock(); defer g.mu.Unlock() }
func (g *dials) waited()       { g.group.Wait() }
func (g *dials) ranOnce()      { g.once.Do(func() {}) }
func (g *dials) inferred()     { g.got = sync.OnceValue(func() int { return 1 })() }
func (g *dials) explicit()     { g.got = sync.OnceValue[int](func() int { return 1 })() }
func (g *dials) twoValues()    { g.got, _ = sync.OnceValues(func() (int, bool) { return 1, true })() }
func (g *dials) backwards() {
	for _, n := range slices.Backward([]int{7, 1}) {
		g.got = n
	}
}

// The check reads the first value of each of these by its syntax.
var (
	unset   = errors.New("unset")
	wrapped = fmt.Errorf("dial: %w", unset)
	renamed = unset
	seventh = strconv.Itoa(7)
)

func (g *dials) sevenIf(ok bool) {
	if ok {
		g.got = 7
	}
}

func (g *dials) readsUnset()   { g.sevenIf(unset != nil) }
func (g *dials) readsWrapped() { g.sevenIf(wrapped != nil) }
func (g *dials) readsRenamed() { g.sevenIf(renamed != nil) }
func (g *dials) readsSeventh() { g.sevenIf(seventh == "7") }

// textOf reads the text of an error the library made.
func (g *dials) textOf() { g.got = len(errors.New("unset").Error()) }

func (g *dials) inSeconds() { g.got = int((2 * time.Second).Seconds()) }
