// Package helper has the name of another package of the library, and a
// function of the same name there.
package helper

type noted struct{ times int }

// Note changes nothing an app can read.
func Note(v any) {
	if n, ok := v.(*noted); ok {
		n.times++
	}
}
