// Package dot calls AfterFunc with time imported with a dot.
package dot

import . "time"

type box struct {
	n   int
	ran chan struct{}
}

func fresh() *box { return &box{ran: make(chan struct{})} }

// resetAfterFire waits until the function ran, resets the timer, and waits
// until it ran again.
func (b *box) resetAfterFire() {
	t := AfterFunc(Nanosecond, func() {
		b.n++
		b.ran <- struct{}{}
	})
	<-b.ran
	t.Reset(Nanosecond)
	<-b.ran
}
