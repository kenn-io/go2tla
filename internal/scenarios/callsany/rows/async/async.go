// Package async runs what it is given on a goroutine, behind an interface
// package rows declares.
package async

// Runner starts a goroutine with what it is given.
type Runner struct{}

// Run starts a goroutine with onRow.
func (Runner) Run(onRow func(name string)) { go onRow("x") }
