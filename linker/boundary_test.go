package linker

import (
	"strings"
	"testing"
)

const sealedChild = `namespace: /child
boundary: {inputs: [source], outputs: [sink]}
places: {source: Text, private: Text, sink: Text}
transitions:
  prepare: {implementation: prepare}
  finish: {implementation: finish}
arcs: [[source, prepare], [prepare, private], [private, finish], [finish, sink]]
`

func TestYAMLSealedBoundaryCompositionAndExport(t *testing.T) {
	root := t.TempDir()
	write(t, root, "graph.child.meshwork.yaml", sealedChild)
	write(t, root, "graph.parent.meshwork.yaml", `namespace: /parent
boundary: {inputs: [input], outputs: [output]}
places: {input: Text, output: Text}
references:
  - graph: child
    namespace: /instance
    bindings: {source: input, sink: output}
`)
	r, err := Link(repo(root))
	if err != nil {
		t.Fatal(err)
	}
	g := r.Definitions["/parent"]
	if g.Boundary == nil || strings.Join(g.Boundary.Inputs, ",") != "/parent/input" || strings.Join(g.Boundary.Outputs, ",") != "/parent/output" {
		t.Fatalf("lost sealed boundary: %+v", g.Boundary)
	}
	data, err := CanonicalYAML(g)
	if err != nil || !strings.Contains(string(data), "boundary:") {
		t.Fatalf("boundary export: %v\n%s", err, data)
	}
	exported := t.TempDir()
	write(t, exported, "graph.roundtrip.meshwork.yaml", string(data))
	reloaded, err := Link(repo(exported))
	if err != nil {
		t.Fatal(err)
	}
	diff, err := Diff(g, reloaded.Graph)
	if err != nil || len(diff.SemanticChanges) != 0 {
		t.Fatalf("lossy sealed export: %+v %v", diff, err)
	}
}

func TestYAMLSealedBoundaryRejectsInternalCoupling(t *testing.T) {
	tests := map[string]string{
		"binding": `namespace: /parent
places: {input: Text, output: Text}
references:
  - graph: child
    namespace: /instance
    bindings: {source: input, private: leaked, sink: output}
`,
		"arc": `namespace: /parent
places: {input: Text, output: Text, observed: Text}
transitions: {observe: {implementation: observe}}
arcs: [[/instance/private, observe], [observe, observed]]
references:
  - graph: child
    namespace: /instance
    bindings: {source: input, sink: output}
`,
		"self binding": `namespace: /parent
places: {output: Text}
references:
  - graph: child
    namespace: /instance
    bindings: {source: /instance/private, sink: output}
`,
	}
	for name, parent := range tests {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			write(t, root, "graph.child.meshwork.yaml", sealedChild)
			write(t, root, "graph.parent.meshwork.yaml", parent)
			_, err := Link(repo(root))
			if err == nil || !strings.Contains(err.Error(), "sealed graph /child") {
				t.Fatalf("accepted internal coupling: %v", err)
			}
		})
	}
}

func TestSealedScenarioUsesPublicPlaces(t *testing.T) {
	root := t.TempDir()
	write(t, root, "graph.child.meshwork.yaml", sealedChild)
	write(t, root, "tests.scenarios.child.meshwork.yaml", `graph: child
scenarios:
  - name: private_assertion
    marking: {source: page}
    expect: {private: page}
`)
	_, err := Link(repo(root))
	if err == nil || !strings.Contains(err.Error(), "cannot access sealed internal place /child/private") {
		t.Fatalf("scenario reached sealed internal place: %v", err)
	}
}
