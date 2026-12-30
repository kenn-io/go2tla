package keys

import (
	"fmt"
	"strings"

	"go.kenn.io/go2tla/internal/scenarios/libreads/keys/held"
)

// Job holds a func that may change what it closes over.
type Job struct{ Match func(rune) bool }

// Find passes the job's func to strings.IndexFunc, which runs it.
func Find(j *Job) int { return find(j) }

func find(j *Job) int { return strings.IndexFunc("x", j.Match) }

// Push writes the bytes to a writer held in an interface, whose Write the
// check cannot tell.
func Push(b []byte) { push(b) }

func push(b []byte) { _, _ = held.Sink.Write(b) }

// Runner writes into the bytes it holds.
type Runner struct{ Dst []byte }

func (r *Runner) Run(src []byte) { r.Dst[0] = src[0] }

// Wrap makes a runner that holds the bytes and runs it on them.
func Wrap(b []byte) { (&Runner{Dst: b}).Run(b) }

// CopyValues copies src into dst.
func CopyValues[S ~[]byte](dst, src S) { copy(dst, src) }

// Dup copies the bytes into a slice of its own through a generic function.
func Dup(b []byte) int {
	d := make([]byte, len(b))
	CopyValues(d, b)
	return len(d)
}

// Ignore does not name the counter it is given.
func Ignore(*Counter) {}

// Ignored passes the counter on to Ignore.
func Ignored(c *Counter) { Ignore(c) }

// Wrapped brings Write along from the meter it embeds.
type Wrapped = struct{ *Meter }

// PrintWrapped passes a struct that embeds the meter to fmt.Fprint, which
// calls its Write.
func PrintWrapped(w *Wrapped) { printWrapped(w) }

func printWrapped(w *Wrapped) { fmt.Fprint(w, "x") }
