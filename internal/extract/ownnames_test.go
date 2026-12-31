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
	"regexp"
	"syscall"
	"testing"
)

// The types the model makes values of print as Go prints them.
func TestLibraryTypesPrintAsGoPrintsThem(t *testing.T) {
	plain := errors.New("x")
	for of, value := range map[typeTag]any{
		errorTag: plain, wrapTag: fmt.Errorf("%w", plain), joinTag: errors.Join(plain),
		contextTag: context.Background(), errnoTag: syscall.EINVAL,
	} {
		if got := fmt.Sprintf("%T", value); got != of.printed {
			t.Errorf("Go prints %s, and the model %s", got, of.printed)
		}
	}
	values := map[string]error{
		"io.EOF": io.EOF, "io.ErrUnexpectedEOF": io.ErrUnexpectedEOF,
		"context.Canceled": context.Canceled, "context.DeadlineExceeded": context.DeadlineExceeded,
		"database/sql.ErrNoRows": sql.ErrNoRows, "io/fs.ErrNotExist": fs.ErrNotExist, "io/fs.ErrExist": fs.ErrExist,
		"io/fs.ErrPermission": fs.ErrPermission, "net.ErrClosed": net.ErrClosed,
		"net/http.ErrServerClosed": http.ErrServerClosed, "errors.ErrUnsupported": errors.ErrUnsupported,
	}
	for _, name := range sentinels {
		if got := fmt.Sprintf("%T", values[name]); got != sentinelTag(name).printed {
			t.Errorf("Go prints %s as %s, and the model as %s", name, got, sentinelTag(name).printed)
		}
	}
}

// A name has a readable part and a hash of its identity, and nothing else.
func TestAnOwnNameIsItsIdentity(t *testing.T) {
	name := ownName("uuid.UUID", "type", "uuid.UUID")
	if !regexp.MustCompile(`^uuid\.UUID~[0-9a-z]{8}$`).MatchString(name) {
		t.Errorf("the name is %s", name)
	}
	for _, other := range []string{
		ownName("uuid.UUID", "type", "github.com/google/uuid.UUID"), ownName("uuid.UUID", "made", "uuid.UUID"),
		ownName("uuid.UUID", "type", "uuid", "UUID"), ownName("uuid.UUID", "type", "uuid.UUID", ""),
	} {
		if other == name {
			t.Errorf("two identities have the name %s", name)
		}
	}
}
