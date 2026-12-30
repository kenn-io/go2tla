// Package afterfunc holds the fixtures for time.AfterFunc, whose function
// runs on a goroutine of its own, and the Stop and Reset of its timer.
package afterfunc

import (
	"net/http"
	"sync"
	"time"

	"go.kenn.io/go2tla/internal/scenarios/afterfunc/lib"
)

type box struct {
	mu      sync.Mutex
	fired   bool
	stopped bool
	reset   bool
	n       int
	ran     chan struct{}
	t       *time.Timer
	nilC    bool
}

func fresh() *box { return &box{ran: make(chan struct{})} }

// stopFirst stops a timer that in Go does not fire for an hour, after a
// lock, where the model may run another goroutine first.
func (b *box) stopFirst() {
	t := time.AfterFunc(time.Hour, func() {
		b.mu.Lock()
		b.fired = true
		b.mu.Unlock()
	})
	b.mu.Lock()
	b.mu.Unlock()
	b.stopped = t.Stop()
}

// fireFirst waits until the function ran, then stops the timer.
func (b *box) fireFirst() {
	t := time.AfterFunc(time.Nanosecond, func() {
		b.fired = true
		b.ran <- struct{}{}
	})
	<-b.ran
	b.stopped = t.Stop()
}

// resetAfterFire waits until the function ran, resets the timer, and waits
// until it ran again.
func (b *box) resetAfterFire() {
	t := time.AfterFunc(time.Nanosecond, func() {
		b.n++
		b.ran <- struct{}{}
	})
	<-b.ran
	b.reset = t.Reset(time.Nanosecond)
	<-b.ran
}

// resetPending resets a timer that has not fired, which keeps one run.
func (b *box) resetPending() {
	t := time.AfterFunc(time.Hour, func() { b.n++ })
	b.reset = t.Reset(time.Hour)
	b.stopped = t.Stop()
}

// resetMany resets a timer that fired, again and again, more often than
// the check starts goroutines for one AfterFunc.
func (b *box) resetMany() {
	t := time.AfterFunc(time.Nanosecond, func() { b.ran <- struct{}{} })
	for range 6 {
		<-b.ran
		t.Reset(time.Nanosecond)
	}
}

// freshTimed makes a box whose timer Setup starts, which signals each run.
func freshTimed() *box {
	b := &box{ran: make(chan struct{})}
	b.t = time.AfterFunc(time.Nanosecond, func() {
		b.n++
		b.ran <- struct{}{}
	})
	return b
}

// resetSetupTimer waits for the run of the timer Setup started, resets it,
// and waits for the run after.
func (b *box) resetSetupTimer() {
	<-b.ran
	b.reset = b.t.Reset(time.Nanosecond)
	<-b.ran
}

// readC reads the channel of a timer AfterFunc made, which is nil.
func (b *box) readC() {
	t := time.AfterFunc(time.Hour, func() {})
	b.nilC = t.C == nil
	t.Stop()
}

// wrapped embeds a timer, whose Stop it gets.
type wrapped struct{ *time.Timer }

func (b *box) stopWrapped() {
	w := wrapped{time.AfterFunc(time.Hour, func() {})}
	w.Stop()
}

// stopNil stops a timer the box never set.
func (b *box) stopNil() { b.t.Stop() }

// stopZero stops a timer no function started, and stopHeld one a struct holds
// by value.
func (b *box) stopZero() { b.t = new(time.Timer); b.t.Stop() }
func (b *box) stopHeld() { var held struct{ t time.Timer }; held.t.Stop() }

func (b *box) resetZero() { b.t = &time.Timer{}; b.t.Reset(time.Hour) }

// rearmElsewhere has a helper of another package reset the timer after
// its first run.
func (b *box) rearmElsewhere() {
	t := time.AfterFunc(time.Nanosecond, func() {
		b.n++
		b.ran <- struct{}{}
	})
	<-b.ran
	lib.Rearm(t)
	<-b.ran
}

// rearmHeld gives the helper the timer inside a struct.
func (b *box) rearmHeld() {
	t := time.AfterFunc(time.Nanosecond, func() {
		b.n++
		b.ran <- struct{}{}
	})
	<-b.ran
	lib.RearmHeld(lib.Held{T: t})
	<-b.ran
}

// rearmByMethod has a method of another package's type reset the timer it
// holds.
func (b *box) rearmByMethod() {
	t := time.AfterFunc(time.Nanosecond, func() {
		b.n++
		b.ran <- struct{}{}
	})
	<-b.ran
	lib.Held{T: t}.Rearm()
	<-b.ran
}

// closeIdle closes the idle connections of a transport, which keeps
// timers of its own the package never set.
func (b *box) closeIdle() {
	tr := &http.Transport{}
	tr.CloseIdleConnections()
	b.stopped = true
}
