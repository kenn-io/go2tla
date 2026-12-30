package keys

import "regexp"

var reasonPattern = regexp.MustCompile(`^[a-z]+$`)

// Define checks each reason it is given against a pattern the package
// holds and counts them, as diagnostics.Define does: it only ranges over
// the reasons and reads each. Neither function is inlined, as larger ones
// would not be, so the type checker's view of the package has no
// validReason.
//
//go:noinline
func Define(name string, reasons ...string) int {
	n := 0
	for _, reason := range reasons {
		if !validReason(reason) {
			return 0
		}
		n++
	}
	return n
}

//go:noinline
func validReason(s string) bool { return s != "" && reasonPattern.MatchString(s) }

// Redefine writes the first reason it is given.
func Redefine(name string, reasons ...string) {
	reasons[0] = name
}

// ReasonPattern is a pattern the package holds and exports.
var ReasonPattern = regexp.MustCompile(`^[a-z]+$`)

// Matches passes the bytes on to a function that matches them against the
// pattern the package holds, a method of regexp, which reads them.
func Matches(b []byte) bool { return matches(b) }

func matches(b []byte) bool { return ReasonPattern.Match(b) }
