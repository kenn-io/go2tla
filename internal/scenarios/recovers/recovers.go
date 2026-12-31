// Package recovers holds the fixtures for recover in a scenario check. Each
// function stores 42 when Go runs it, and its control stores another
// number. The panics come from a nil pointer, which the model stops on as
// Go does.
package recovers

import (
	"errors"
	"sync"
)

type box struct {
	mu   sync.Mutex
	once sync.Once
	wg   sync.WaitGroup
	n    int
	out  int
	next *box
	got  any
}

func fresh() *box { return &box{} }

// recoverInLiteral stops the panic of a nil pointer with a deferred
// literal, which sees a value that is not nil.
func (b *box) recoverInLiteral() {
	defer func() {
		if r := recover(); r != nil {
			b.out = 42
		}
	}()
	b.out = b.next.n
}

// recoverInLiteralControl does not panic, so recover gives nil.
func (b *box) recoverInLiteralControl() {
	b.next = &box{n: 7}
	defer func() {
		if r := recover(); r != nil {
			b.out = 42
		}
	}()
	b.out = b.next.n
}

// stopPanic is deferred directly, so its recover stops the panic.
func (b *box) stopPanic() {
	if recover() == nil {
		return
	}
	b.out = 42
}

// recoverInMethod defers a method that calls recover.
func (b *box) recoverInMethod() {
	defer b.stopPanic()
	b.out = b.next.n
}

// recoverInMethodControl does not panic.
func (b *box) recoverInMethodControl() {
	b.next = &box{n: 9}
	defer b.stopPanic()
	b.out = b.next.n
}

// read panics in a function the caller reads in place.
func (b *box) read() int { return b.next.n }

// safely returns the panic of read as an error, through a named result.
func (b *box) safely() (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = errors.New("read panicked")
		}
	}()
	b.n = b.read()
	return nil
}

// returnsAfterTheRecover goes on after the call that recovered, and reads
// its result.
func (b *box) returnsAfterTheRecover() {
	if err := b.safely(); err != nil {
		b.out = 40
	}
	b.out += 2
}

// returnsAfterTheRecoverControl has nothing to recover.
func (b *box) returnsAfterTheRecoverControl() {
	b.next = &box{n: 1}
	if err := b.safely(); err != nil {
		b.out = 40
	}
	b.out += 2
}

// keep is the deferred function's helper: recover in it is not called by
// the deferred function directly, and gives nil.
func (b *box) keep() {
	b.got = recover()
}

// recoverInAHelper defers a literal that calls recover through a helper,
// which does not stop the panic.
func (b *box) recoverInAHelper() {
	defer func() {
		b.keep()
	}()
	b.out = b.next.n
}

// recoverOutsideAPanic calls recover outside a deferred function, which
// gives nil.
func (b *box) recoverOutsideAPanic() {
	if recover() == nil {
		b.out = 42
	}
}

// keepsTheValue keeps what recover gave.
func (b *box) keepsTheValue() {
	defer func() { b.got = recover() }()
	b.out = b.next.n
}

// keepsTheValueControl keeps the nil of a recover with no panic.
func (b *box) keepsTheValueControl() {
	b.next = &box{}
	defer func() { b.got = recover() }()
	b.out = b.next.n
}

// armedTooLate panics before the deferred recover is armed.
func (b *box) armedTooLate() {
	b.out = b.next.n
	defer func() { recover() }()
}

// unlockedOnThePanic lets the lock go in its deferred unlock, which runs
// on the panic too, before the recover stops it.
func (b *box) unlockedOnThePanic() {
	defer func() { recover() }()
	b.mu.Lock()
	defer b.mu.Unlock()
	b.n = b.next.n
}

// unlockedControl unlocks only on a return, so after the panic the lock
// stays held.
func (b *box) unlockedControl() {
	defer func() { recover() }()
	b.mu.Lock()
	b.n = b.next.n
	b.mu.Unlock()
}

// lockAndAdd takes the lock after the other caller's panic.
func (b *box) lockAndAdd() {
	b.mu.Lock()
	b.out = 42
	b.mu.Unlock()
}

// readLocked panics with its own deferred unlock armed.
func (b *box) readLocked() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.next.n
}

// throughADeferral panics in a call whose deferred unlock runs before the
// recover of its caller, so the lock is free after it.
func (b *box) throughADeferral() {
	b.recoverRead()
	b.lockAndAdd()
}

func (b *box) recoverRead() {
	defer func() { recover() }()
	b.n = b.readLocked()
}

// throughADeferralControl keeps what it read, with no panic.
func (b *box) throughADeferralControl() {
	b.next = &box{n: 7}
	b.recoverRead()
	b.out = b.n
}

// readKeepingTheLock is readLocked with an unlock a panic skips. Its
// deferred call does not let the lock go.
func (b *box) readKeepingTheLock() int {
	defer b.count()
	b.mu.Lock()
	n := b.next.n
	b.mu.Unlock()
	return n
}

func (b *box) count() { b.n++ }

// keepsTheLock leaves the lock held after the recover.
func (b *box) keepsTheLock() {
	defer func() { recover() }()
	b.n = b.readKeepingTheLock()
}

// digit appends a digit to out.
func (b *box) digit(n int) { b.out = b.out*10 + n }

// throughTwoDeferrals runs the deferred calls of both functions the panic
// leaves, the inner ones first and the last armed first. The one after the
// panic is not armed.
func (b *box) throughTwoDeferrals() {
	defer func() {
		if recover() != nil && b.out == 321 {
			b.out = 42
		}
	}()
	b.outer()
	b.digit(9)
}

func (b *box) outer() {
	defer b.digit(1)
	b.inner()
	b.digit(8)
}

func (b *box) inner() {
	defer b.digit(2)
	defer b.digit(3)
	b.n = b.next.n
	defer b.digit(7)
}

// throughTwoDeferralsControl does not panic.
func (b *box) throughTwoDeferralsControl() {
	b.next = &box{}
	b.throughTwoDeferrals()
}

// stoppedBelow recovers in the inner function, before the deferred call of
// the function around it, which then returns as usual.
func (b *box) stoppedBelow() {
	defer func() {
		if recover() == nil && b.out == 41 {
			b.out++
		}
	}()
	b.stopsBelow()
}

func (b *box) stopsBelow() {
	defer func() { b.out++ }()
	if b.safely() != nil {
		b.out = 40
	}
}

// stoppedBelowControl has nothing to recover.
func (b *box) stoppedBelowControl() {
	b.next = &box{}
	b.stoppedBelow()
}

// lateRecover lets the lock go in a call the panic leaves, though the
// recover of that call is not armed yet.
func (b *box) lateRecover() {
	b.stopsLate()
	b.lockAndAdd()
}

func (b *box) stopsLate() {
	defer func() { recover() }()
	b.recoversTooLate()
}

func (b *box) recoversTooLate() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.n = b.next.n
	defer func() { recover() }()
}

// panicsWhileUnwinding panics again in a deferred call the first panic runs.
func (b *box) panicsWhileUnwinding() {
	defer func() { recover() }()
	b.panicsTwice()
}

func (b *box) panicsTwice() {
	defer func() { b.n = b.next.n }()
	b.n = b.next.n
}

// recoverInto is a generic function whose recover stops the panic.
func recoverInto[T any](to *T, value T) {
	if recover() != nil {
		*to = value
	}
}

// throughAGenericRecover names the type argument of its deferred recover,
// and lets the lock go in the call the panic leaves.
func (b *box) throughAGenericRecover() {
	b.recoverGenerically()
	b.lockAndAdd()
}

func (b *box) recoverGenerically() {
	defer recoverInto[int](&b.n, 1)
	b.n = b.readLocked()
}

// keepsTheLockGenerically leaves the lock held after the recover.
func (b *box) keepsTheLockGenerically() {
	defer recoverInto[int](&b.n, 1)
	b.n = b.readKeepingTheLock()
}

type recoverer interface{ stop() }

func (b *box) stop() { recover() }

// throughAnInterfaceDeferral defers its recover through an interface, where
// the check does not look for one before it reads the call that panics.
func (b *box) throughAnInterfaceDeferral() {
	var s recoverer = b
	defer s.stop()
	b.n = b.readLocked()
}

// pad holds more locals than the model keeps in one flat map, so a
// function that calls it is laid out a frame at a time.
func (b *box) pad() {
	v0 := b.n + 0
	v1 := b.n + 1
	v2 := b.n + 2
	v3 := b.n + 3
	v4 := b.n + 4
	v5 := b.n + 5
	v6 := b.n + 6
	v7 := b.n + 7
	v8 := b.n + 8
	v9 := b.n + 9
	v10 := b.n + 10
	v11 := b.n + 11
	v12 := b.n + 12
	v13 := b.n + 13
	v14 := b.n + 14
	v15 := b.n + 15
	v16 := b.n + 16
	v17 := b.n + 17
	v18 := b.n + 18
	v19 := b.n + 19
	v20 := b.n + 20
	v21 := b.n + 21
	v22 := b.n + 22
	v23 := b.n + 23
	v24 := b.n + 24
	v25 := b.n + 25
	v26 := b.n + 26
	v27 := b.n + 27
	v28 := b.n + 28
	v29 := b.n + 29
	v30 := b.n + 30
	v31 := b.n + 31
	v32 := b.n + 32
	v33 := b.n + 33
	v34 := b.n + 34
	v35 := b.n + 35
	b.n = v0 + v1 + v2 + v3 + v4 + v5 + v6 + v7 + v8 + v9 + v10 + v11 + v12 + v13 + v14 + v15 + v16 + v17 + v18 + v19 + v20 + v21 + v22 + v23 + v24 + v25 + v26 + v27 + v28 + v29 + v30 + v31 + v32 + v33 + v34 + v35
}

// returnsAfterTheRecoverPadded is returnsAfterTheRecover with many locals.
func (b *box) returnsAfterTheRecoverPadded() {
	b.pad()
	b.returnsAfterTheRecover()
}

// returnsAfterTheRecoverPaddedControl has nothing to recover.
func (b *box) returnsAfterTheRecoverPaddedControl() {
	b.pad()
	b.returnsAfterTheRecoverControl()
}

// errEmpty is an error of the package.
var errEmpty = errors.New("recovers: empty")

// panicWithText panics with a string.
func (b *box) panicWithText() {
	b.out = 1
	panic("recovers: no " + "value")
}

// panicWithAnError panics with an error.
func (b *box) panicWithAnError() {
	panic(errEmpty)
}

// panicWithNil panics with a nil error.
func (b *box) panicWithNil() {
	var err error
	panic(err)
}

// checked panics where n is not set, and the recover of its caller turns
// that into an error.
func (b *box) checked() {
	if b.n == 0 {
		panic("recovers: n is not set")
	}
	b.out = b.n
}

// recoverAPanicCall recovers the panic checked makes.
func (b *box) recoverAPanicCall() {
	defer func() {
		if recover() != nil {
			b.out = 42
		}
	}()
	b.checked()
}

// recoverAPanicCallControl sets n, so checked does not panic.
func (b *box) recoverAPanicCallControl() {
	defer func() {
		if recover() != nil {
			b.out = 42
		}
	}()
	b.n = 5
	b.checked()
}

// panicWithANumber panics with an int, which the check does not read.
func (b *box) panicWithANumber() {
	panic(7)
}

// fault is an error type of the package, whose text the check does not
// know.
type fault struct{ code int }

func (*fault) Error() string { return "fault" }

// panicWithAFault panics with an error whose text the check does not know.
func (b *box) panicWithAFault() {
	var err error = &fault{}
	panic(err)
}

// panicWithAConcreteFault panics with a *fault, not put in an error first.
func (b *box) panicWithAConcreteFault() {
	panic(&fault{code: 1})
}

// panicInADeferredCall panics in a deferred call that runs before the
// deferred recover, which the model does not follow.
func (b *box) panicInADeferredCall() {
	defer func() { recover() }()
	defer func() { b.out = b.next.n }()
	b.out = 1
}

// panicInOnce panics in the function a sync.Once runs. Go then counts the
// Once as done, which the model does not follow past the recover.
func (b *box) panicInOnce() {
	defer func() { recover() }()
	b.once.Do(func() { b.out = b.next.n })
}

// sendOnClosed sends on a closed channel, which panics after the send
// changed what the model holds.
func (b *box) sendOnClosed() {
	ch := make(chan int, 1)
	close(ch)
	defer func() { recover() }()
	ch <- 1
}

// negativeCounter takes a WaitGroup's counter below zero.
func (b *box) negativeCounter() {
	defer func() { recover() }()
	b.wg.Done()
}

// unlockedSetup unlocks a free mutex, a fatal error no recover stops.
func unlockedSetup() (b *box) {
	b = &box{}
	defer func() { recover() }()
	b.mu.Unlock()
	return b
}

// stopper stops a panic.
type stopper interface{ stop(b *box) }

// eager recovers, and then does what the check does not read.
type eager struct{ n int }

func (r *eager) stop(b *box) {
	recover()
	for range [2]int{} {
		b.n++
	}
}

// recovering recovers and stores 42.
type recovering struct{ n int }

func (r *recovering) stop(b *box) {
	if recover() != nil {
		b.out = 42
	}
}

// pick returns a stopper of either type, so a call of its stop may run
// either one.
func pick(n int) stopper {
	if n > 0 {
		return &eager{}
	}
	return &recovering{}
}

// throughAnInterface defers a method of an interface, whose types the
// check reads one at a time, one of them refused.
func (b *box) throughAnInterface() {
	s := pick(b.n)
	defer s.stop(b)
	b.out = b.next.n
}

// outOfRange reads past the end of a slice, and recovers.
func (b *box) outOfRange() {
	defer func() {
		if recover() != nil {
			b.out = 42
		}
	}()
	s := []int{}
	b.out = s[b.n]
}

// inRange reads inside the slice.
func (b *box) inRange() {
	defer func() {
		if recover() != nil {
			b.out = 42
		}
	}()
	s := []int{7}
	b.out = s[b.n]
}

// maybe recovers only where n is large, which it is not here, so its
// panic goes on to its caller.
func (b *box) maybe() {
	defer func() {
		if b.n > 5 {
			recover()
		}
	}()
	b.out = b.next.n
}

// recoverWhatACallPassesOn recovers the panic maybe passes on.
func (b *box) recoverWhatACallPassesOn() {
	defer func() {
		if recover() != nil {
			b.out = 42
		}
	}()
	b.maybe()
}

// recoverWhatACallPassesOnControl has nothing to recover.
func (b *box) recoverWhatACallPassesOnControl() {
	b.next = &box{n: 4}
	defer func() {
		if recover() != nil {
			b.out = 42
		}
	}()
	b.maybe()
}

// closer is a deferred call through an interface.
type closer interface{ close(b *box) }

// eagerCloser recovers, and then does what the check does not read.
type eagerCloser struct{ n int }

func (r *eagerCloser) close(b *box) {
	recover()
	for range [2]int{} {
		b.n++
	}
}

// quietCloser does not recover.
type quietCloser struct{ n int }

func (r *quietCloser) close(b *box) { b.out = 42 }

// pickCloser returns a closer of either type.
func pickCloser(n int) closer {
	if n > 0 {
		return &eagerCloser{}
	}
	return &quietCloser{}
}

// closedThroughAnInterface defers a call that recovers only in the type the
// check refuses.
func (b *box) closedThroughAnInterface() {
	c := pickCloser(b.n)
	defer c.close(b)
	b.out = 1
}

// closedControl does not defer the call.
func (b *box) closedControl() {
	c := pickCloser(b.n)
	_ = c
	b.out = 1
}

// loader is what a box reads a number through.
type loader interface{ load(b *box) int }

// onceLoader runs a function once and then holds a complex number, which
// the check does not read, so the check takes back what it read of load.
type onceLoader struct{}

func (onceLoader) load(b *box) int {
	b.once.Do(func() { b.n++ })
	var c complex128
	_ = c
	return 1
}

// plainLoader reads the next box. The check reads it after onceLoader, so
// its instructions take the numbers of the ones the check took back.
type plainLoader struct{}

func (plainLoader) load(b *box) int {
	n := 1
	n++
	n++
	n++
	return n + b.next.n - 4
}

// besideAnUnreadType recovers the panic of a method of an interface that
// another type of the package implements with code the check takes back.
func (b *box) besideAnUnreadType() {
	defer func() {
		if recover() != nil {
			b.out = 42
		}
	}()
	var l loader = plainLoader{}
	b.out = l.load(b)
}

// besideAnUnreadTypeControl does not panic.
func (b *box) besideAnUnreadTypeControl() {
	b.next = &box{n: 7}
	defer func() {
		if recover() != nil {
			b.out = 42
		}
	}()
	var l loader = plainLoader{}
	b.out = l.load(b)
}
