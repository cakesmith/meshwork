//go:build !go1.27

package signing

import (
	"crypto"
	"fmt"
)

func generateML() (crypto.Signer, error) {
	return nil, fmt.Errorf("ML-DSA requires Go 1.27+, rebuild or explicitly choose ed25519")
}
func verifyML(crypto.PublicKey, []byte, []byte) bool { return false }
