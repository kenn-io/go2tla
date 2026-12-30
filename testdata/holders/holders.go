// Package holders is a fixture: functions made by sync.OnceFunc, held where
// the check can follow them and where it cannot.
package holders

import "sync"

func work() {}

// Accepted: a package variable and a local that are only called.

var loadOnce = sync.OnceFunc(work)

func global() { loadOnce() }

func local() {
	cleanup := sync.OnceFunc(work)
	cleanup()
	cleanup()
}

// Refused: a struct field, and a variable that is reassigned, has its
// address taken, is passed, is used in a function literal, holds a plain
// function a call returned, is declared in a loop or in a followed function,
// or is a parameter.

type holder struct{ release func() }

func newHolder() *holder { return &holder{release: sync.OnceFunc(work)} }

func (h *holder) field() { h.release() }

var reassigned = sync.OnceFunc(work)

func reassign() {
	reassigned()
	reassigned = sync.OnceFunc(work)
	reassigned()
}

var addressed = sync.OnceFunc(work)

func address() {
	addressed()
	p := &addressed
	_ = p
}

var passed = sync.OnceFunc(work)

func run(f func()) { f() }

func pass() {
	passed()
	run(passed)
}

var captured = sync.OnceFunc(work)

func capture() {
	captured()
	func() { captured() }()
}

func returned() func() { return sync.OnceFunc(work) }

func viaReturn() {
	f := returned()
	f()
}

func loop() {
	for i := 0; i < 2; i++ {
		do := sync.OnceFunc(work)
		do()
	}
}

func helper() {
	do := sync.OnceFunc(work)
	do()
}

func viaHelper() {
	helper()
	helper()
}

func param(do func()) { do() }

func deferred() {
	cleanup := sync.OnceFunc(work)
	defer cleanup()
}

func first() {
	cleanup := sync.OnceFunc(work)
	cleanup()
}

func second() {
	cleanup := sync.OnceFunc(work)
	cleanup()
}

var started = sync.OnceFunc(work)

func spawn() {
	started()
	go started()
}

type box struct{ once sync.Once }

func mixed(b *box) {
	loadOnce()
	*b = box{}
}

// Two declarations of one name in one function are two values.
func blocks() {
	{
		cleanup := sync.OnceFunc(work)
		cleanup()
	}
	{
		cleanup := sync.OnceFunc(work)
		cleanup()
	}
}

func block() {
	cleanup := sync.OnceFunc(work)
	cleanup()
	cleanup()
}
