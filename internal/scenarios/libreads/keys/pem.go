package keys

import (
	"crypto/tls"
	"encoding/pem"
)

// LoadPair passes the PEM on to a function that parses it into a key pair,
// whose buffers are new, as a client that pins a device certificate does.
func LoadPair(certPEM, keyPEM []byte) bool { return loadPair(certPEM, keyPEM) }

func loadPair(certPEM, keyPEM []byte) bool {
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	return err == nil && len(pair.Certificate) > 0
}

// Rest passes the PEM on to a function that keeps the rest pem.Decode
// gives back, which is a part of the PEM, and writes into it.
func Rest(data []byte) { rest(data) }

func rest(data []byte) {
	_, tail := pem.Decode(data)
	tail[0] = 0
}
