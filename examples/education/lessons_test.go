package education

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The lessons use the installed Go toolchain and the repository's actual
// CLI. Commands, generated files and helper processes stay in a scratch dir.
type lesson struct {
	t   *testing.T
	dir string
	cli string
}

func newLesson(t *testing.T) lesson {
	t.Helper()
	l := lesson{t: t, dir: t.TempDir()}
	l.cli = l.build("meshwork", "../../cmd/meshwork")
	return l
}
func (l lesson) build(name, pkg string) string {
	l.t.Helper()
	exe := filepath.Join(l.dir, name+".exe")
	cmd := exec.Command("go", "build", "-o", exe, pkg)
	if b, err := cmd.CombinedOutput(); err != nil {
		l.t.Fatalf("building %s: %v\n%s", pkg, err, b)
	}
	return exe
}

func (l lesson) file(name string) string {
	l.t.Helper()
	path, e := filepath.Abs(name)
	if e != nil {
		l.t.Fatal(e)
	}
	return path
}
func (l lesson) read(name string) string {
	l.t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		l.t.Fatal(err)
	}
	return string(b)
}

// Supply a rejection substring only when failure is part of the exercise.
func (l lesson) run(stdin, rejection string, args ...string) (string, string) {
	l.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, l.cli, args...)
	cmd.Dir = l.dir
	cmd.Stdin = strings.NewReader(stdin)
	var out, log bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &log
	err := cmd.Run()
	if rejection == "" {
		if err != nil {
			l.t.Fatalf("meshwork %v: %v\n%s", args, err, log.String())
		}
	} else {
		if err == nil || !strings.Contains(log.String(), rejection) {
			l.t.Fatalf("expected %q, got %v\n%s", rejection, err, log.String())
		}
		l.t.Log("expected error", rejection)
	}
	if out.Len() > 0 {
		l.t.Log(strings.TrimSpace(out.String()))
	}
	return out.String(), log.String()
}
