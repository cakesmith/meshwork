package education

import (
	"strings"
	"testing"
)

func TestWait(t *testing.T) {
	l := newLesson(t)
	args := []string{"script", "-trace", "-state", "job", l.file("reconcile.mesh")}
	t.Log("The scanner finishes. The reference has yet to arrive.")
	out, log := l.run("", "", append(args, "scan=  Chapter 1  ")...)
	if out != "" || !strings.Contains(log, "committed trim") || !strings.Contains(log, "waiting for reference") {
		t.Fatal(out, log)
	}
	t.Log(strings.TrimSpace(log))
	t.Log("A new process supplies the missing reference.")
	out, log = l.run("", "", append(args, "reference=Chapter 1")...)
	if out != "matches = true\n" || strings.Contains(log, "committed trim") || !strings.Contains(log, "committed equal") {
		t.Fatal(out, log)
	}
	t.Log(strings.TrimSpace(log))
	l.run("", "no waiting checkpoint", append(args, "reference=Chapter 1")...)
}
