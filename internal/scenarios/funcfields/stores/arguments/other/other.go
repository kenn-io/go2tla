// Package other holds a writer of another package of the module, which
// counts its writes in a variable of its package.
package other

// Written counts the writes every Sink took.
var Written int

// Sink counts what is written to it.
type Sink struct{}

func (Sink) Write(p []byte) (int, error) {
	Written++
	return len(p), nil
}

// Rendered counts the times a Fail was turned into text.
var Rendered int

// Fail is an error of another package of the module, which counts its
// renderings.
type Fail struct{}

func (Fail) Error() string {
	Rendered++
	return "failed"
}

// Failed gives a Fail as an error.
func Failed() error { return Fail{} }
