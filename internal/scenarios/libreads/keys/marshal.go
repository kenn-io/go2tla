package keys

import (
	"crypto/ecdsa"
	"crypto/x509"
)

// Marshal passes the key on to marshal, which gives it to x509 as an any,
// as an es256 helper does.
func Marshal(key *ecdsa.PublicKey) bool { return marshal(key) }

func marshal(key *ecdsa.PublicKey) bool {
	_, err := x509.MarshalPKIXPublicKey(key)
	return err == nil
}
