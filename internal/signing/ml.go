//go:build go1.27

package signing

import (
	"crypto"
	"crypto/mldsa"
)

func generateML() (crypto.Signer, error) { return mldsa.GenerateKey(mldsa.MLDSA65()) }
func verifyML(key crypto.PublicKey, message, sig []byte) bool {
	k, ok := key.(*mldsa.PublicKey)
	return ok && mldsa.Verify(k, message, sig, nil) == nil
}
