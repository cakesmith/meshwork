//go:build go1.24 && !go1.25

package https

import (
	"crypto/tls"
	"testing"
)

// Go 1.24 exposes no negotiated CurveID. The classical-only negative
// handshake in testMutualTLS checks the configured group restriction.
func checkGroup(*testing.T, *tls.ConnectionState) {}
