package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

func TestStreamRecords(t *testing.T) {
	for _, extra := range [][]string{nil, {"-remote", "trim"}} {
		args := append([]string{"-stream"}, extra...)
		var out bytes.Buffer
		e := runScript(context.Background(), append(args, educationRoot+"compare.mesh"), strings.NewReader("{\"first\":\" A \",\"second\":\"A\"}\n{\"first\":\"A\",\"second\":\"B\"}\n"), &out, io.Discard)
		if e != nil || out.String() != "{\"same\":true}\n{\"same\":false}\n" {
			t.Fatal(e, out.String())
		}
	}
}
func TestInvalidRecord(t *testing.T) {
	for _, bad := range []string{"{}", "[]", "{\"text\":null}", "{\"text\":\"a\",\"text\":\"b\"}", "{\"text\":\"x\"} {}", "{\"wrong\":\"y\"}"} {
		var out bytes.Buffer
		err := runScript(context.Background(), []string{"-stream", educationRoot + "clean.mesh"}, strings.NewReader("{\"text\":\" ok \"}\n"+bad), &out, io.Discard)
		if err == nil || !strings.Contains(err.Error(), "record 2") || out.String() != "{\"result\":\"ok\"}\n" {
			t.Fatal(err, out.String())
		}
	}
}
func TestStreamCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	in, w := io.Pipe()
	defer w.Close()
	done := make(chan error, 1)
	go func() {
		done <- runScript(ctx, []string{"-stream", educationRoot + "clean.mesh"}, in, io.Discard, io.Discard)
	}()
	if _, err := io.WriteString(w, "{\"text\":\"x\"}\n"); err != nil {
		t.Fatal(err)
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("blocked on stdin")
	}
}
