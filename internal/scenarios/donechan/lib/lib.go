// Package lib is another package of the module whose type watches
// something and says when it is over.
package lib

import "time"

// Watch says when what it watches is over. Here it is over at once.
type Watch struct{ done chan struct{} }

// New gives a watch that is over.
func New() *Watch {
	w := &Watch{done: make(chan struct{})}
	close(w.done)
	return w
}

// Done gives the channel that closes when what it watches is over.
func (w *Watch) Done() <-chan struct{} { return w.done }

// Journeys keeps a channel for each journey it knows. Here every journey
// is over at once.
type Journeys struct{ done map[int]chan struct{} }

// NewJourneys gives journeys that know 1 and 2.
func NewJourneys() *Journeys {
	j := &Journeys{done: map[int]chan struct{}{}}
	for _, id := range []int{1, 2} {
		c := make(chan struct{})
		close(c)
		j.done[id] = c
	}
	return j
}

// Done gives the channel of a journey, and whether it knows it.
func (j *Journeys) Done(id int) (<-chan struct{}, bool) {
	c, ok := j.done[id]
	return c, ok
}

// Exposed says when it is over through a channel it shows, which its
// maker may own.
type Exposed struct{ C chan struct{} }

// Done gives the channel it shows.
func (e *Exposed) Done() <-chan struct{} { return e.C }

// Timeouts closes a channel for each duration it is asked for.
type Timeouts struct{}

// Done gives the channel that closes after d.
func (Timeouts) Done(d time.Duration) <-chan struct{} {
	c := make(chan struct{})
	time.AfterFunc(d, func() { close(c) })
	return c
}

// Letters keeps a channel for each letter and rune of it.
type Letters struct{ done map[Key]chan struct{} }

// Key is a letter and a rune.
type Key = struct {
	Letter byte
	Rune   rune
}

// NewLetters gives letters that know a.
func NewLetters() *Letters {
	c := make(chan struct{})
	close(c)
	return &Letters{done: map[Key]chan struct{}{{'a', 'a'}: c}}
}

// Done gives the channel of a letter.
func (l *Letters) Done(k Key) <-chan struct{} { return l.done[k] }
