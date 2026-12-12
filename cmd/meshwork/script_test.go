package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/cakesmith/meshwork/meshwork"
	"github.com/cakesmith/meshwork/plugins/remote"
)

const educationRoot = "../../examples/education/"

func TestScriptLocalAndRemoteReview(t *testing.T) {
	for _, operation := range []string{"", "trim"} {
		name := "local"
		args := []string{"-trace"}
		if operation != "" {
			name = "remote"
			args = append(args, "-remote", operation)
		}
		args = append(args, educationRoot+"book.mesh", "page=  One page.  ")
		t.Run(name, func(t *testing.T) {
			var out, log bytes.Buffer
			err := runScript(context.Background(), args, strings.NewReader("yes\n"), &out, &log)
			if err != nil {
				t.Fatal(err)
			}
			if out.String() != "preview = \"One page.\"\nfinal = \"One page.\"\n" {
				t.Fatalf("unexpected output %q", out.String())
			}
			trace := log.String()
			for _, expected := range []string{"committed trim", "committed copy", "waiting for approval", "committed release"} {
				if !strings.Contains(trace, expected) {
					t.Fatalf("missing %q in %q", expected, trace)
				}
			}
			if strings.Contains(trace, "[http-json]") != (operation != "") {
				t.Fatalf("wrong placement trace: %s", trace)
			}
		})
	}
}

func TestScriptAutomaticFeedbackAndMismatch(t *testing.T) {
	for _, expected := range []string{"One page.", "Different"} {
		var out bytes.Buffer
		err := runScript(
			context.Background(),
			[]string{educationRoot + "automatic.mesh", "page=  One page.  ", "expected=" + expected},
			strings.NewReader(""),
			&out,
			io.Discard,
		)
		if expected == "One page." {
			if err != nil || out.String() != "One page." {
				t.Fatal(err, out.String())
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), "differs") || out.Len() != 0 {
			t.Fatal(err, out.String())
		}
	}
}

func TestScriptDeclineAndStaleApproval(t *testing.T) {
	var out bytes.Buffer
	err := runScript(
		context.Background(),
		[]string{educationRoot + "book.mesh", "page=One page."},
		strings.NewReader("no\n"),
		&out,
		io.Discard,
	)
	if err == nil || !strings.Contains(err.Error(), "declined") || !strings.Contains(out.String(), "preview") {
		t.Fatal(err, out.String())
	}
	stale, _ := meshwork.NewToken("Text", "different")
	out.Reset()
	err = runScript(
		context.Background(),
		[]string{educationRoot + "book.mesh", "page=One page.", "approval=" + stale.Hash},
		strings.NewReader(""),
		&out,
		io.Discard,
	)
	if err == nil || !strings.Contains(err.Error(), "different content") || !strings.Contains(out.String(), "preview") {
		t.Fatal(err, out.String())
	}
}

func TestScriptUsesExistingWorker(t *testing.T) {
	t.Setenv(scriptWorkerTokenEnv, "test-secret")
	handler, err := remote.ExecutorHandler(map[string]meshwork.Compute{"trim": scriptImplementations()["trim"]}, "test-secret")
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/execute" {
			calls.Add(1)
		}
		handler.ServeHTTP(writer, request)
	}))
	defer server.Close()
	var out bytes.Buffer
	err = runScript(
		context.Background(),
		[]string{"-remote", "trim", "-endpoint", server.URL, educationRoot + "compare.mesh", "first= A ", "second=A"},
		strings.NewReader(""),
		&out,
		io.Discard,
	)
	if err != nil || calls.Load() != 2 || out.String() != "same = true\n" {
		t.Fatal(err, calls.Load(), out.String())
	}
}

func TestScriptWorkerFailureProducesNoResult(t *testing.T) {
	t.Setenv(scriptWorkerTokenEnv, "test-secret")
	handler, err := remote.ExecutorHandler(map[string]meshwork.Compute{
		"trim": func(context.Context, map[string]meshwork.Token) (map[string]meshwork.Token, error) {
			return nil, os.ErrClosed
		},
	}, "test-secret")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()
	var out bytes.Buffer
	err = runScript(
		context.Background(),
		[]string{"-remote", "trim", "-endpoint", server.URL, educationRoot + "clean.mesh", "text=value"},
		strings.NewReader(""),
		&out,
		io.Discard,
	)
	if err == nil || out.Len() != 0 {
		t.Fatal(err, out.String())
	}
}

func TestScriptPlanShowsExpandedGraphAndPlacement(t *testing.T) {
	var out bytes.Buffer
	err := runScript(
		context.Background(),
		[]string{"-plan", "-remote", "trim", educationRoot + "book.mesh"},
		strings.NewReader(""),
		&out,
		io.Discard,
	)
	if err != nil {
		t.Fatal(err)
	}
	text := out.String()
	for _, expected := range []string{
		`"inputs"`, `"outputs"`, `"/script/preview"`, `"http-json"`, `"/scripts/review@/script/steps/s2"`,
	} {
		if !strings.Contains(text, expected) {
			t.Fatalf("plan misses %s: %s", expected, text)
		}
	}
}

func TestScriptCommand(t *testing.T) {
	if _, err := exec.LookPath("tr"); err != nil {
		t.Skip("tr is unavailable")
	}
	var out bytes.Buffer
	err := runScript(
		context.Background(),
		[]string{educationRoot + "command.mesh"},
		strings.NewReader("hello"),
		&out,
		io.Discard,
	)
	if err != nil || out.String() != "HELLO" {
		t.Fatal(err, out.String())
	}
}
