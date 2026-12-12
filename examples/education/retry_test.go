package education

import (
	"strings"
	"testing"
)

func TestRetry(t *testing.T) {
	l := newLesson(t)
	l.build("lookup", "./lookup")
	t.Log("The index will be unavailable on the first lookup. Which step runs twice?")
	got, log := l.run("", "", "script", "-trace", "-retry", "/script/steps/s2=2", l.file("retry.mesh"), "page= Chapter 1 ")
	t.Log(strings.TrimSpace(log))
	if got != "Chapter 1" || strings.Count(log, "committed trim") != 1 || strings.Count(log, "retry /script/steps/s2 attempt 2") != 1 || !strings.Contains(log, "index temporarily unavailable") {
		t.Fatal(got, log)
	}
}
