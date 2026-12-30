package sealed

import (
	"bytes"
	"fmt"
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func (b *box) destination() *box {
	b.n = b.n*10 + 1
	return b
}

func (b *box) payload() string {
	b.n = b.n*10 + 2
	return "data"
}

func TestBufferAddressesAgreeWithGo(t *testing.T) {
	scenariotest.AsGo(t, fresh, map[string]func(*box){
		"the buffer address is evaluated before the payload": func(b *box) {
			_ = frame(&b.destination().buf, b.payload())
		},
		"a local buffer stays addressable through a writer": func(b *box) {
			var buf bytes.Buffer
			dst := &buf
			_ = frame(dst, b.payload())
			if dst != nil {
				_ = frame(dst, b.payload())
			}
		},
	}, func(b *box) string {
		return fmt.Sprintf(`Box["n"] = %d`, b.n)
	})
}
