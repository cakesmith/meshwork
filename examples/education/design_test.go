package education

import (
	"encoding/json"
	"testing"
)

func TestBoundaries(t *testing.T) {
	l := newLesson(t)
	out, _ := l.run("", "", "script", l.file("aliased-book.mesh"), "page=  Chapter 1  ", "expected=Chapter 1")
	if out != "Chapter 1" {
		t.Fatalf("got %q", out)
	}

	plan, _ := l.run("", "", "script", "-plan", l.file("aliased-book.mesh"))
	var document struct {
		Boundary struct {
			Inputs  map[string]string
			Outputs map[string]string
		}
	}
	if err := json.Unmarshal([]byte(plan), &document); err != nil {
		t.Fatal(err)
	}
	if document.Boundary.Inputs["page"] != "Text" || document.Boundary.Inputs["expected"] != "Text" || document.Boundary.Outputs["published"] != "Text" {
		t.Fatalf("wrong caller boundary: %+v", document.Boundary)
	}
	for _, private := range []string{"draft", "preview", "final"} {
		if document.Boundary.Inputs[private] != "" || document.Boundary.Outputs[private] != "" {
			t.Fatalf("child port %s leaked into the caller boundary", private)
		}
	}

	l.run("", "disconnected workflows", "script", "-check", l.file("unrelated.mesh"))
}
