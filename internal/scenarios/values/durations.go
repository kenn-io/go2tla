package values

import "time"

// wholeSeconds converts a duration's seconds to an integer, as a
// Retry-After header is written: Go drops the fraction, toward zero, so
// 1.9s is 1 and -1.5s is -1.
func (b *box) wholeSeconds() {
	retry := 1900 * time.Millisecond
	back := -1500 * time.Millisecond
	b.out = int(int64(retry.Seconds())) + int(back.Seconds())*-1 + 40
}

// wholeSecondsControl waits 2.1s, which is 2.
func (b *box) wholeSecondsControl() {
	retry := 2100 * time.Millisecond
	back := -1500 * time.Millisecond
	b.out = int(int64(retry.Seconds())) + int(back.Seconds())*-1 + 40
}

// timer holds a delay that a call can clear.
type timer struct{ delay time.Duration }

// clear sets the delay to zero.
func (t *timer) clear() int {
	t.delay = 0
	return 0
}

// secondsBeforeACall reads the seconds of the delay before a later call of
// the statement clears it: Go calls Seconds first, so it reads 1.5s.
func (b *box) secondsBeforeACall() {
	t := &timer{delay: 1500 * time.Millisecond}
	b.out = int(t.delay.Seconds()) + t.clear() + 41
}

// secondsBeforeACallControl calls clear first, so it reads 0.
func (b *box) secondsBeforeACallControl() {
	t := &timer{delay: 1500 * time.Millisecond}
	b.out = t.clear() + int(t.delay.Seconds()) + 41
}

func (b *box) retryAfter(ms int) time.Duration { return time.Duration(ms) * time.Millisecond }

// secondsOfACall reads the seconds of what a call gives.
func (b *box) secondsOfACall() { b.out = int(b.retryAfter(1900).Seconds()) + 41 }

// secondsOfACallControl asks for 2.1s.
func (b *box) secondsOfACallControl() { b.out = int(b.retryAfter(2100).Seconds()) + 41 }
