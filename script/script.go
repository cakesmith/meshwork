// Package script compiles a small, educational dataflow syntax into Meshwork graphs.
//
// The syntax is intentionally narrow. Each non-comment line has the form:
//
//	inputs -> operation -> outputs
//
// A leading ? exposes an input, a leading ! exposes an output, and all other
// names connect steps inside the script. An operation in [brackets] composes a
// sibling .mesh script. Compilation lowers every construct to the canonical
// Meshwork graph model before execution.
package script

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"

	"github.com/cakesmith/meshwork/meshwork"
)

const maxScriptBytes = 1 << 20

// Signature describes the nominal token types consumed and produced by an
// operation. Names are local ports and remain stable when a script is composed.
type Signature struct {
	Inputs  []Port
	Outputs []Port
}

// Port is one named, nominally typed operation port.
type Port struct {
	Name string
	Type string
}

// Catalog contains the operations a script may name.
type Catalog map[string]Signature

// Boundary is the public interface inferred from ?inputs and !outputs.
type Boundary struct {
	Inputs  map[string]string `json:"inputs"`
	Outputs map[string]string `json:"outputs"`
}

// Plan is the fully expanded canonical graph plus its public interface.
type Plan struct {
	Graph    meshwork.ExecutableGraph `json:"graph"`
	Boundary Boundary                 `json:"boundary"`
	Commands map[string][]string      `json:"commands,omitempty"`
}

type compiler struct {
	catalog       Catalog
	library       meshwork.Library
	active        map[string]bool
	commands      map[string][]string
	checkCohesion bool
}

var identifier = regexp.MustCompile("^[A-Za-z_][A-Za-z0-9_]*$")

// CompileFile parses filename and all sibling scripts that it composes.
func CompileFile(filename string, catalog Catalog) (Plan, error) {
	return compileFile(filename, catalog, false)
}

// CheckFile compiles a script and also rejects structurally disconnected
// workflows. Connectivity is a useful design check, not a semantic proof that
// every step has one business purpose, so callers opt in explicitly.
func CheckFile(filename string, catalog Catalog) (Plan, error) {
	return compileFile(filename, catalog, true)
}

func compileFile(filename string, catalog Catalog, checkCohesion bool) (Plan, error) {
	if err := validateCatalog(catalog); err != nil {
		return Plan{}, err
	}
	abs, err := filepath.Abs(filename)
	if err != nil {
		return Plan{}, err
	}
	c := compiler{
		catalog:       catalog,
		library:       meshwork.Library{Graphs: map[string]meshwork.Graph{}},
		active:        map[string]bool{},
		commands:      map[string][]string{},
		checkCohesion: checkCohesion,
	}
	graph, boundary, err := c.parse(abs)
	if err != nil {
		return Plan{}, err
	}
	flat, err := c.library.Flatten(graph, "/script")
	if err != nil {
		return Plan{}, err
	}
	if err := validateOneShot(flat, boundary); err != nil {
		return Plan{}, err
	}
	return Plan{Graph: flat, Boundary: boundary, Commands: c.commands}, nil
}

func (c *compiler) parse(filename string) (graph meshwork.Graph, boundary Boundary, err error) {
	if c.active[filename] {
		return graph, boundary, fmt.Errorf("recursive script reference %s", filename)
	}
	c.active[filename] = true
	defer delete(c.active, filename)

	info, err := os.Lstat(filename)
	if err != nil {
		return graph, boundary, err
	}
	if !info.Mode().IsRegular() {
		return graph, boundary, fmt.Errorf("%s: script must be a regular file", filename)
	}
	if info.Size() > maxScriptBytes {
		return graph, boundary, fmt.Errorf("%s: script exceeds %d bytes", filename, maxScriptBytes)
	}
	data, err := os.ReadFile(filename)
	if err != nil {
		return graph, boundary, err
	}
	boundary = Boundary{Inputs: map[string]string{}, Outputs: map[string]string{}}
	types := map[string]string{}
	produced, consumed := map[string]bool{}, map[string]bool{}
	touched := map[string][]int{}
	step := 0
	for lineNumber, text := range strings.Split(string(data), "\n") {
		text = strings.TrimSpace(text)
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		step++
		position := fmt.Sprintf("%s:%d", filename, lineNumber+1)
		first, last := strings.Index(text, "->"), strings.LastIndex(text, "->")
		if first < 0 || first == last {
			return graph, boundary, fmt.Errorf("%s: expected inputs -> operation -> outputs", position)
		}
		operation := strings.TrimSpace(text[first+2 : last])
		inputNames := splitNames(text[:first])
		outputNames := splitNames(text[last+2:])
		signature, child, childID, err := c.resolveOperation(filename, operation)
		if err != nil {
			return graph, boundary, fmt.Errorf("%s: %w", position, err)
		}
		if len(inputNames) != len(signature.Inputs) || len(outputNames) != len(signature.Outputs) {
			return graph, boundary, fmt.Errorf(
				"%s: %s expects %d inputs and %d outputs",
				position, operation, len(signature.Inputs), len(signature.Outputs),
			)
		}
		bindings := map[string]string{}
		inputs, err := bindNames(inputNames, signature.Inputs, false, child, boundary, types, produced, consumed, bindings)
		if err != nil {
			return graph, boundary, fmt.Errorf("%s: %w", position, err)
		}
		outputs, err := bindNames(outputNames, signature.Outputs, true, child, boundary, types, produced, consumed, bindings)
		if err != nil {
			return graph, boundary, fmt.Errorf("%s: %w", position, err)
		}
		instance := fmt.Sprintf("steps/s%d", step)
		for _, name := range append(append([]string(nil), inputs...), outputs...) {
			touched[name] = append(touched[name], step)
		}
		if childID != "" {
			graph.References = append(graph.References, meshwork.Reference{
				Graph: childID, Namespace: instance, Bindings: bindings,
			})
			continue
		}
		graph.Transitions = append(graph.Transitions, meshwork.AtomicTransition{
			Name:           instance,
			Implementation: operation,
			Inputs:         inputs,
			Outputs:        outputs,
			InputPorts:     portNames(signature.Inputs),
			OutputPorts:    portNames(signature.Outputs),
		})
	}
	if step == 0 {
		return graph, boundary, fmt.Errorf("%s: empty script", filename)
	}
	for _, name := range sortedKeys(types) {
		typ := types[name]
		if (produced[name] && boundary.Inputs[name] != "") || (consumed[name] && boundary.Outputs[name] != "") {
			return graph, boundary, fmt.Errorf("%s: public port %s also has an internal binding", filename, name)
		}
		if !produced[name] && boundary.Inputs[name] == "" {
			return graph, boundary, fmt.Errorf("%s: %s has no producer; expose it with ?", filename, name)
		}
		if !consumed[name] && boundary.Outputs[name] == "" {
			return graph, boundary, fmt.Errorf("%s: %s has no consumer; expose it with !", filename, name)
		}
		graph.Places = append(graph.Places, meshwork.Place{Name: name, Type: typ})
	}
	if groups := disconnectedSteps(step, touched); c.checkCohesion && len(groups) > 1 {
		return graph, boundary, fmt.Errorf(
			"%s: contains %d disconnected workflows at steps %s; split unrelated work into cohesive scripts or connect it explicitly",
			filename, len(groups), formatStepGroups(groups),
		)
	}
	graph.Boundary = &meshwork.Boundary{Inputs: sortedKeys(boundary.Inputs), Outputs: sortedKeys(boundary.Outputs)}
	return graph, boundary, nil
}

func validateCatalog(catalog Catalog) error {
	operations := make([]string, 0, len(catalog))
	for operation := range catalog {
		operations = append(operations, operation)
	}
	sort.Strings(operations)
	for _, operation := range operations {
		signature := catalog[operation]
		if strings.TrimSpace(operation) == "" || strings.Contains(operation, "->") {
			return fmt.Errorf("invalid catalog operation %q", operation)
		}
		for _, group := range []struct {
			direction string
			ports     []Port
		}{
			{direction: "input", ports: signature.Inputs},
			{direction: "output", ports: signature.Outputs},
		} {
			if len(group.ports) == 0 {
				return fmt.Errorf("operation %s requires at least one %s", operation, group.direction)
			}
			seen := map[string]bool{}
			for _, port := range group.ports {
				if !identifier.MatchString(port.Name) || port.Type == "" || seen[port.Name] {
					return fmt.Errorf("operation %s has invalid %s port %+v", operation, group.direction, port)
				}
				seen[port.Name] = true
			}
		}
	}
	return nil
}

func (c *compiler) resolveOperation(filename, operation string) (Signature, Boundary, string, error) {
	if signature, ok := c.catalog[operation]; ok {
		return signature, Boundary{}, "", nil
	}
	if !strings.HasPrefix(operation, "[") || !strings.HasSuffix(operation, "]") {
		return Signature{}, Boundary{}, "", fmt.Errorf("unknown operation %q", operation)
	}
	inside := strings.TrimSpace(operation[1 : len(operation)-1])
	if identifier.MatchString(inside) {
		childGraph, childBoundary, err := c.parse(filepath.Join(filepath.Dir(filename), inside+".mesh"))
		if err != nil {
			return Signature{}, Boundary{}, "", err
		}
		childID := "/scripts/" + inside
		if prior, exists := c.library.Graphs[childID]; exists {
			if !reflect.DeepEqual(prior, childGraph) {
				return Signature{}, Boundary{}, "", fmt.Errorf("sibling script name %q resolves to different graphs", inside)
			}
		} else {
			c.library.Graphs[childID] = childGraph
		}
		return boundarySignature(childBoundary), childBoundary, childID, nil
	}
	var argv []string
	if err := json.Unmarshal([]byte(operation), &argv); err != nil || len(argv) == 0 || argv[0] == "" {
		return Signature{}, Boundary{}, "", fmt.Errorf("invalid command argument vector")
	}
	c.commands[operation] = append([]string(nil), argv...)
	return Signature{
		Inputs:  []Port{{Name: "input", Type: "Text"}},
		Outputs: []Port{{Name: "output", Type: "Text"}},
	}, Boundary{}, "", nil
}

func bindNames(
	raw []string,
	ports []Port,
	outputs bool,
	child Boundary,
	boundary Boundary,
	types map[string]string,
	produced, consumed map[string]bool,
	bindings map[string]string,
) ([]string, error) {
	result := make([]string, len(raw))
	for i, value := range raw {
		marker := "?"
		public, opposite, seen := boundary.Inputs, boundary.Outputs, consumed
		childPublic := child.Inputs
		if outputs {
			marker = "!"
			public, opposite, seen = boundary.Outputs, boundary.Inputs, produced
			childPublic = child.Outputs
		}
		childPort := ""
		if len(childPublic) != 0 {
			parts := strings.Split(value, "=")
			if len(parts) > 2 {
				return nil, fmt.Errorf("invalid composed port binding %q", value)
			}
			if len(parts) == 2 {
				childPort = strings.TrimSpace(parts[0])
				value = strings.TrimSpace(parts[1])
			} else {
				childPort = strings.TrimPrefix(value, marker)
			}
			if childPublic[childPort] == "" {
				return nil, fmt.Errorf("composed script has no public port %s", childPort)
			}
			if _, exists := bindings[childPort]; exists {
				return nil, fmt.Errorf("composed port %s is bound more than once", childPort)
			}
		} else if strings.Contains(value, "=") {
			return nil, fmt.Errorf("port aliases apply only to composed scripts")
		}
		name := strings.TrimPrefix(value, marker)
		if !identifier.MatchString(name) || opposite[name] != "" {
			return nil, fmt.Errorf("invalid or conflicting place %q", value)
		}
		if seen[name] {
			if outputs {
				return nil, fmt.Errorf("%s already has a producer", name)
			}
			return nil, fmt.Errorf("%s already has a consumer; use an explicit copy operation", name)
		}
		seen[name] = true
		typ := ports[i].Type
		if len(childPublic) != 0 {
			typ = childPublic[childPort]
			bindings[childPort] = name
		}
		if old := types[name]; old != "" && old != typ {
			return nil, fmt.Errorf("%s cannot carry both %s and %s", name, old, typ)
		}
		types[name] = typ
		if value != name {
			public[name] = typ
		}
		result[i] = name
	}
	return result, nil
}

// disconnectedSteps returns deterministic, weakly connected workflow regions.
// Direction does not matter here. Cohesion asks whether the steps participate
// in one flow, while execution still uses the directed graph.
func disconnectedSteps(count int, touched map[string][]int) [][]int {
	adjacent := make([][]int, count+1)
	for _, steps := range touched {
		for _, left := range steps {
			for _, right := range steps {
				adjacent[left] = append(adjacent[left], right)
			}
		}
	}
	for step := 1; step <= count; step++ {
		sort.Ints(adjacent[step])
	}
	seen := map[int]bool{}
	var groups [][]int
	for start := 1; start <= count; start++ {
		if seen[start] {
			continue
		}
		seen[start] = true
		queue, group := []int{start}, []int{}
		for len(queue) > 0 {
			step := queue[0]
			queue = queue[1:]
			group = append(group, step)
			for _, next := range adjacent[step] {
				if !seen[next] {
					seen[next] = true
					queue = append(queue, next)
				}
			}
		}
		groups = append(groups, group)
	}
	return groups
}

func formatStepGroups(groups [][]int) string {
	parts := make([]string, len(groups))
	for i, group := range groups {
		values := make([]string, len(group))
		for j, step := range group {
			values[j] = fmt.Sprintf("%d", step)
		}
		parts[i] = "[" + strings.Join(values, ",") + "]"
	}
	return strings.Join(parts, " and ")
}

func splitNames(text string) []string {
	parts := strings.Split(text, ",")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

func portNames(ports []Port) []string {
	names := make([]string, len(ports))
	for i, port := range ports {
		names[i] = port.Name
	}
	return names
}

func boundarySignature(boundary Boundary) Signature {
	inputNames := sortedKeys(boundary.Inputs)
	outputNames := sortedKeys(boundary.Outputs)
	signature := Signature{}
	for _, name := range inputNames {
		signature.Inputs = append(signature.Inputs, Port{Name: name, Type: boundary.Inputs[name]})
	}
	for _, name := range outputNames {
		signature.Outputs = append(signature.Outputs, Port{Name: name, Type: boundary.Outputs[name]})
	}
	return signature
}

func sortedKeys(values map[string]string) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// validateOneShot rejects executable cycles after composition. This ordering is
// important: a component may expose an early output before another public input
// arrives, so treating the component as an opaque function would create false
// dependencies.
func validateOneShot(graph meshwork.Graph, boundary Boundary) error {
	ready := map[string]bool{}
	for name := range boundary.Inputs {
		ready["/script/"+name] = true
	}
	done := map[string]bool{}
	for len(done) < len(graph.Transitions) {
		before := len(done)
		for _, transition := range graph.Transitions {
			if done[transition.Name] {
				continue
			}
			enabled := true
			for _, input := range transition.Inputs {
				if !ready[input] {
					enabled = false
				}
			}
			if !enabled {
				continue
			}
			done[transition.Name] = true
			for _, output := range transition.Outputs {
				ready[output] = true
			}
		}
		if len(done) == before {
			return fmt.Errorf("educational scripts must be acyclic after composition")
		}
	}
	return nil
}
