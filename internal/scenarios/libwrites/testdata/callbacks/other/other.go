// Package other holds a Sink that writes what it is given, in a package
// of the module neither the helper nor the library names.
package other

import "example.com/dep"

// Writer writes the bytes it is put.
type Writer struct{}

// Put writes b.
func (Writer) Put(b []byte) { b[0] = 7 }

type hidden struct{}

// Put2 writes b.
func (hidden) Put2(b dep.Bytes) { b[0] = 7 }

// NewSink2 gives a Sink2 of a type the package keeps to itself.
func NewSink2() dep.Sink2 { return hidden{} }
