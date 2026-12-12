//go:build go1.25

package https

import (
	"crypto/tls"
	"slices"
	"testing"
)

func checkGroup(t *testing.T, s *tls.ConnectionState) {
	if !slices.Contains(hybridGroups(), s.CurveID) {
		t.Fatalf("unexpected group %v", s.CurveID)
	}
	t.Logf("negotiated %s with %s", s.CurveID, s.PeerCertificates[0].SignatureAlgorithm)
}
