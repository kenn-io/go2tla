package keys

import (
	"encoding/base64"

	"go.kenn.io/go2tla/internal/scenarios/libreads/keys/held"
)

// Encode gives the bytes to a method of a variable of encoding/base64,
// which reads them.
func Encode(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// ScanInto gives the counter to Scan of a row a package of the module
// holds, which writes it.
func ScanInto(c *Counter) { _ = held.Row.Scan(&c.N) }
