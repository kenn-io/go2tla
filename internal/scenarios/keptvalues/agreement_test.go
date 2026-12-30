package keptvalues

import (
	"database/sql/driver"
	"net/http"
	"testing"
	"time"

	"go.kenn.io/go2tla/internal/scenariotest"
)

type statusHTTP struct{ code int }

func (h *statusHTTP) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(h.code)
}

func TestKeptValuesAgreeWithGo(t *testing.T) {
	scenariotest.AsGo(t, fresh, map[string]func(*box){
		"TimeoutHandler keeps a handler that reads its status": func(b *box) {
			h := &statusHTTP{code: http.StatusNoContent}
			b.h = h
			_ = http.TimeoutHandler(b.h, time.Second, "")
			b.done = b.h == h && h.code == http.StatusNoContent
		},
		"building a logger does not run Handle": func(b *box) {
			before := handled
			b.logCounting()
			b.done = handled == before
		},
		"Value leaves the boxed argument intact": func(b *box) {
			var arg any = fixed{n: 7}
			_, _ = driver.DefaultParameterConverter.ConvertValue(arg)
			f, ok := arg.(fixed)
			b.done = ok && f.n == 7
		},
	}, func(b *box) string {
		if b.done {
			return `Box["done"]`
		}
		return `~Box["done"]`
	})
}
