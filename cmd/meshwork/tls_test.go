//go:build go1.24

package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"github.com/cakesmith/meshwork/plugins/command"
	"io"
	"net"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cakesmith/meshwork/plugins/https"
	"github.com/cakesmith/meshwork/plugins/remote"
)

func tlsDirs(t *testing.T) (string, string) {
	d := t.TempDir()
	ca, a, w := filepath.Join(d, "root"), filepath.Join(d, "a"), filepath.Join(d, "w")
	if err := https.InitCA(ca, "ed25519"); err != nil {
		t.Fatal(err)
	}
	for role, path := range map[string]string{https.Authority: a, https.Worker: w} {
		if err := https.Issue(ca, path, role, "127.0.0.1", "ed25519", false); err != nil {
			t.Fatal(err)
		}
	}
	return a, w
}
func TestTLSBothDirections(t *testing.T) {
	a, w := tlsDirs(t)
	t.Setenv(scriptWorkerTokenEnv, "test-secret")
	p, e := https.Open(w, https.Worker)
	if e != nil {
		t.Fatal(e)
	}
	for _, bad := range []bool{false, true} {
		ln, e := net.Listen("tcp", "127.0.0.1:0")
		if e != nil {
			t.Fatal(e)
		}
		addr := ln.Addr().String()
		ln.Close()
		origin := "https://" + addr
		if bad {
			origin = "https://wrong.invalid"
		}
		handler, e := remote.SecureExecutorHandler(scriptImplementations(), "test-secret", p, origin)
		if e != nil {
			t.Fatal(e)
		}
		srv := httptest.NewUnstartedServer(handler)
		// StartTLS would install the test server's static certificate.
		srv.Listener = tls.NewListener(srv.Listener, p.Server.Clone())
		srv.Start()
		srv.URL = "https://" + srv.Listener.Addr().String()
		var out bytes.Buffer
		e = runScript(context.Background(), []string{"-tls", a, "-remote", "trim", "-endpoint", srv.URL, "-authority-listen", addr, educationRoot + "clean.mesh", "text= abc "}, strings.NewReader(""), &out, io.Discard)
		srv.Close()
		if bad {
			if e == nil || !strings.Contains(e.Error(), "unexpected input origin") || out.Len() != 0 {
				t.Fatal(e, out.String())
			}
		} else if e != nil || out.String() != "abc" {
			t.Fatal(e, out.String())
		}
	}
}

func TestNamedWorkerCommand(t *testing.T) {
	bin, e := exec.LookPath("tr")
	if e != nil {
		t.Skip(e)
	}
	data, _ := json.Marshal([]map[string]any{{"name": "uppercase", "argv": []string{bin, "a-z", "A-Z"}, "timeout": "3s"}})
	path := filepath.Join(t.TempDir(), "exports.json")
	if e = os.WriteFile(path, data, 0600); e != nil {
		t.Fatal(e)
	}
	if e = runScriptWorker(context.Background(), []string{"-exports", path}); e == nil || !strings.Contains(e.Error(), "require -tls") {
		t.Fatal(e)
	}
	a, w := tlsDirs(t)
	t.Setenv(scriptWorkerTokenEnv, "test-secret")
	p, e := https.Open(w, https.Worker)
	if e != nil {
		t.Fatal(e)
	}
	ln, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	addr := ln.Addr().String()
	ln.Close()
	exports, e := command.Load(path)
	if e != nil {
		t.Fatal(e)
	}
	handler, e := remote.SecureExecutorHandler(exports, "test-secret", p, "https://"+addr)
	if e != nil {
		t.Fatal(e)
	}
	srv := httptest.NewUnstartedServer(handler)
	srv.Listener = tls.NewListener(srv.Listener, p.Server.Clone())
	srv.Start()
	defer srv.Close()
	var out bytes.Buffer
	e = runScript(context.Background(), []string{"-tls", a, "-remote", "uppercase", "-endpoint", "https://" + srv.Listener.Addr().String(), "-authority-listen", addr, educationRoot + "uppercase.mesh", "text=hello"}, strings.NewReader(""), &out, io.Discard)
	if e != nil || out.String() != "HELLO" {
		t.Fatal(e, out.String())
	}
}
