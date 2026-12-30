// Package feed is a package outside the one a check reads, with a generic
// type as an SDK's stream is, and another name for a type of a third
// package.
package feed

import "net/url"

// Stream gives values of one type.
type Stream[T any] struct{ next T }

// Recv gives the stream's next value.
func (s *Stream[T]) Recv() (T, error) { return s.next, nil }

// Address is url.URL, which a package that imports feed alone can name.
type Address = url.URL

// Identity returns its argument.
func Identity[T any](v T) T { return v }

// Number and Text are concrete versions of Identity.
func Number(v int) int     { return v }
func Text(v string) string { return v }

// Tag has the same signature for every type argument.
func Tag[T any]() int { return 0 }

// Apply calls its argument once.
func Apply(f func(int) int) int { return f(7) }

// NewStream constructs an integer stream.
func NewStream(n int) *Stream[int] { return &Stream[int]{next: n} }
