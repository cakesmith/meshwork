package script

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cakesmith/meshwork/meshwork"
)

func testCatalog() Catalog {
	text := Port{Name: "text", Type: "Text"}
	return Catalog{
		"trim": {
			Inputs:  []Port{text},
			Outputs: []Port{{Name: "result", Type: "Text"}},
		},
		"copy": {
			Inputs:  []Port{text},
			Outputs: []Port{{Name: "left", Type: "Text"}, {Name: "right", Type: "Text"}},
		},
		"release": {
			Inputs:  []Port{text, {Name: "approval", Type: "Approval"}},
			Outputs: []Port{{Name: "result", Type: "Text"}},
		},
	}
}

func writeScript(t *testing.T, directory, name, text string) string {
	t.Helper()
	filename := filepath.Join(directory, name+".mesh")
	if err := os.WriteFile(filename, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return filename
}

func TestCompileSimpleScript(t *testing.T) {
	directory := t.TempDir()
	plan, err := CompileFile(writeScript(t, directory, "clean", "?text -> trim -> !result"), testCatalog())
	if err != nil {
		t.Fatal(err)
	}
	if plan.Boundary.Inputs["text"] != "Text" || plan.Boundary.Outputs["result"] != "Text" {
		t.Fatalf("unexpected boundary: %+v", plan.Boundary)
	}
	if len(plan.Graph.Places) != 2 || len(plan.Graph.Transitions) != 1 {
		t.Fatalf("unexpected graph: %+v", plan.Graph)
	}
	transition := plan.Graph.Transitions[0]
	if transition.Name != "/script/steps/s1" || transition.Implementation != "trim" {
		t.Fatalf("unexpected transition: %+v", transition)
	}
}

func TestCompositionPreservesEarlyOutput(t *testing.T) {
	directory := t.TempDir()
	writeScript(t, directory, "review", "?draft -> copy -> !preview, held\nheld, ?approval -> release -> !final")
	implementations := map[string]meshwork.Compute{
		"trim": func(_ context.Context, input map[string]meshwork.Token) (map[string]meshwork.Token, error) {
			var text string
			if err := input["text"].Decode(&text); err != nil {
				return nil, err
			}
			token, _ := meshwork.NewToken("Text", strings.TrimSpace(text))
			return map[string]meshwork.Token{"result": token}, nil
		},
		"copy": func(_ context.Context, input map[string]meshwork.Token) (map[string]meshwork.Token, error) {
			return map[string]meshwork.Token{"left": input["text"], "right": input["text"]}, nil
		},
		"release": func(_ context.Context, input map[string]meshwork.Token) (map[string]meshwork.Token, error) {
			return map[string]meshwork.Token{"result": input["text"]}, nil
		},
	}
	for name, source := range map[string]string{
		"flat":   "?page -> trim -> draft\ndraft -> copy -> !preview, held\nheld, ?approval -> release -> !final",
		"nested": "?page -> trim -> draft\ndraft, ?approval -> [review] -> !preview, !final",
	} {
		t.Run(name, func(t *testing.T) {
			filename := writeScript(t, directory, name, source)
			plan, err := CompileFile(filename, testCatalog())
			if err != nil {
				t.Fatal(err)
			}
			runtime, err := plan.Graph.Instantiate(implementations)
			if err != nil {
				t.Fatal(err)
			}
			page, _ := meshwork.NewToken("Text", "  one page  ")
			if err := runtime.Put("/script/page", page); err != nil {
				t.Fatal(err)
			}
			session := NewSession(plan, runtime, nil)
			for range 2 {
				progress, err := session.Advance(context.Background())
				if err != nil || !progress {
					t.Fatal("script did not advance", progress, err)
				}
			}
			if _, exists := runtime.Token("/script/preview"); !exists {
				t.Fatal("script withheld preview until approval")
			}
			if _, exists := runtime.Token("/script/final"); exists {
				t.Fatal("final appeared without approval")
			}
			if session.Complete() {
				t.Fatal("script completed without approval")
			}
		})
	}
}

func TestFeedbackMayCrossCompositeBoundary(t *testing.T) {
	directory := t.TempDir()
	writeScript(t, directory, "review", "?draft -> copy -> !preview, held\nheld, ?approval -> release -> !final")
	filename := writeScript(t, directory, "automatic", "?draft, approval -> [review] -> preview, !final\npreview -> approve -> approval")
	catalog := testCatalog()
	catalog["approve"] = Signature{
		Inputs:  []Port{{Name: "text", Type: "Text"}},
		Outputs: []Port{{Name: "approval", Type: "Approval"}},
	}
	if _, err := CompileFile(filename, catalog); err != nil {
		t.Fatal("expanded graph should be acyclic:", err)
	}
}

func TestCompositionAliasesKeepCallerNamesLocal(t *testing.T) {
	directory := t.TempDir()
	writeScript(t, directory, "review", "?draft -> copy -> !preview, held\nheld, ?approval -> release -> !final")
	filename := writeScript(t, directory, "publish", "?scan -> trim -> cleaned\ndraft=cleaned, approval=?decision -> [review] -> preview=!shown, final=!published")
	plan, err := CompileFile(filename, testCatalog())
	if err != nil {
		t.Fatal(err)
	}
	for name, typ := range map[string]string{"scan": "Text", "decision": "Approval"} {
		if plan.Boundary.Inputs[name] != typ {
			t.Fatalf("missing local input %s: %+v", name, plan.Boundary)
		}
	}
	for _, name := range []string{"shown", "published"} {
		if plan.Boundary.Outputs[name] != "Text" {
			t.Fatalf("missing local output %s: %+v", name, plan.Boundary)
		}
	}
	for _, place := range plan.Graph.Places {
		if place.Name == "/script/draft" || place.Name == "/script/preview" || place.Name == "/script/final" {
			t.Fatalf("child interface leaked into caller namespace: %s", place.Name)
		}
	}
}

func TestCompileRejectsDisconnectedWorkflows(t *testing.T) {
	filename := writeScript(t, t.TempDir(), "unrelated", "?page -> trim -> !cleaned\n?title -> trim -> !heading")
	if _, err := CompileFile(filename, testCatalog()); err != nil {
		t.Fatal("ordinary compilation should leave semantic grouping to the author:", err)
	}
	_, err := CheckFile(filename, testCatalog())
	if err == nil || !strings.Contains(err.Error(), "contains 2 disconnected workflows at steps [1] and [2]") {
		t.Fatal(err)
	}
}

func TestCompositionRejectsInvalidAliases(t *testing.T) {
	directory := t.TempDir()
	writeScript(t, directory, "review", "?draft -> copy -> !preview, held\nheld, ?approval -> release -> !final")
	for _, source := range []string{
		"missing=?page, approval=?decision -> [review] -> preview=!shown, final=!published",
		"draft=?page, draft=?decision -> [review] -> preview=!shown, final=!published",
		"?page -> trim=text -> !result",
	} {
		if _, err := CompileFile(writeScript(t, directory, "bad", source), testCatalog()); err == nil {
			t.Fatalf("accepted invalid alias: %s", source)
		}
	}
}

func TestCompileRejectsAmbiguousOrCyclicScripts(t *testing.T) {
	tests := []string{
		"?a -> trim -> b\nb -> trim -> !left\nb -> trim -> !right",
		"?a -> trim -> b\n?c -> trim -> b\nb -> trim -> !result",
		"?a -> trim -> typo\nmissing -> trim -> !result",
		"a -> trim -> b\nb -> trim -> a",
		"?a -> trim -> !left, !right",
	}
	for _, text := range tests {
		t.Run(strings.ReplaceAll(text, "\n", "_"), func(t *testing.T) {
			if _, err := CompileFile(writeScript(t, t.TempDir(), "bad", text), testCatalog()); err == nil {
				t.Fatal("accepted invalid script")
			}
		})
	}
}

func TestCompileRejectsInvalidCatalog(t *testing.T) {
	filename := writeScript(t, t.TempDir(), "valid", "?text -> broken -> !result")
	for _, catalog := range []Catalog{
		{"": {Inputs: []Port{{Name: "input", Type: "Text"}}, Outputs: []Port{{Name: "output", Type: "Text"}}}},
		{"broken": {Outputs: []Port{{Name: "output", Type: "Text"}}}},
		{"broken": {Inputs: []Port{{Name: "input", Type: ""}}, Outputs: []Port{{Name: "output", Type: "Text"}}}},
		{"broken": {Inputs: []Port{{Name: "input", Type: "Text"}}, Outputs: []Port{{Name: "same", Type: "Text"}, {Name: "same", Type: "Text"}}}},
	} {
		if _, err := CompileFile(filename, catalog); err == nil {
			t.Fatalf("accepted invalid catalog: %+v", catalog)
		}
	}
}

func TestInlineCommandIsDirectArgumentVector(t *testing.T) {
	plan, err := CompileFile(
		writeScript(t, t.TempDir(), "command", `?text -> ["tool","--literal","$HOME"] -> !result`),
		testCatalog(),
	)
	if err != nil {
		t.Fatal(err)
	}
	argv := plan.Commands[`["tool","--literal","$HOME"]`]
	if strings.Join(argv, "|") != "tool|--literal|$HOME" {
		t.Fatalf("command was not preserved: %q", argv)
	}
}

func TestSessionFailurePreservesInput(t *testing.T) {
	plan, err := CompileFile(
		writeScript(t, t.TempDir(), "fail", "?text -> trim -> !result"),
		testCatalog(),
	)
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := plan.Graph.Instantiate(map[string]meshwork.Compute{
		"trim": func(context.Context, map[string]meshwork.Token) (map[string]meshwork.Token, error) {
			return nil, os.ErrClosed
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	input, _ := meshwork.NewToken("Text", "value")
	if err := runtime.Put("/script/text", input); err != nil {
		t.Fatal(err)
	}
	session := NewSession(plan, runtime, nil)
	if _, err := session.Advance(context.Background()); err == nil {
		t.Fatal("expected operation failure")
	}
	actual, exists := runtime.Token("/script/text")
	if !exists || actual.Hash != input.Hash {
		t.Fatal("failed operation did not preserve input")
	}
	if _, exists := runtime.Token("/script/result"); exists {
		t.Fatal("failed operation committed output")
	}
}
