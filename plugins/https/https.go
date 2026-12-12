package https

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"os"
	"path/filepath"
)

// Profile contains independent server and client configurations. Each
// handshake reloads the leaf key pair. Restart to change trust anchors.
type Profile struct{ Server, Client *tls.Config }

// Open requires mutual authentication, standard hostname validation and
// a peer role distinct from the local role on both protocol directions.
func Open(dir, role string) (*Profile, error) {
	if role != Worker && role != Authority {
		return nil, fmt.Errorf("invalid local TLS role")
	}
	groups := hybridGroups()
	if len(groups) == 0 {
		return nil, fmt.Errorf("hybrid TLS requires Go 1.24 or later")
	}
	data, e := os.ReadFile(filepath.Join(dir, "ca.pem"))
	if e != nil {
		return nil, e
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(data) {
		return nil, fmt.Errorf("invalid TLS trust bundle")
	}
	load := func() (*tls.Certificate, error) {
		pair, leaf, err := readPair(filepath.Join(dir, "identity.pem"))
		if err != nil {
			return nil, err
		}
		if !hasRole(leaf, role) || leaf.IsCA {
			return nil, fmt.Errorf("expected %s certificate", role)
		}
		pool := x509.NewCertPool()
		for _, der := range pair.Certificate[1:] {
			c, e := x509.ParseCertificate(der)
			if e != nil {
				return nil, e
			}
			pool.AddCert(c)
		}
		for _, usage := range []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth, x509.ExtKeyUsageServerAuth} {
			if _, err = leaf.Verify(x509.VerifyOptions{Roots: roots, Intermediates: pool, KeyUsages: []x509.ExtKeyUsage{usage}}); err != nil {
				return nil, err
			}
		}
		return &pair, nil
	}
	if _, err := load(); err != nil {
		return nil, err
	}
	peer := Authority
	if role == Authority {
		peer = Worker
	}
	base := &tls.Config{MinVersion: tls.VersionTLS13, CurvePreferences: groups, SessionTicketsDisabled: true, VerifyConnection: func(cs tls.ConnectionState) error {
		if len(cs.VerifiedChains) == 0 || !hasRole(cs.VerifiedChains[0][0], peer) {
			return fmt.Errorf("expected authenticated %s peer", peer)
		}
		return nil
	}}
	server, client := base.Clone(), base.Clone()
	server.ClientAuth = tls.RequireAndVerifyClientCert
	server.ClientCAs = roots
	server.GetCertificate = func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return load() }
	client.RootCAs = roots
	client.GetClientCertificate = func(*tls.CertificateRequestInfo) (*tls.Certificate, error) { return load() }
	return &Profile{Server: server, Client: client}, nil
}
