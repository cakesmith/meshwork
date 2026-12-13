package education

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSealedGraph(t *testing.T) {
	l := newLesson(t)
	_, log := l.run("", "", "validate", l.file("sealed"))
	if log != "" {
		t.Log(log)
	}

	broken := filepath.Join(l.dir, "broken")
	if err := os.Mkdir(broken, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"graph.clean.meshwork.yaml", "graph.publish.meshwork.yaml"} {
		body := l.read(l.file(filepath.Join("sealed", name)))
		if name == "graph.publish.meshwork.yaml" {
			body = strings.Replace(body, "bindings: {page: scan, cleaned: ready}", "bindings: {page: scan, draft: leaked, cleaned: ready}", 1)
		}
		if err := os.WriteFile(filepath.Join(broken, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	l.run("", "does not expose /clean/draft", "validate", broken)
}
