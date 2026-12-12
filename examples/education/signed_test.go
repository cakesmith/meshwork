package education

import (
	"go/build"
	"slices"
	"testing"
)

// The key lives only in the exercise directory. The signer and caller are
// separate processes here. A real deployment would also separate custody.
func TestSignedReview(t *testing.T) {
	l := newLesson(t)
	keygen := []string{"approval", "keygen", "-dir", "editor"}
	if !slices.Contains(build.Default.ReleaseTags, "go1.27") {
		t.Log("Using the explicit Ed25519 compatibility option.")
		keygen = append(keygen, "-algorithm", "ed25519")
	}
	l.run("", "", keygen...)
	book := l.file("book.mesh")
	for _, job := range []string{"first", "second"} {
		got, _ := l.run("", "", "script", "-state", job, "-approver", "editor/public.pem", book, "page=Chapter 1")
		if got != "preview = \"Chapter 1\"\n" {
			t.Fatal(got)
		}
	}
	t.Log("Sign only the first request, then try its proof on the second.")
	l.run("yes\n", "", "approval", "sign", "-key", "editor/private.pem", "-request", "first/request.json", "-out", "proof.json")
	resume := func(job, fail string) string {
		got, _ := l.run("", fail, "script", "-state", job, "-approver", "editor/public.pem", "-proof", "proof.json", book)
		return got
	}
	if got := resume("second", "invalid or expired signed approval"); got != "" {
		t.Fatal(got)
	}
	if got := resume("first", ""); got != "final = \"Chapter 1\"\n" {
		t.Fatal(got)
	}
}
