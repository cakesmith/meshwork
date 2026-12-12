package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPersistentWait(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "run")
	var log, out bytes.Buffer
	call := func(file string, args ...string) error {
		out.Reset()
		log.Reset()
		return runScript(context.Background(), append([]string{"-trace", "-state", dir, educationRoot + file + ".mesh"}, args...), strings.NewReader(""), &out, &log)
	}
	if e := call("compare", "first= abc "); e != nil || !strings.Contains(log.String(), "waiting for second") {
		t.Fatal(e, log.String())
	}
	if e := call("book"); e == nil {
		t.Fatal("changed plan accepted")
	}
	if e := call("compare", "first=wrong"); e == nil {
		t.Fatal("input replaced")
	}
	if e := call("compare", "second=abc"); e != nil || out.String() != "same = true\n" || strings.Count(log.String(), "committed trim") != 1 {
		t.Fatal(e, out.String(), log.String())
	}
	if e := call("compare", "second=abc"); e == nil {
		t.Fatal("completed wait replayed")
	}
}
func TestWaitIntegrity(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "run")
	s, e := openWait(dir, "")
	if e != nil {
		t.Fatal(e)
	}
	if _, e := openWait(dir, ""); e == nil {
		t.Fatal("concurrent claim")
	}
	s.close()
	if e := os.WriteFile(filepath.Join(dir, "waiting.json"), []byte("{}"), 0600); e != nil {
		t.Fatal(e)
	}
	if e := runScript(context.Background(), []string{"-state", dir, educationRoot + "compare.mesh"}, strings.NewReader(""), io.Discard, io.Discard); e == nil {
		t.Fatal("invalid checkpoint")
	}
}
