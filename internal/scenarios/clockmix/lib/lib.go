// Package lib is another package, whose calls give a number or a text only
// through the methods of what they return.
package lib

import (
	"context"
	"errors"
	"time"
)

// Getter gives a number.
type Getter interface{ N() int64 }

type number int64

func (n number) N() int64 { return int64(n) }

// Holder has a Getter in a field.
type Holder struct{ G Getter }

// Hold gives one that holds n.
func Hold(n int64) Holder { return Holder{number(n)} }

// Deep has one a field further down.
type Deep struct{ In Holder }

// Bury gives one that holds n.
func Bury(n int64) *Deep { return &Deep{Holder{number(n)}} }

// Failure has an error in a field.
type Failure struct{ Err error }

// Fail gives one with the text.
func Fail(text string) Failure { return Failure{errors.New(text)} }

// Steps gives three durations made from d.
func Steps(d time.Duration) [3]time.Duration { return [3]time.Duration{d, 2 * d, time.Minute} }

// Leg is a pair of durations.
type Leg struct{ Out, Back time.Duration }

// Plan holds durations in an array, in structs in one, and in a map.
type Plan struct {
	Steps [3]time.Duration
	Legs  [2]Leg
	By    map[string]time.Duration
	Named map[string]Leg
}

// Draw gives a plan made from d.
func Draw(d time.Duration) Plan {
	return Plan{Steps(d), [2]Leg{{d, d}, {time.Second, d}}, Waits(d), map[string]Leg{"last": {d, time.Minute}}}
}

// Waits gives durations by name.
func Waits(d time.Duration) map[string]time.Duration {
	return map[string]time.Duration{"first": d, "last": time.Minute}
}

// Flag is a duration that may be on.
type Flag struct {
	Wait time.Duration
	On   bool
}

// Flags gives one that is on and one that is not.
func Flags(d time.Duration) [2]Flag { return [2]Flag{{d, true}, {d, false}} }

// At gives a number by a time, which the check does not hold.
func At(d time.Duration) map[time.Time]int { return map[time.Time]int{time.Unix(1000, 0).Add(d): 5} }

// Open gives a Getter that holds n, or an error.
func Open(n int64) (Getter, error) {
	if n < 0 {
		return nil, errors.New("1m30s")
	}
	return number(n), nil
}

// Save gives an error for an odd number.
func Save(n int64) error {
	if n%2 != 0 {
		return errors.New("1m30s")
	}
	return nil
}

// Number and Note are the keys of what a context of With holds.
type (
	Number struct{}
	Note   struct{}
)

// With gives a context that holds n and note.
func With(n int64, note string) context.Context {
	return context.WithValue(context.WithValue(context.Background(), Number{}, n), Note{}, note)
}

// Request has a context.
type Request struct{ Ctx context.Context }

// NewRequest gives one whose context holds n and note.
func NewRequest(n int64, note string) *Request { return &Request{With(n, note)} }

// Sealed shows nothing of what it holds.
type Sealed struct{ n int64 }

// Seal gives one that holds n.
func Seal(n int64) *Sealed { return &Sealed{n} }

// N gives the number it holds.
func (s *Sealed) N() int64 { return s.n }
