package outside

import (
	"context"
	"flag"
	"net"

	"go.kenn.io/go2tla/internal/scenarios/outside/lib"
)

// resolving holds what reading net.DefaultResolver gives.
type resolving struct {
	lookup func(context.Context, string) ([]net.IPAddr, error)
	failed bool
	done   bool
}

func newResolving() *resolving { return &resolving{} }

// keep keeps a method value of net.DefaultResolver as the default lookup,
// as a service does where it is given none.
func (r *resolving) keep() {
	if r.lookup == nil {
		r.lookup = net.DefaultResolver.LookupIPAddr
	}
	r.failed = r.lookup == nil
	r.done = true
}

// keepControl leaves the lookup unset.
func (r *resolving) keepControl() {
	r.failed = r.lookup == nil
	r.done = true
}

// resolve looks a name up through a method value of net.DefaultResolver,
// which a scenario check does not call through a value yet.
func (r *resolving) resolve() {
	lookup := net.DefaultResolver.LookupIPAddr
	_, err := lookup(context.Background(), "example.invalid")
	r.failed = err != nil
	r.done = true
}

// preferGo reads a field of net.DefaultResolver, which net declares as
// &Resolver{}: false.
func (r *resolving) preferGo() {
	r.failed = net.DefaultResolver.PreferGo
	r.done = true
}

// preferGoControl expects it true.
func (r *resolving) preferGoControl() {
	r.failed = !net.DefaultResolver.PreferGo
	r.done = true
}

// preferGoFlag gives the address of a field of net.DefaultResolver.
func preferGoFlag() *bool { return &net.DefaultResolver.PreferGo }

// preferGoAddress reads the field through the address a function gives,
// beside a read of the variable: both read false.
func (r *resolving) preferGoAddress() {
	p := preferGoFlag()
	r.failed = *p || *p != net.DefaultResolver.PreferGo
	r.done = true
}

// preferGoAddressControl expects it true.
func (r *resolving) preferGoAddressControl() {
	p := preferGoFlag()
	r.failed = !*p
	r.done = true
}

// commandLine reads flag.CommandLine, which flag declares with a call.
func (r *resolving) commandLine() {
	r.failed = flag.CommandLine.Parsed()
	r.done = true
}

// enabled reads lib.Configured, which lib declares as &Settings{} and sets
// while it initializes.
func (r *resolving) enabled() {
	r.failed = !lib.Configured.Enabled
	r.done = true
}
