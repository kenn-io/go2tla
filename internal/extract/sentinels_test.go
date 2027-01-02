package extract

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"testing"
)

// Each error of the library that the model knows by name has the type and the
// text it has in Go.
func TestSentinelsAreAsInGo(t *testing.T) {
	values := map[string]error{
		"io.EOF": io.EOF, "io.ErrUnexpectedEOF": io.ErrUnexpectedEOF, "context.Canceled": context.Canceled,
		"context.DeadlineExceeded": context.DeadlineExceeded, "database/sql.ErrNoRows": sql.ErrNoRows,
		"io/fs.ErrNotExist": fs.ErrNotExist, "io/fs.ErrExist": fs.ErrExist, "io/fs.ErrPermission": fs.ErrPermission,
		"net.ErrClosed": net.ErrClosed, "net/http.ErrServerClosed": http.ErrServerClosed, "errors.ErrUnsupported": errors.ErrUnsupported,
	}
	for _, name := range sentinels {
		value := values[name]
		if value == nil {
			t.Errorf("add %s to this test", name)
			continue
		}
		made := sentinel(name)
		if got := fmt.Sprintf("%T", value); got != made.kind {
			t.Errorf("%s is a %s, and the model says %q", name, got, made.kind)
		}
		if text, ok := sentinelTexts[name]; ok && text != value.Error() {
			t.Errorf("%s says %q, and the model %q", name, value.Error(), text)
		}
	}
}
