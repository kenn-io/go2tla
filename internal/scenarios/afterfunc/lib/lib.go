// Package lib is another package of the module that handles timers it is
// given.
package lib

import "time"

// Rearm resets the timer it is given.
func Rearm(t *time.Timer) { t.Reset(time.Nanosecond) }

// Held holds a timer.
type Held struct{ T *time.Timer }

// RearmHeld resets the timer the value holds.
func RearmHeld(h Held) { h.T.Reset(time.Nanosecond) }

// Rearm resets the timer the value holds.
func (h Held) Rearm() { h.T.Reset(time.Nanosecond) }
