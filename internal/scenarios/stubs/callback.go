package stubs

import (
	"context"
	"runtime/trace"
)

func (b *box) regions() {
	trace.WithRegion(context.Background(), "set", func() { b.out = 5 })
	trace.WithRegion(context.Background(), "add", func() { b.out += 4 })
}
