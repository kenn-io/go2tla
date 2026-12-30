// Package helper has a function that changes a row it is given.
package helper

import "example.com/dep"

func Note(v any) {
	if r, ok := v.(*dep.Row); ok {
		r.N++
	}
}
