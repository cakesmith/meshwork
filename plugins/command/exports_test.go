package command

import (
	"context"
	"encoding/json"
	"github.com/cakesmith/meshwork/meshwork"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestChild(t *testing.T) {
	if os.Args[len(os.Args)-1] != "worker-fixture" {
		return
	}
	if os.Getenv("MESHWORK_SCRIPT_WORKER_TOKEN") != "" {
		os.Exit(3)
	}
	b, _ := io.ReadAll(os.Stdin)
	switch string(b) {
	case "slow":
		time.Sleep(time.Minute)
	case "invalid":
		os.Stdout.Write([]byte{0xff})
	case "fail":
		os.Exit(1)
	case "large":
		os.Stdout.Write(make([]byte, MaxText+1))
	default:
		os.Stdout.Write(b)
	}
	os.Exit(0)
}
func TestFilters(t *testing.T) {
	t.Setenv("MESHWORK_SCRIPT_WORKER_TOKEN", "must-not-be-inherited")
	bin, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(t.TempDir(), "exports.json")
	def := definition{"echo", []string{bin, "-test.run=^TestChild$", "--", "worker-fixture"}, "5s"}
	load := func(defs ...definition) (map[string]meshwork.Compute, error) {
		b, _ := json.Marshal(defs)
		if e := os.WriteFile(path, b, 0600); e != nil {
			t.Fatal(e)
		}
		return Load(path)
	}
	for _, bad := range [][]definition{{def, def}, {{"echo", []string{"relative"}, "5s"}}, {{"bad path", def.Argv, "5s"}}, {{"echo", def.Argv, "0s"}}} {
		if _, err := load(bad...); err == nil {
			t.Fatal("accepted invalid manifest")
		}
	}
	registry, e := load(def)
	if e != nil {
		t.Fatal(e)
	}
	for _, s := range []string{"literal $VALUE && x", "invalid", "fail", "large", strings.Repeat("a", MaxText+1)} {
		tok, _ := meshwork.NewToken("Text", s)
		got, e := registry["echo"](context.Background(), map[string]meshwork.Token{"input": tok})
		if strings.HasPrefix(s, "literal") {
			if e != nil || got["output"].Hash != tok.Hash {
				t.Fatal("literal changed or environment inherited", e)
			}
		} else if e == nil {
			t.Fatal("failed to reject invalid output or input")
		}
	}
	def.Timeout = "25ms"
	registry, e = load(def)
	if e != nil {
		t.Fatal(e)
	}
	tok, _ := meshwork.NewToken("Text", "slow")
	if _, e = registry["echo"](context.Background(), map[string]meshwork.Token{"input": tok}); e != context.DeadlineExceeded {
		t.Fatal(e)
	}
}
