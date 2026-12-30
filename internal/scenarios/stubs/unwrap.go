package stubs

import "errors"

type marked struct{ cause error }

func (e marked) Error() string { return e.cause.Error() }
func (e marked) Unwrap() error { return e.cause }

func (b *box) isWrapped() {
	target := errors.New("lost")
	other := errors.New("lost")
	b.ok = errors.Is(marked{marked{target}}, target) && !errors.Is(marked{target}, other)
}

type alwaysMatch struct{ cause error }

func (e alwaysMatch) Error() string { return e.cause.Error() }
func (e alwaysMatch) Unwrap() error { return e.cause }
func (e alwaysMatch) Is(error) bool { return true }

func (b *box) customIs() {
	b.ok = errors.Is(alwaysMatch{}, errors.New("different"))
}
