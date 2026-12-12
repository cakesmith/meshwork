package education

import (
	"strings"
	"testing"
)

func TestStream(t *testing.T) {
	l := newLesson(t)
	args := []string{"script", "-stream", l.file("reconcile.mesh")}
	pages := l.read("pages.ndjson")
	t.Log("Predict the mismatch. Look closely at the last character of the second scan.")
	got, _ := l.run(pages, "", args...)
	want := "{\"matches\":true}\n{\"matches\":false}\n{\"matches\":true}\n"
	if got != want {
		t.Fatalf("unexpected results %q", got)
	}
	// A missing field must not take its value from the following record.
	rows := strings.Split(pages, "\n")
	broken := rows[0] + "\n" + `{"scan":"Chapter 2"}` + "\n" + rows[2] + "\n"
	got, _ = l.run(broken, "record 2", args...)
	if got != "{\"matches\":true}\n" {
		t.Fatalf("records crossed a boundary: %q", got)
	}
}
