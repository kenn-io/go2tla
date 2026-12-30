// Package lib gives the functions the slices of the funcslices fixture hold.
package lib

// Prober counts the components it was asked about. Code outside the package
// cannot look into one.
type Prober struct{ asked int }

// Asked gives the count.
func (p *Prober) Asked() int { return p.asked }

// NewProber makes a Prober, and NoProber gives none.
func NewProber() *Prober { return &Prober{} }
func NoProber() *Prober  { return nil }

// Running counts the question and names what runs the component.
func (p *Prober) Running(component string) string {
	p.asked++
	return component
}

// Count gives a function that does nothing with a number.
func Count() func(int) { return func(int) {} }

// Release gives a function that changes the error it is given.
func Release() func(error) {
	return func(err error) {
		if b, ok := err.(interface{ Bump() }); ok {
			b.Bump()
		}
	}
}
