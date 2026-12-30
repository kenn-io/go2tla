package hazardtests

import (
	"sync"
	"testing"
)

func TestReset(t *testing.T) {
	loadOnce = sync.OnceFunc(work)
	run()
}
