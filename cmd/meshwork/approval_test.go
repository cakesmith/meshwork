package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func checkApproval(t *testing.T, alg string) {
	root := t.TempDir()
	path := func(n string) string { return filepath.Join(root, n) }
	ctx := context.Background()
	invoke := func(args ...string) error { return runApproval(ctx, args, strings.NewReader("yes\n"), io.Discard) }
	if err := invoke("keygen", "-dir", path("alice"), "-algorithm", alg); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	call := func(job string, args ...string) error {
		out.Reset()
		return runScript(ctx, append(append([]string{"-state", path(job), "-approver", path("alice/public.pem")}, args...), educationRoot+"book.mesh"), strings.NewReader("yes\n"), &out, io.Discard)
	}
	for _, job := range []string{"a", "b"} {
		if err := runScript(ctx, []string{"-state", path(job), "-approver", path("alice/public.pem"), educationRoot + "book.mesh", "page=proposal"}, strings.NewReader(""), io.Discard, io.Discard); err != nil {
			t.Fatal(err)
		}
	}
	if err := invoke("sign", "-key", path("alice/private.pem"), "-request", path("a/request.json"), "-out", path("proof")); err != nil {
		t.Fatal(err)
	}
	if e := call("b", "-proof", path("proof")); e == nil {
		t.Fatal("cross-run replay")
	}
	if e := runScript(ctx, []string{"-state", path("a"), educationRoot + "book.mesh", "approval=raw"}, strings.NewReader(""), io.Discard, io.Discard); e == nil {
		t.Fatal("policy removed")
	}
	k, policy, e := approvalKey(path("alice/public.pem"))
	if e != nil {
		t.Fatal(e)
	}
	store, e := openWait(path("a"), "|"+policy)
	if e != nil {
		t.Fatal(e)
	}
	if _, e := verifyReview(store, k, path("proof"), time.Now().Add(25*time.Hour)); e == nil {
		t.Fatal("expired proof")
	}
	store.close()
	if e := os.WriteFile(path("bad"), []byte("{}"), 0600); e != nil {
		t.Fatal(e)
	}
	if e := call("a", "-proof", path("bad")); e == nil {
		t.Fatal("invalid proof")
	}
	if e := call("a", "-proof", path("proof")); e != nil || out.String() != "final = \"proposal\"\n" {
		t.Fatal(e, out.String())
	}
	if e := call("a", "-proof", path("proof")); e == nil {
		t.Fatal("duplicate proof accepted")
	}
}
func TestSignedReview(t *testing.T) { checkApproval(t, "ed25519") }
