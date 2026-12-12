//go:build go1.24

package https

import (
	"crypto/tls"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func testMutualTLS(t *testing.T, alg string) {
	dir := t.TempDir()
	ca, worker, authority := filepath.Join(dir, "ca"), filepath.Join(dir, "worker"), filepath.Join(dir, "authority")
	if e := InitCA(ca, alg); e != nil {
		t.Fatal(e)
	}
	for role, d := range map[string]string{Worker: worker, Authority: authority} {
		if e := Issue(ca, d, role, "127.0.0.1", alg, false); e != nil {
			t.Fatal(e)
		}
	}
	if _, e := Open(worker, Authority); e == nil {
		t.Fatal("wrong role")
	}
	w, e := Open(worker, Worker)
	if e != nil {
		t.Fatal(e)
	}
	a, e := Open(authority, Authority)
	if e != nil {
		t.Fatal(e)
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) { io.WriteString(out, "ok") }))
	// StartTLS would install the test server's static certificate.
	srv.Listener = tls.NewListener(srv.Listener, w.Server.Clone())
	srv.Start()
	srv.URL = "https://" + srv.Listener.Addr().String()
	defer srv.Close()
	call := func(cfg *tls.Config, ok bool) string {
		cl := &http.Client{Transport: &http.Transport{TLSClientConfig: cfg, DisableKeepAlives: true}}
		res, e := cl.Get(srv.URL)
		if e != nil {
			if ok {
				t.Fatal(e)
			}
			return ""
		}
		defer res.Body.Close()
		if !ok {
			t.Fatal("unauthorized TLS connection")
		}
		if res.TLS.Version != tls.VersionTLS13 {
			t.Fatal(res.TLS.Version)
		}
		checkGroup(t, res.TLS)
		return res.TLS.PeerCertificates[0].SerialNumber.String()
	}
	before := call(a.Client, true)
	if e := Issue(ca, worker, "", "", alg, true); e != nil {
		t.Fatal(e)
	}
	if after := call(a.Client, true); before == after {
		t.Fatal("leaf did not rotate")
	}
	info, e := Inspect(worker)
	if e != nil || !strings.Contains(info, "expires=") || strings.Contains(info, "PRIVATE") {
		t.Fatal(info, e)
	}
	classical := a.Client.Clone()
	classical.CurvePreferences = []tls.CurveID{tls.X25519}
	call(classical, false)
	noCert := a.Client.Clone()
	noCert.GetClientCertificate = nil
	call(noCert, false)
	badName := a.Client.Clone()
	badName.ServerName = "elsewhere.invalid"
	call(badName, false)
	wrongRole := a.Client.Clone()
	wrongRole.GetClientCertificate = w.Client.GetClientCertificate
	call(wrongRole, false)
}
func TestClassicalLeaf(t *testing.T) { testMutualTLS(t, "ed25519") }
