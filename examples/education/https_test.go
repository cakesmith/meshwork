package education

import (
	"bytes"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"go/build"
	"net"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cakesmith/meshwork/plugins/https"
)

type pair struct {
	lesson
	worker, authority string
	client            *tls.Config
	initialSerial     string
}

func (l lesson) cert(args ...string) {
	if !slices.Contains(build.Default.ReleaseTags, "go1.27") {
		args = append(args, "-algorithm", "ed25519")
	}
	l.run("", "", append([]string{"cert"}, args...)...)
}

func (l lesson) startWorker(exports ...string) pair {
	if !slices.Contains(build.Default.ReleaseTags, "go1.24") {
		l.t.Skip("hybrid exchange requires Go 1.24+")
	}
	l.cert("init", "-dir", "ca")
	for _, role := range []string{"worker", "authority"} {
		l.cert("issue", "-ca", "ca", "-dir", role, "-role", role)
	}
	profile, err := https.Open(filepath.Join(l.dir, "authority"), https.Authority)
	if err != nil {
		l.t.Fatal(err)
	}
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		l.t.Fatal(err)
	}
	l.t.Setenv("MESHWORK_SCRIPT_WORKER_TOKEN", hex.EncodeToString(secret[:]))

	// Choose distinct loopback ports before handing them to the two CLIs.
	listen := func() net.Listener {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			l.t.Fatal(err)
		}
		return ln
	}
	w := listen()
	defer w.Close()
	a := listen()
	p := pair{lesson: l, worker: w.Addr().String(), authority: a.Addr().String(), client: profile.Client}
	a.Close()
	w.Close()
	args := []string{"script-worker", "-listen", p.worker, "-authority-origin", "https://" + p.authority, "-tls", "worker"}
	cmd := exec.Command(l.cli, append(args, exports...)...)
	cmd.Dir = l.dir
	var log bytes.Buffer
	cmd.Stderr = &log
	if err := cmd.Start(); err != nil {
		l.t.Fatal(err)
	}
	l.t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		if l.t.Failed() {
			l.t.Log(log.String())
		}
	})
	p.initialSerial = p.serial()
	return p
}

// Check the certificate served over the wire, not the PEM on disk.
func (p pair) serial() string {
	deadline := time.Now().Add(5 * time.Second)
	for {
		c, err := tls.DialWithDialer(&net.Dialer{Timeout: time.Second}, "tcp", p.worker, p.client.Clone())
		if err == nil {
			defer c.Close()
			return c.ConnectionState().PeerCertificates[0].SerialNumber.String()
		}
		if time.Now().After(deadline) {
			p.t.Fatal(err)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func (p pair) call(identity, op, file, input, rejection string) string {
	p.t.Helper()
	out, log := p.run("", rejection, "script", "-tls", identity, "-endpoint", "https://"+p.worker,
		"-authority-listen", p.authority, "-remote", op, "-trace", p.file(file), "text="+input)
	if rejection == "" && !strings.Contains(log, "committed "+op+" [http-json]") {
		p.t.Fatal(log)
	}
	return out
}

func TestRenew(t *testing.T) {
	p := newLesson(t).startWorker("-operation", "trim")
	check := func() {
		if got := p.call("authority", "trim", "clean.mesh", "  Chapter 1  ", ""); got != "Chapter 1" {
			t.Fatalf("got %q", got)
		}
	}
	p.call("worker", "trim", "clean.mesh", "test", "expected authority certificate")
	check()
	p.run("", "", "cert", "inspect", "-dir", "worker")
	p.cert("renew", "-ca", "ca", "-dir", "worker")
	if p.serial() == p.initialSerial {
		t.Fatal("worker still serves the original certificate")
	}
	t.Log("The same worker served a new certificate on the next connection.")
	p.run("", "", "cert", "inspect", "-dir", "worker")
	check()
}
