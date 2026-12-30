// Command order prints each thing it does as it does it. A copy rewritten
// to call probes must print the same lines.
package main

import (
	"fmt"
	"sync"
)

type box struct {
	mu   sync.Mutex
	once sync.Once
	name string
}

func (b *box) setup() { say(b.name + " setup") }

func kind(i int) string {
	say(fmt.Sprint("kind ", i))
	return []string{"stop", "start", "other"}[i]
}

func say(what string) { fmt.Println(what) }

func index(i int) int {
	say(fmt.Sprint("index ", i))
	return i
}

func (b *box) value(v int) int {
	say(fmt.Sprint(b.name, " value ", v))
	return v
}

func (b *box) pair() (int, string) {
	say(b.name + " pair")
	return 7, "seven"
}

func (b *box) note(what string) { say(b.name + " noted " + what) }

func (b *box) try() bool {
	ok := b.mu.TryLock()
	say(fmt.Sprint(b.name, " try ", ok))
	return ok
}

func pick(b *box) *box {
	say("pick " + b.name)
	return b
}

func arg(what string) string {
	say("arg " + what)
	return what
}

// run has each shape a probe can go on.
func run(b *box, xs []int) (n int, s string) {
	// Go reads the receiver and the argument of a deferred call here, and
	// runs deferred calls newest first.
	defer pick(b).note(arg("first"))
	defer b.mu.Unlock()
	defer func() {
		say("literal")
	}()
	b.mu.Lock()
	// The operands of an assignment run from left to right.
	xs[index(1)] = b.value(index(2))
	say(fmt.Sprint("xs ", xs))
	if b.try() {
		say("locked twice")
	} else if !b.try() && b.value(3) == 3 {
		say("held")
	}
	for i := range xs {
		if i == 1 {
			continue
		}
		say(fmt.Sprint("turn ", i))
	}
	for {
		if b.value(4) > 0 {
			break
		}
	}
	ready := make(chan bool, 1)
	for i := range 3 {
		// A Do reads the function it is given each time, and runs it once.
		b.once.Do(pick(b).setup)
		switch kind(i) {
		case "stop":
			say("stopping")
			fallthrough
		case "start", "restart":
			say("starting")
			ready <- true
		default:
			say("neither")
		}
		select {
		case ok := <-ready:
			say(fmt.Sprint("ready ", ok))
		default:
			say("not ready")
		}
	}
	n, s = b.pair()
	return b.value(n), s
}

func (b *box) catch() { say(fmt.Sprint(b.name, " caught ", recover())) }

// risky panics, and a deferred call of its own recovers.
func (b *box) risky(xs []int) {
	defer b.catch()
	if len(xs) > 0 {
		defer say("deferred in a block")
	}
	// A literal called where it stands is part of risky. One that is only
	// handed on is not.
	func() { defer say("deferred in place") }()
	apply(func() { defer say("deferred by a callback") })
	say(fmt.Sprint(xs[index(9)]))
}

func apply(f func()) { f() }

func main() {
	n, s := run(&box{name: "b"}, make([]int, 3))
	say(fmt.Sprint("result ", n, " ", s))
	(&box{name: "r"}).risky(make([]int, 3))
}
