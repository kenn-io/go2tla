//go:build linux

package sentinels

import (
	"errors"
	"fmt"
	"syscall"
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func TestErrnosAgreeWithGo(t *testing.T) {
	scenariotest.AsGo(t, fresh, map[string]func(*box){
		"zero errno in an error is non-nil": func(b *box) {
			b.err = syscall.Errno(0)
			b.ok = b.err != nil && errors.Is(b.err, syscall.Errno(0))
		},
		"an errno alias matches through a wrapper": func(b *box) {
			b.err = fmt.Errorf("open: %w", syscall.EWOULDBLOCK)
			b.ok = errors.Is(b.err, syscall.EAGAIN) && !errors.Is(b.err, syscall.EINTR)
		},
	}, func(b *box) string {
		return `Box["ok"] = ` + scenariotest.Bool(b.ok)
	})
}
