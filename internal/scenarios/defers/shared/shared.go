// Package shared holds a mutex in a package variable, for a deferred call
// on one of another package.
package shared

import "sync"

var Mu sync.Mutex
