// Package hooklib holds a function variable another package calls, which
// a scenario stubs.
package hooklib

// Hook is a seam: a function variable a test replaces.
var Hook = func() int { return 0 }
