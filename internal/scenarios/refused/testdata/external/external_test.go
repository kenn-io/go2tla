// Package external_test is a scenario written in an external test package,
// which cannot reach the unexported fields its callers use.
package external_test

type thing struct{ n int }

func setup() *thing { return &thing{} }

func caller(t *thing) { t.n = 1 }
