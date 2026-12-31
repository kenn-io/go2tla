package lib

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"runtime/metrics"
	"slices"
	"strconv"
	"sync/atomic"
	"time"
	"unsafe"
)

// tree makes a graph of nodes with every field set.
func tree(depth int) *Node {
	n := &Node{N: depth, Data: []byte("7 "), Nums: []int{1, 2}, Queue: make(chan *Node, 4)}
	n.Inner.M, n.Inner.Deep.L, n.Inner.Deep.Row = 3, 4, [2]int{5, 6}
	if depth > 0 {
		n.Next = tree(depth - 1)
		n.Kids = []*Node{tree(depth - 1), tree(depth - 1)}
		n.ByKey = map[string]*Node{"k": tree(depth - 1)}
		n.Any = tree(depth - 1)
		// These end soon, since each level would hold as much again.
		n.Pair = [2]*Node{tree(0), tree(0)}
		n.Inner.Deep.Node = tree(0)
		n.Queue <- tree(0)
	}
	return n
}

func hold(n *Node, depth int) *Holder {
	h := &Holder{Node: n, Doer: tree(1), Get: func() *Node { return nil }}
	if depth > 0 {
		h.In = hold(tree(1), depth-1)
	}
	return h
}

type place struct {
	at unsafe.Pointer
	t  reflect.Type
}

// spot is a piece of memory an operand leads to, as it was before the call.
type spot struct {
	now, old reflect.Value
	// queued is the length of a channel, and shut whether it was closed.
	queued int
	shut   bool
	// near and far say which operands lead there, with one pointer or more.
	near, far [4]bool
}

// memory collects what values lead to.
type memory map[place]*spot

func (m memory) walk(v reflect.Value, operand, pointers int) {
	switch v.Kind() {
	case reflect.Pointer:
		if !v.IsNil() {
			m.visit(v.UnsafePointer(), v.Elem(), operand, pointers+1)
		}
	case reflect.Interface:
		if !v.IsNil() {
			m.walk(v.Elem(), operand, pointers)
		}
	case reflect.Struct:
		for i := range v.NumField() {
			f := v.Field(i)
			if !f.CanInterface() {
				if !f.CanAddr() {
					continue
				}
				// A private field of a library, as an error's.
				f = reflect.NewAt(f.Type(), f.Addr().UnsafePointer()).Elem()
			}
			m.walk(f, operand, pointers)
		}
	case reflect.Slice:
		// The room beyond the length belongs to the slice too.
		if v.Cap() > 0 {
			all := v.Slice(0, v.Cap())
			for i := range all.Len() {
				m.visit(all.Index(i).Addr().UnsafePointer(), all.Index(i), operand, pointers+1)
			}
		}
	case reflect.Array:
		for i := range v.Len() {
			m.walk(v.Index(i), operand, pointers)
		}
	case reflect.Map, reflect.Chan:
		if !v.IsNil() {
			m.visit(v.UnsafePointer(), v, operand, pointers+1)
		}
	}
}

// waiting gives what a channel of nodes holds, and leaves it as it was. A closed
// one gives nothing.
func waiting(v reflect.Value) []reflect.Value {
	c, ok := v.Interface().(chan *Node)
	if !ok || closedChannel(c) {
		return nil
	}
	var out []reflect.Value
	for range len(c) {
		n := <-c
		c <- n
		out = append(out, reflect.ValueOf(n))
	}
	return out
}

// closedChannel asks a channel whether it is closed, which only a send tells
// where it holds something. It leaves the order as it was.
func closedChannel(c chan *Node) (closed bool) {
	defer func() { closed = recover() != nil }()
	held := len(c)
	select {
	case c <- nil:
		for range held {
			c <- <-c
		}
		<-c
	default: // open, and full or nil
	}
	return false
}

// look takes down what a piece of memory holds now.
func look(v reflect.Value) *spot {
	s := &spot{now: v, old: reflect.New(v.Type()).Elem()}
	if v.Kind() == reflect.Map {
		// The map itself, not the variable that holds it.
		s.now = reflect.ValueOf(v.Interface())
		s.old.Set(reflect.MakeMap(v.Type()))
		for k, e := range v.Seq2() {
			s.old.SetMapIndex(k, e)
		}
	} else if v.Kind() == reflect.Chan {
		s.now = reflect.ValueOf(v.Interface())
		s.old.Set(v)
		s.queued = v.Len()
		if c, ok := v.Interface().(chan *Node); ok {
			s.shut = closedChannel(c)
		}
	} else {
		s.old.Set(v)
	}
	return s
}

func (m memory) visit(at unsafe.Pointer, v reflect.Value, operand, pointers int) {
	key := place{at, v.Type()}
	s := m[key]
	if s == nil {
		s = look(v)
		m[key] = s
	}
	seen := &s.near
	if pointers > 1 {
		seen = &s.far
	}
	if seen[operand] {
		return
	}
	seen[operand] = true
	switch v.Kind() {
	case reflect.Map:
		for _, e := range v.Seq2() {
			m.walk(e, operand, pointers)
		}
		return
	case reflect.Chan:
		for _, e := range waiting(v) {
			m.walk(e, operand, pointers)
		}
		return
	}
	m.walk(v, operand, pointers)
}

func same(a, b reflect.Value) bool {
	switch a.Kind() {
	case reflect.Func:
		return a.IsNil() == b.IsNil()
	case reflect.Slice:
		return a.Pointer() == b.Pointer() && a.Len() == b.Len() && a.Cap() == b.Cap()
	case reflect.Map, reflect.Chan:
		return a.Pointer() == b.Pointer()
	case reflect.Interface:
		if a.IsNil() || b.IsNil() {
			return a.IsNil() == b.IsNil()
		}
		if !a.Elem().Comparable() || !b.Elem().Comparable() {
			return a.Elem().Type() == b.Elem().Type()
		}
	}
	return a.Equal(b)
}

// A leaf is a piece of memory that is no struct or array, by the type it is a
// field or an element of.
type leaf struct{ Type, Field string }

// changed lists the leaves that differ.
func (s *spot) changed() []leaf {
	own := s.now.Type().String()
	switch s.now.Kind() {
	case reflect.Chan:
		if c, ok := s.now.Interface().(chan *Node); s.now.Len() != s.queued || ok && closedChannel(c) != s.shut {
			return []leaf{{Type: own}}
		}
		return nil
	case reflect.Map:
		if s.now.Len() != s.old.Len() {
			return []leaf{{Type: own}}
		}
		for k, e := range s.now.Seq2() {
			if o := s.old.MapIndex(k); !o.IsValid() || !same(e, o) {
				return []leaf{{Type: own}}
			}
		}
		return nil
	}
	return differ(s.now, s.old, leaf{Type: own})
}

func differ(now, old reflect.Value, at leaf) []leaf {
	var out []leaf
	switch now.Kind() {
	case reflect.Struct:
		for i := range now.NumField() {
			owner := now.Type().String()
			if now.Type().Name() == "" {
				owner = "lib.Inner.Deep"
			}
			out = append(out, differ(now.Field(i), old.Field(i), leaf{owner, now.Type().Field(i).Name})...)
		}
		return out
	case reflect.Array:
		for i := range now.Len() {
			out = append(out, differ(now.Index(i), old.Index(i), leaf{Type: now.Type().Elem().String()})...)
		}
		return out
	}
	if !same(now, old) {
		return []leaf{at}
	}
	return nil
}

// Event is one thing a call did to memory the caller holds.
type Event struct {
	Func, Mode string
	// What is "changed", "changed later" where a goroutine did it after the
	// function returned, "kept" for memory the package state still leads to,
	// or "given N" for what result N leads to.
	What string
	// Type and Field name the memory.
	Type, Field string
	// Near and Far list the operands that lead there with one pointer or more.
	Near, Far []int
	// New is set for memory no operand led to before the call.
	New bool
}

func (s *spot) event(what, name, mode string, at leaf) Event {
	e := Event{Func: name, Mode: mode, What: what, Type: at.Type, Field: at.Field}
	for i := range 4 {
		if s.near[i] {
			e.Near = append(e.Near, i)
		}
		if s.far[i] {
			e.Far = append(e.Far, i)
		}
	}
	return e
}

func operands(mode string) (a, b *Node, h *Holder, l []*Node) {
	a, b = tree(3), tree(3)
	switch mode {
	case "same":
		b = a
		h, l = hold(a, 1), []*Node{a, a}
	case "linked":
		b = a.Next
		h, l = hold(a.Next.Next, 1), a.Kids
	default:
		h, l = hold(tree(2), 1), []*Node{tree(2), tree(2)}
	}
	return a, b, h, l
}

// guard ends the program where a generated function runs away with the memory
// or the time of the machine. It must not stop the world, which waits for a
// function that spins. The functions take 23 to 44 seconds on GitHub's
// runners, and once took a minute.
func guard() {
	const limit = 512 << 20
	sample := []metrics.Sample{{Name: "/memory/classes/total:bytes"}}
	for start := time.Now(); time.Since(start) < 3*time.Minute; time.Sleep(20 * time.Millisecond) {
		if metrics.Read(sample); sample[0].Value.Uint64() > limit {
			fmt.Fprintln(os.Stderr, "the functions take too much memory, in", running.Load())
			os.Exit(3)
		}
	}
	fmt.Fprintln(os.Stderr, "the functions take too long, in", running.Load())
	os.Exit(3)
}

// running names the function being run.
var running atomic.Value

// Report runs each function on operands that share nothing, on some that are
// one object, and on some that lead to each other.
func Report() {
	go guard()
	out := json.NewEncoder(os.Stdout)
	// Some functions print.
	os.Stdout, _ = os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	for _, f := range slices.Concat(seeds, known, generated) {
		for _, mode := range []string{"apart", "same", "linked"} {
			running.Store(f.Name)
			reset()
			late = make(chan struct{})
			a, b, h, l := operands(mode)
			held := memory{}
			for i, v := range []any{a, b, h, l} {
				held.walk(reflect.ValueOf(v), i, 0)
			}
			var r *Node
			var rh *Holder
			func() {
				// What a function did before it failed counts.
				defer func() { _ = recover() }()
				r, rh = f.F(a, b, h, l)
			}()
			seen := map[string]bool{}
			tell := func(e Event) {
				line, _ := json.Marshal(e)
				if !seen[string(line)] {
					seen[string(line)] = true
					_ = out.Encode(e)
				}
			}
			changes := func(what string) {
				for _, s := range held {
					for _, at := range s.changed() {
						tell(s.event(what, f.Name, mode, at))
					}
				}
			}
			changes("changed")
			after := func(what string, vs ...any) {
				to := memory{}
				for _, v := range vs {
					if v != nil {
						to.walk(reflect.ValueOf(v), 0, 0)
					}
				}
				for key := range to {
					if s := held[key]; s != nil {
						tell(s.event(what, f.Name, mode, leaf{Type: s.now.Type().String()}))
					}
				}
			}
			after("kept", state, stateH, stateDo, stateErr, reader, stateReader)
			for i, v := range []any{r, rh} {
				after("given "+strconv.Itoa(i), v)
			}
			// What a goroutine does from here on, the call did not wait for.
			before := held
			held = memory{}
			for i, v := range []any{a, b, h, l} {
				held.walk(reflect.ValueOf(v), i, 0)
			}
			// The call may have cut the way by which it reached a place, or all
			// ways to it. A goroutine may have it still.
			for key, was := range before {
				s := held[key]
				if s == nil {
					s = look(was.now)
					held[key] = s
				}
				for i := range s.near {
					s.near[i] = s.near[i] || was.near[i]
					s.far[i] = s.far[i] || was.far[i]
				}
			}
			close(late)
			lateDone.Wait()
			for key, s := range held {
				for _, at := range s.changed() {
					e := s.event("changed later", f.Name, mode, at)
					e.New = before[key] == nil
					tell(e)
				}
			}
		}
	}
	_ = out.Encode(Event{What: "done"})
}
