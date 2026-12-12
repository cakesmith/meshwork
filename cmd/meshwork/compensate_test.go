package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A real child process consumes the receipt, including the unsanitized
// text as JSON data. No shell or platform-specific utilities are needed.
func TestUndoHelper(t *testing.T) {
	path := os.Getenv("MW_TEST_UNDO_LOG")
	if path == "" {
		return
	}
	var item receipt
	if json.NewDecoder(os.Stdin).Decode(&item) != nil || len(item.Outputs) == 0 {
		os.Exit(2)
	}
	f, e := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if e != nil {
		os.Exit(3)
	}
	_, e = f.WriteString(item.Step + "\n")
	f.Close()
	if e != nil || item.Step == "/script/steps/s2" {
		os.Exit(4)
	}
	os.Exit(0)
}
func TestCompensateAcrossWait(t *testing.T) {
	bin, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	dir := t.TempDir()
	path := func(n string) string { return filepath.Join(dir, n) }
	t.Setenv("MW_TEST_UNDO_LOG", path("log"))
	cmd := []string{bin, "-test.run=^TestUndoHelper$"}
	b, _ := json.Marshal([]undoRule{{"/script/steps/s1", cmd}, {"/script/steps/s2", cmd}})
	if e = os.WriteFile(path("rules"), b, 0600); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(path("job.mesh"), []byte("?a -> trim -> x\nx -> trim -> y\ny, ?expected -> verify -> !ok"), 0600); e != nil {
		t.Fatal(e)
	}
	call := func(arg string) error {
		return runScript(context.Background(), []string{"-compensate", path("rules"), "-state", path("state"), path("job.mesh"), arg}, strings.NewReader(""), io.Discard, io.Discard)
	}
	if e := call("a=test"); e != nil {
		t.Fatal(e)
	}
	if _, e := os.Stat(path("log")); !os.IsNotExist(e) {
		t.Fatal("undid a waiting job")
	}
	if e := call("expected=wrong"); e == nil || !strings.Contains(e.Error(), "differs") || !strings.Contains(e.Error(), "reconcile manually") {
		t.Fatal(e)
	}
	log, e := os.ReadFile(path("log"))
	if e != nil || string(log) != "/script/steps/s2\n/script/steps/s1\n" {
		t.Fatal(e, string(log))
	}
}
func TestExternalFileCompensation(t *testing.T) {
	if _, e := exec.LookPath("tee"); e != nil {
		t.Skip(e)
	}
	if _, e := exec.LookPath("unlink"); e != nil {
		t.Skip(e)
	}
	dir := t.TempDir()
	target := filepath.Join(dir, "owned-output")
	argv, _ := json.Marshal([]string{"tee", target})
	file := filepath.Join(dir, "write.mesh")
	if e := os.WriteFile(file, []byte("?text -> "+string(argv)+" -> copy\ncopy, ?expected -> verify -> !ok"), 0600); e != nil {
		t.Fatal(e)
	}
	rules := filepath.Join(dir, "rules")
	b, _ := json.Marshal([]undoRule{{"/script/steps/s1", []string{"unlink", target}}})
	if e := os.WriteFile(rules, b, 0600); e != nil {
		t.Fatal(e)
	}
	var log bytes.Buffer
	call := func(expect string) error {
		return runScript(context.Background(), []string{"-compensate", rules, file, "text=a", "expected=" + expect}, strings.NewReader(""), io.Discard, &log)
	}
	if e := call("b"); e == nil || !strings.Contains(log.String(), "compensated") {
		t.Fatal(e, log.String())
	}
	if _, e := os.Stat(target); !os.IsNotExist(e) {
		t.Fatal("effect remains")
	}
	if e := call("a"); e != nil {
		t.Fatal(e)
	}
	if v, e := os.ReadFile(target); e != nil || string(v) != "a" {
		t.Fatal(e, string(v))
	}
}
