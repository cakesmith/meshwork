// Package https provisions and loads mutual TLS identities for Meshwork.
package https

import (
	"crypto"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/cakesmith/meshwork/internal/signing"
)

const (
	Authority = "authority"
	Worker    = "worker"
)

func template(name string, days int) (*x509.Certificate, error) {
	serial, e := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if e != nil {
		return nil, e
	}
	now := time.Now()
	return &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: name}, NotBefore: now.Add(-5 * time.Minute), NotAfter: now.AddDate(0, 0, days), BasicConstraintsValid: true}, nil
}
func bundle(cert []byte, key crypto.Signer) ([]byte, error) {
	der, e := x509.MarshalPKCS8PrivateKey(key)
	if e != nil {
		return nil, e
	}
	return append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})...), nil
}

// InitCA creates an offline signing directory. Never copy it to a worker.
func InitCA(dir, algorithm string) error {
	k, e := signing.Generate(algorithm)
	if e != nil {
		return e
	}
	ca, e := template("Meshwork private CA", 365)
	if e != nil {
		return e
	}
	ca.IsCA = true
	ca.MaxPathLenZero = true
	ca.KeyUsage = x509.KeyUsageCertSign
	der, e := x509.CreateCertificate(rand.Reader, ca, ca, k.Public(), k)
	if e != nil {
		return e
	}
	b, e := bundle(der, k)
	if e != nil {
		return e
	}
	if e = os.Mkdir(dir, 0700); e != nil {
		return e
	}
	return os.WriteFile(filepath.Join(dir, "signer.pem"), b, 0600)
}
func readPair(path string) (tls.Certificate, *x509.Certificate, error) {
	b, e := os.ReadFile(path)
	if e != nil {
		return tls.Certificate{}, nil, e
	}
	pair, e := tls.X509KeyPair(b, b)
	if e != nil {
		return tls.Certificate{}, nil, e
	}
	leaf, e := x509.ParseCertificate(pair.Certificate[0])
	return pair, leaf, e
}
func roleURI(role string) string { return "urn:meshwork:" + role }
func hasRole(c *x509.Certificate, role string) bool {
	return len(c.URIs) == 1 && c.URIs[0].String() == roleURI(role)
}

// Issue creates a new identity or atomically renews a leaf with a fresh key.
// Renewal retains the original role, SANs and trust root.
func Issue(caDir, dir, role, hosts, algorithm string, renew bool) error {
	signer, ca, e := readPair(filepath.Join(caDir, "signer.pem"))
	if e != nil {
		return e
	}
	if !ca.IsCA || time.Now().Before(ca.NotBefore) || time.Until(ca.NotAfter) < time.Hour {
		return fmt.Errorf("invalid or expiring signing CA")
	}
	cert, e := template("Meshwork", 30)
	if e != nil {
		return e
	}
	if cert.NotAfter.After(ca.NotAfter) {
		cert.NotAfter = ca.NotAfter
	}
	cert.KeyUsage = x509.KeyUsageDigitalSignature
	cert.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth}
	identity := filepath.Join(dir, "identity.pem")
	if renew {
		_, old, e := readPair(identity)
		if e != nil {
			return e
		}
		if e = old.CheckSignatureFrom(ca); e != nil {
			return e
		}
		for _, candidate := range []string{Worker, Authority} {
			if hasRole(old, candidate) {
				role = candidate
			}
		}
		if !hasRole(old, role) {
			return fmt.Errorf("missing role")
		}
		cert.DNSNames = old.DNSNames
		cert.IPAddresses = old.IPAddresses
	} else {
		for _, name := range strings.Split(hosts, ",") {
			name = strings.TrimSpace(name)
			if ip := net.ParseIP(name); ip != nil {
				cert.IPAddresses = append(cert.IPAddresses, ip)
			} else {
				if name == "" || strings.ContainsAny(name, " /*:") {
					return fmt.Errorf("expected explicit DNS or IP name")
				}
				cert.DNSNames = append(cert.DNSNames, name)
			}
		}
	}
	if role != Worker && role != Authority {
		return fmt.Errorf("role must be worker or authority")
	}
	uri, _ := url.Parse(roleURI(role))
	cert.URIs = []*url.URL{uri}
	key, e := signing.Generate(algorithm)
	if e != nil {
		return e
	}
	der, e := x509.CreateCertificate(rand.Reader, cert, ca, key.Public(), signer.PrivateKey)
	if e != nil {
		return e
	}
	data, e := bundle(der, key)
	if e != nil {
		return e
	}
	if !renew {
		if e = os.Mkdir(dir, 0700); e != nil {
			return e
		}
		if e = os.WriteFile(filepath.Join(dir, "ca.pem"), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ca.Raw}), 0600); e != nil {
			return e
		}
	}
	f, e := os.CreateTemp(dir, ".identity-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	_, e = f.Write(data)
	if e == nil {
		e = f.Sync()
	}
	closeErr := f.Close()
	if e != nil {
		return e
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), identity)
}

// Inspect reports only public certificate details.
func Inspect(dir string) (string, error) {
	_, c, e := readPair(filepath.Join(dir, "identity.pem"))
	if e != nil {
		return "", e
	}
	return fmt.Sprintf("role=%v dns=%v ip=%v key=%s signature=%s serial=%s expires=%s", c.URIs, c.DNSNames, c.IPAddresses, c.PublicKeyAlgorithm, c.SignatureAlgorithm, c.SerialNumber, c.NotAfter.UTC().Format(time.RFC3339)), nil
}
