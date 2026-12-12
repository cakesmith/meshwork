package education

import (
	"strings"
	"testing"
)

func TestReview(t *testing.T) {
	l := newLesson(t)
	for _, file := range []string{"inline.mesh", "book.mesh"} {
		t.Log(file, "— what arrives before a decision?")
		args := []string{"script", "-trace", l.file(file), "page=  Chapter 1  "}
		preview := "preview = \"Chapter 1\"\n"
		got, log := l.run("no\n", "preview declined", args...)
		if got != preview || strings.Contains(log, "committed release") {
			t.Fatal("declining should expose only the preview", got, log)
		}
		got, _ = l.run("yes\n", "", args...)
		if got != preview+"final = \"Chapter 1\"\n" {
			t.Fatal(got)
		}
	}
	t.Log("Now let verify provide the approval automatically.")
	got, _ := l.run("", "", "script", l.file("automatic.mesh"), "page=  Chapter 1 ", "expected=Chapter 1")
	if got != "Chapter 1" {
		t.Fatal(got)
	}
}
