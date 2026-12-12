package education

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompensate(t *testing.T) {
	l := newLesson(t)
	l.build("staging", "./staging")
	staged := filepath.Join(l.dir, "staged.txt")
	args := []string{"script", "-state", "job", "-compensate", l.file("undo.json"), l.file("stage.mesh")}
	_, wait := l.run("", "", append(args, "page=Chapter 1")...)
	if !strings.Contains(wait, "waiting for reference") || l.read(staged) != "Chapter 1" {
		t.Fatal("expected the page to survive the wait", wait)
	}
	t.Log("Waiting for the reference. The staged file is still present.")
	_, log := l.run("", "differs", append(args, "reference=Chapter 2")...)
	if !strings.Contains(log, "compensated /script/steps/s1") {
		t.Fatal(log)
	}
	if _, err := os.Stat(staged); !os.IsNotExist(err) {
		t.Fatal("expected file removal", err)
	}
	t.Log("Verification failed. The receipt let the undo command remove the staged file.")
	l.run("", "", "script", "-compensate", l.file("undo.json"), l.file("stage.mesh"), "page=Chapter 1", "reference=Chapter 1")
	if l.read(staged) != "Chapter 1" {
		t.Fatal("successful job lost its page")
	}
	t.Log("Verification succeeded on a fresh run. The staged file remains.")
}
