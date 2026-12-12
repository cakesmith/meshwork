package education

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestExport(t *testing.T) {
	l := newLesson(t)
	// The operator picks the program. The script only knows "uppercase".
	exe := l.build("upper", "./upper")
	manifest, err := json.Marshal([]map[string]any{
		{"name": "uppercase", "argv": []string{exe}, "timeout": "5s"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(l.dir, "exports.json"), manifest, 0600); err != nil {
		t.Fatal(err)
	}
	p := l.startWorker("-exports", "exports.json")
	got := p.call("authority", "uppercase", "uppercase.mesh", "chapter $title", "")
	if got != "CHAPTER $TITLE" {
		t.Fatalf("got %q", got)
	}
	if out := p.call("authority", "trim", "clean.mesh", "  Chapter 1  ", "does not export"); out != "" {
		t.Fatal("unexpected output", out)
	}
}
