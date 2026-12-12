// Package signing provides versioned signing keys for Meshwork tools.
package signing

import (
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
)

func Generate(algorithm string) (crypto.Signer, error) {
	switch algorithm {
	case "ed25519":
		_, key, err := ed25519.GenerateKey(rand.Reader)
		return key, err
	case "ml-dsa-65":
		return generateML()
	default:
		return nil, fmt.Errorf("unknown algorithm %q", algorithm)
	}
}
func Verify(key crypto.PublicKey, message, sig []byte) bool {
	if k, ok := key.(ed25519.PublicKey); ok {
		return ed25519.Verify(k, message, sig)
	}
	return verifyML(key, message, sig)
}
