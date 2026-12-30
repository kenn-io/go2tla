package callsany

import (
	"cmp"
	"strings"
	"unicode"
)

// words holds a name to check, and what the checks found.
type words struct {
	name  string
	found bool
	seen  int
	done  bool
}

func newWords() *words { return &words{name: "a\tb"} }

// alphanumeric is a predicate of the package that only compares its rune,
// with constants and with a constant set of runes.
func alphanumeric(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-._~", r)
}

// control asks unicode.
func control(r rune) bool { return unicode.IsControl(r) }

// hasControl gives ContainsFunc unicode.IsControl, as a check of a name
// a caller sends does.
func (w *words) hasControl() {
	w.found = strings.ContainsFunc(w.name, unicode.IsControl)
	w.done = true
}

// hasOther gives ContainsFunc a literal that calls a predicate of the
// package.
func (w *words) hasOther() {
	w.found = strings.ContainsFunc(w.name, func(r rune) bool { return !alphanumeric(r) })
	w.done = true
}

// firstControl gives IndexFunc a predicate of the package that asks
// unicode.
func (w *words) firstControl() {
	w.found = strings.IndexFunc(w.name, control) >= 0
	w.done = true
}

// lastOther gives LastIndexFunc a literal that compares its rune with
// constants.
func (w *words) lastOther() {
	w.found = strings.LastIndexFunc(w.name, func(r rune) bool { return r == '\t' || r == ' ' }) >= 0
	w.done = true
}

// countRunes gives ContainsFunc a literal that counts the runes in the box.
func (w *words) countRunes() {
	w.found = strings.ContainsFunc(w.name, func(r rune) bool {
		w.seen++
		return false
	})
}

// countVia gives ContainsFunc a predicate of the package that counts the
// runes in a variable of the package.
var counted int

func counting(r rune) bool {
	counted++
	return r == ' '
}

func (w *words) countVia() { w.found = strings.ContainsFunc(w.name, counting) }

// hasBelow compares each rune with a value the box holds, which may change.
func (w *words) hasBelow() {
	w.found = strings.ContainsFunc(w.name, func(r rune) bool { return int(r) < w.seen })
}

// hasListed asks whether each rune is in a string the box holds.
func (w *words) hasListed() {
	w.found = strings.ContainsFunc(w.name, func(r rune) bool { return strings.ContainsRune(w.name, r) })
}

// hasDivided divides by the rune, which stops the program at a zero rune.
func (w *words) hasDivided() {
	w.found = strings.ContainsFunc(w.name, func(r rune) bool { return 10/r == 1 })
}

// hasControlWrapped asks unicode.IsControl about each rune, through a
// literal of its own.
func (w *words) hasControlWrapped() {
	w.found = strings.ContainsFunc(w.name, func(r rune) bool { return unicode.IsControl(r) })
	w.done = true
}

// hasZero asks cmp.Compare, given its type argument, whether each rune is
// zero.
func (w *words) hasZero() {
	w.found = strings.ContainsFunc(w.name, func(r rune) bool { return cmp.Compare[rune](r, 0) == 0 })
	w.done = true
}
