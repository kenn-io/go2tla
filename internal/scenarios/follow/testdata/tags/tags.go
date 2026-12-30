// Package tags declares a struct that keeps its scalars private. Its
// functions reach helpers of two other packages.
package tags

import (
	"errors"

	"go.kenn.io/go2tla/internal/scenarios/boundary/testdata/library"
	client "go.kenn.io/go2tla/internal/scenarios/boundary/testdata/right"
)

type Tag struct {
	text string
	size int
}

func New(text string) Tag {
	return Tag{library.Pick(text, "none", text != ""), library.Pick(len(text), -1, text != "")}
}

func (t Tag) Size() int    { return t.size }
func (t Tag) Text() string { return t.text }
func (t Tag) Longer(than Tag) Tag {
	return library.Pick(t, than, t.size > than.size)
}

// Longest runs a method of the struct it makes.
func Longest(a, b string) Tag { return New(a).Longer(New(b)) }

// Keep returns its own type parameter.
func Keep[T any](v T) T { return v }

func Forwarded(size int) Tag { return Tag{size: library.Relay(size)} }

// Remote is the only reference to the second package named client.
func Remote() Tag { return Tag{size: client.Read()} }

// Deep refuses in the helper and Shallow in its own body.
func Deep(text string) Tag { return Tag{size: library.Last(len(text))} }
func Shallow(text string) Tag {
	sizes := map[string]int{text: len(text)}
	return Tag{size: sizes[text]}
}

// Parse has a result the check does not follow, so it stays sampled.
func Parse(text string) (Tag, error) {
	if text == "" {
		return Tag{}, errors.New("empty")
	}
	return New(text), nil
}

var limit = 3

func Limit() Tag { return Tag{size: limit} }

func Quotient(a, b int) Tag { return Tag{size: a / b} }

// Count is generic, and each instance is a struct of its own.
type Count[N int | int64] struct{ n N }

func NewCount[N int | int64](n N) Count[N] { return Count[N]{n} }
func (c Count[N]) Plus(n N) Count[N]       { return Count[N]{n: c.n + n} }
func (c Count[N]) Value() N                { return c.n }
func (c Count[N]) Twice() N                { return c.Value() + c.Value() }
