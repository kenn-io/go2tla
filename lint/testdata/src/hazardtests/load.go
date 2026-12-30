// Package hazardtests has a function made by sync.OnceFunc that only a test
// resets. The test's use is not reported.
package hazardtests

import "sync"

func work() {}

var loadOnce = sync.OnceFunc(work)

func run() { loadOnce() }
