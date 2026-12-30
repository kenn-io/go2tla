// Package lib makes the object whose method a package variable of the
// globals fixture holds.
package lib

// Prober has exported fields, so it is no library object the model holds
// as an identity.
type Prober struct {
	Timeout int
	hook    func() string
}

// NewProber makes a Prober.
func NewProber() *Prober { return &Prober{} }

// NewProberFor makes a Prober for a name.
func NewProberFor(name string) *Prober { return &Prober{Timeout: len(name)} }

// Running names what runs a component, or gives "".
func (p *Prober) Running(component string) string {
	if p.hook != nil {
		return p.hook()
	}
	return ""
}

// Runner is what a Prober is, as a package may hold it.
type Runner interface{ Running(component string) string }

// Factory makes Probers from what it holds.
type Factory struct{ P *Prober }

// Make gives the Prober the factory holds.
func (f *Factory) Make() *Prober { return f.P }
