package linker

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/cakesmith/meshwork/meshwork"
)

type declaration struct {
	Name, Kind, Type, Implementation, Source string
	Timeout                                  time.Duration
}
type arc struct{ From, To, Port, Source, Transport string }
type region struct {
	Sources []*source
}
type contribution struct {
	Nodes    []declaration
	Arcs     []arc
	Boundary *meshwork.Boundary
	Sealed   map[string]string
}

type Result struct {
	Sources     map[string][]string `json:",omitempty"`
	Graph       meshwork.ExecutableGraph
	Definitions map[string]meshwork.ExecutableGraph
	Scenarios   []Scenario
	Diagnostics []string          `json:",omitempty"`
	Imports     []GraphMLDocument `json:",omitempty"`
}

// Link discovers all files before resolving any references.
func Link(repos []Repository) (Result, error) {
	files, err := Discover(repos)
	if err != nil {
		return Result{}, err
	}
	return LinkFiles(files)
}

// LinkFiles also permits callers to supply a previously discovered file list.
// Input order has no effect on canonical output or diagnostics.
func LinkFiles(files []File) (Result, error) {
	return linkFiles(files, false)
}

func linkFiles(files []File, allowIncomplete bool) (Result, error) {
	files = append([]File(nil), files...)
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	regions := map[string]*region{}
	handles := map[string]string{}
	handleSources := map[string]string{}
	var sources []*source
	var problems []error
	for _, f := range files {
		s, err := parse(f)
		if err != nil {
			problems = append(problems, err)
			continue
		}
		sources = append(sources, s)
		if s.Imported != nil {
			allowIncomplete = true
		}
		if f.Kind != "graph" && s.Imported == nil {
			continue
		}
		h := f.Repository.Name + ":" + f.Name
		if old, ok := handles[h]; ok && old != s.NS {
			problems = append(problems, fmt.Errorf("%s and %s: ambiguous definition %s: %s versus %s", handleSources[h], s.loc("namespace", ""), h, old, s.NS))
			continue
		}
		handles[h] = s.NS
		handleSources[h] = s.loc("namespace", "")
		r := regions[s.NS]
		if r == nil {
			r = &region{}
			regions[s.NS] = r
		}
		r.Sources = append(r.Sources, s)
	}
	resolveGraph := func(s *source, name string) (string, error) {
		if strings.Contains(name, ":") {
			if ns, ok := handles[name]; ok {
				return ns, nil
			}
			return "", fmt.Errorf("%s: unresolved repository definition %q", s.loc("graph", ""), name)
		}
		if ns, ok := handles[s.File.Repository.Name+":"+name]; ok {
			return ns, nil
		}
		n, err := resolveName(s.NS, name)
		if err == nil && regions[n] != nil {
			return n, nil
		}
		if strings.Contains(name, ".") && !strings.Contains(name, "/") {
			n = "/" + strings.ReplaceAll(name, ".", "/")
			if regions[n] != nil {
				return n, nil
			}
		}
		return "", fmt.Errorf("%s: unresolved graph %q (context %s)", s.loc("graph", ""), name, s.NS)
	}
	var expand func(string, map[string]bool) (contribution, error)
	expand = func(ns string, stack map[string]bool) (contribution, error) {
		if stack[ns] {
			return contribution{}, fmt.Errorf("recursive graph reference to %s", ns)
		}
		stack[ns] = true
		defer delete(stack, ns)
		var c contribution
		c.Sealed = map[string]string{}
		for _, s := range regions[ns].Sources {
			resolve := func(n string) (string, error) { return boundName(s, n) }
			if s.Doc.Boundary != nil {
				if c.Boundary == nil {
					c.Boundary = &meshwork.Boundary{}
				}
				for direction, names := range [][]string{s.Doc.Boundary.Inputs, s.Doc.Boundary.Outputs} {
					for _, name := range names {
						resolved, err := resolve(name)
						if err != nil {
							return c, fmt.Errorf("%s: %w", s.loc("boundary", ""), err)
						}
						if direction == 0 {
							if !containsName(c.Boundary.Inputs, resolved) {
								c.Boundary.Inputs = append(c.Boundary.Inputs, resolved)
							}
						} else {
							if !containsName(c.Boundary.Outputs, resolved) {
								c.Boundary.Outputs = append(c.Boundary.Outputs, resolved)
							}
						}
					}
				}
			}
			locations := map[string][]string{}
			if s.Imported != nil {
				for _, p := range s.Imported.Provenance {
					locations[p.Identity] = append(locations[p.Identity], s.File.Path+"#"+p.ID)
				}
			}
			addNode := func(n declaration, original string) {
				if refs := locations[original]; len(refs) > 0 {
					for _, ref := range refs {
						n.Source = ref
						c.Nodes = append(c.Nodes, n)
					}
				} else {
					c.Nodes = append(c.Nodes, n)
				}
			}
			for _, name := range sortedKeys(s.Doc.Places) {
				n, err := resolve(name)
				if err != nil {
					return c, fmt.Errorf("%s: %w", s.loc("places", name), err)
				}
				if owner := c.Sealed[n]; owner != "" {
					return c, fmt.Errorf("%s: sealed graph %s internal place %s is coupled to its caller", s.loc("places", name), owner, n)
				}
				addNode(declaration{Name: n, Kind: "place", Type: string(s.Doc.Places[name]), Source: s.loc("places", name)}, name)
			}
			for _, name := range sortedKeys(s.Doc.Transitions) {
				n, err := resolve(name)
				if err != nil {
					return c, fmt.Errorf("%s: %w", s.loc("transitions", name), err)
				}
				if owner := c.Sealed[n]; owner != "" {
					return c, fmt.Errorf("%s: sealed graph %s internal transition %s is coupled to its caller", s.loc("transitions", name), owner, n)
				}
				impl, err := implementation(s.Doc.Transitions[name].Implementation)
				if err != nil && !(allowIncomplete && s.Doc.Transitions[name].Implementation == "") {
					return c, fmt.Errorf("%s: %s: %w", s.loc("transitions", name), n, err)
				}
				t := s.Doc.Transitions[name]
				addNode(declaration{Name: n, Kind: "transition", Implementation: impl, Timeout: time.Duration(t.Timeout), Source: s.loc("transitions", name)}, name)
			}
			for index, a := range s.Doc.Arcs {
				from, err := resolve(a.From)
				if err != nil {
					return c, fmt.Errorf("%s: %w", s.loc("arcs", ""), err)
				}
				to, err := resolve(a.To)
				if err != nil {
					return c, fmt.Errorf("%s: %w", s.loc("arcs", ""), err)
				}
				for _, endpoint := range []string{from, to} {
					if owner := c.Sealed[endpoint]; owner != "" {
						return c, fmt.Errorf("%s: sealed graph %s internal object %s is coupled to its caller", s.loc("arcs", ""), owner, endpoint)
					}
				}
				// Port names belong to the definition, before occurrence bindings.
				location := s.loc("arcs", "")
				if s.Imported != nil {
					location = s.File.Path + "#" + s.Imported.ArcIDs[index]
				}
				local := a.Port
				if local == "" {
					local = port(from) + "\x00" + port(to)
				}
				c.Arcs = append(c.Arcs, arc{From: from, To: to, Port: local, Source: location, Transport: a.Transport})
			}
			for _, ref := range s.Doc.References {
				location := s.loc("references", "")
				target, err := resolveGraph(s, ref.Graph)
				if err != nil {
					return c, fmt.Errorf("%s: %w", location, err)
				}
				child, err := expand(target, stack)
				if err != nil {
					return c, fmt.Errorf("%s: %w", s.loc("references", ""), err)
				}
				bindings := map[string]string{}
				for _, k := range sortedKeys(ref.Bindings) {
					a, err := resolveName(target, k)
					if err != nil {
						return c, fmt.Errorf("%s: %w", location, err)
					}
					b, err := resolve(ref.Bindings[k])
					if err != nil {
						return c, fmt.Errorf("%s: %w", location, err)
					}
					if old, ok := bindings[a]; ok && old != b {
						return c, fmt.Errorf("%s: conflicting binding %s: %s versus %s", s.loc("references", ""), a, old, b)
					}
					bindings[a] = b
				}
				known := map[string]bool{}
				for _, n := range child.Nodes {
					known[n.Name] = true
				}
				for _, k := range sortedKeys(bindings) {
					if !known[k] {
						return c, fmt.Errorf("%s: binding names unknown object %s", s.loc("references", ""), k)
					}
				}
				if child.Boundary != nil {
					public := linkerBoundaryNames(child.Boundary)
					for _, k := range sortedKeys(bindings) {
						if !public[k] {
							return c, fmt.Errorf("%s: sealed graph %s does not expose %s", location, target, k)
						}
					}
				}
				mount := target
				if ref.Namespace != "" {
					mount, err = resolveName(s.NS, ref.Namespace)
					if err != nil {
						return c, fmt.Errorf("%s: %w", location, err)
					}
				}
				remap := func(n string) string {
					if b, ok := bindings[n]; ok {
						return b
					}
					if strings.HasPrefix(n, strings.TrimSuffix(target, "/")+"/") {
						return strings.TrimSuffix(mount, "/") + strings.TrimPrefix(n, strings.TrimSuffix(target, "/"))
					}
					return n
				}
				if child.Boundary != nil {
					existing := contributionNames(c)
					public := linkerBoundaryNames(child.Boundary)
					internal := map[string]bool{}
					for _, n := range child.Nodes {
						if !public[n.Name] {
							internal[remap(n.Name)] = true
						}
					}
					for name := range public {
						if internal[remap(name)] {
							return c, fmt.Errorf("%s: sealed graph %s public place %s is bound to its own internal identity", location, target, name)
						}
					}
					for _, n := range child.Nodes {
						if !public[n.Name] && existing[remap(n.Name)] {
							return c, fmt.Errorf("%s: sealed graph %s internal %s %s is coupled to its caller", location, target, n.Kind, n.Name)
						}
					}
				}
				for _, n := range child.Nodes {
					n.Name = remap(n.Name)
					if owner := c.Sealed[n.Name]; owner != "" {
						return c, fmt.Errorf("%s: sealed graph %s internal object %s is coupled to another reference", location, owner, n.Name)
					}
					c.Nodes = append(c.Nodes, n)
				}
				for _, a := range child.Arcs {
					a.From = remap(a.From)
					a.To = remap(a.To)
					for _, endpoint := range []string{a.From, a.To} {
						if owner := c.Sealed[endpoint]; owner != "" {
							return c, fmt.Errorf("%s: sealed graph %s internal object %s is coupled to another reference", location, owner, endpoint)
						}
					}
					c.Arcs = append(c.Arcs, a)
				}
				if child.Boundary != nil {
					public := linkerBoundaryNames(child.Boundary)
					for _, n := range child.Nodes {
						if !public[n.Name] {
							c.Sealed[remap(n.Name)] = target
						}
					}
				}
			}
		}
		return c, nil
	}
	all := contribution{}
	members := map[string]contribution{}
	for _, ns := range sortedKeys(regions) {
		c, err := expand(ns, map[string]bool{})
		if err != nil {
			problems = append(problems, err)
			continue
		}
		members[ns] = c
		if len(regions) == 1 && c.Boundary != nil {
			all.Boundary = &meshwork.Boundary{Inputs: append([]string(nil), c.Boundary.Inputs...), Outputs: append([]string(nil), c.Boundary.Outputs...)}
		}
		all.Nodes = append(all.Nodes, c.Nodes...)
		all.Arcs = append(all.Arcs, c.Arcs...)
	}
	g, err := canonical(all, allowIncomplete)
	if err != nil {
		problems = append(problems, err)
	}
	if len(problems) > 0 {
		return Result{}, diagnostics(problems)
	}
	result := Result{Graph: g, Definitions: map[string]meshwork.ExecutableGraph{}}
	result.Sources = map[string][]string{}
	for _, n := range all.Nodes {
		result.Sources[n.Name] = append(result.Sources[n.Name], n.Source)
	}
	for _, a := range all.Arcs {
		id := a.From + " -> " + a.To
		result.Sources[id] = append(result.Sources[id], a.Source)
	}
	for id, locations := range result.Sources {
		sort.Strings(locations)
		result.Sources[id] = dedup(locations)
	}
	result.Diagnostics = incomplete(g, all.Nodes)
	for _, s := range sources {
		if s.Imported != nil {
			result.Imports = append(result.Imports, *s.Imported)
		}
	}
	for _, ns := range sortedKeys(members) {
		// Select final merged objects, including additions from overlapping regions.
		set := map[string]bool{}
		for _, n := range members[ns].Nodes {
			set[n.Name] = true
		}
		for _, a := range members[ns].Arcs {
			set[a.From], set[a.To] = true, true
		}
		for _, t := range g.Transitions {
			if set[t.Name] {
				for _, p := range append(append([]string(nil), t.Inputs...), t.Outputs...) {
					set[p] = true
				}
			}
		}
		var sub meshwork.ExecutableGraph
		for _, p := range g.Places {
			if set[p.Name] {
				sub.Places = append(sub.Places, p)
			}
		}
		for _, t := range g.Transitions {
			if set[t.Name] {
				sub.Transitions = append(sub.Transitions, t)
			}
		}
		if members[ns].Boundary != nil {
			sub.Boundary = &meshwork.Boundary{
				Inputs:  append([]string(nil), members[ns].Boundary.Inputs...),
				Outputs: append([]string(nil), members[ns].Boundary.Outputs...),
			}
			if err := sub.Validate(); err != nil {
				problems = append(problems, fmt.Errorf("definition %s: %w", ns, err))
				continue
			}
		}
		result.Definitions[ns] = sub
	}
	for _, h := range sortedKeys(handles) {
		result.Definitions[h] = result.Definitions[handles[h]]
	}
	for _, s := range sources {
		if s.File.Kind != "graph" && s.Imported == nil {
			ns, err := resolveGraph(s, s.Doc.Graph)
			if err != nil {
				problems = append(problems, err)
				continue
			}
			cases, err := resolveScenarios(s, ns, result.Definitions[ns])
			if err != nil {
				problems = append(problems, err)
				continue
			}
			result.Scenarios = append(result.Scenarios, cases...)
		}
	}
	if len(problems) > 0 {
		return Result{}, diagnostics(problems)
	}
	return result, nil
}

func linkerBoundaryNames(boundary *meshwork.Boundary) map[string]bool {
	result := map[string]bool{}
	if boundary != nil {
		for _, name := range append(append([]string(nil), boundary.Inputs...), boundary.Outputs...) {
			result[name] = true
		}
	}
	return result
}

func contributionNames(c contribution) map[string]bool {
	result := map[string]bool{}
	for _, n := range c.Nodes {
		result[n.Name] = true
	}
	for _, a := range c.Arcs {
		result[a.From], result[a.To] = true, true
	}
	return result
}

func boundName(s *source, n string) (string, error) {
	name, err := resolveName(s.NS, n)
	if err != nil {
		return "", err
	}
	bindings := map[string]string{}
	for _, k := range sortedKeys(s.Doc.Bindings) {
		a, err := resolveName(s.NS, k)
		if err != nil {
			return "", err
		}
		b, err := resolveName(s.NS, s.Doc.Bindings[k])
		if err != nil {
			return "", err
		}
		if old, ok := bindings[a]; ok && old != b {
			return "", fmt.Errorf("conflicting binding %s: %s versus %s", a, old, b)
		}
		bindings[a] = b
	}
	if b, ok := bindings[name]; ok {
		return b, nil
	}
	return name, nil
}

func canonical(c contribution, allowIncomplete bool) (meshwork.ExecutableGraph, error) {
	nodes := map[string]declaration{}
	sources := map[string][]string{}
	var problems []error
	for _, n := range c.Nodes {
		if n.Name == "/" || (!allowIncomplete && n.Type == "" && n.Implementation == "") {
			problems = append(problems, fmt.Errorf("%s: invalid declaration %s", n.Source, n.Name))
			continue
		}
		if old, ok := nodes[n.Name]; ok {
			if old.Kind != n.Kind || (old.Type != "" && n.Type != "" && old.Type != n.Type) || (old.Implementation != "" && n.Implementation != "" && old.Implementation != n.Implementation) || old.Timeout != n.Timeout {
				problems = append(problems, fmt.Errorf("%s and %s: conflicting identity %s: {kind:%q type:%q implementation:%q timeout:%s} versus {kind:%q type:%q implementation:%q timeout:%s}", old.Source, n.Source, n.Name, old.Kind, old.Type, old.Implementation, old.Timeout, n.Kind, n.Type, n.Implementation, n.Timeout))
			}
			if old.Type == "" {
				old.Type = n.Type
			}
			if old.Implementation == "" {
				old.Implementation = n.Implementation
			}
			nodes[n.Name] = old
		} else {
			nodes[n.Name] = n
		}
		sources[n.Name] = append(sources[n.Name], n.Source)
	}
	ts := map[string]*meshwork.AtomicTransition{}
	var g meshwork.ExecutableGraph
	if c.Boundary != nil {
		g.Boundary = &meshwork.Boundary{Inputs: append([]string(nil), c.Boundary.Inputs...), Outputs: append([]string(nil), c.Boundary.Outputs...)}
	}
	for _, name := range sortedKeys(nodes) {
		n := nodes[name]
		if n.Kind == "place" {
			g.Places = append(g.Places, meshwork.Place{Name: name, Type: n.Type})
		} else {
			sort.Strings(sources[name])
			ts[name] = &meshwork.AtomicTransition{Name: name, Implementation: n.Implementation, Timeout: n.Timeout, Sources: dedup(sources[name])}
		}
	}
	sort.Slice(c.Arcs, func(i, j int) bool {
		a, b := c.Arcs[i], c.Arcs[j]
		return a.From+"\x00"+a.To+"\x00"+a.Source < b.From+"\x00"+b.To+"\x00"+b.Source
	})
	seen := map[string]string{}
	for _, a := range c.Arcs {
		from, fok := nodes[a.From]
		to, tok := nodes[a.To]
		if !fok || !tok {
			problems = append(problems, fmt.Errorf("%s: unresolved arc %s -> %s", a.Source, a.From, a.To))
			continue
		}
		if from.Kind == to.Kind {
			problems = append(problems, fmt.Errorf("%s: non-bipartite arc %s -> %s", a.Source, a.From, a.To))
			continue
		}
		pp := strings.Split(a.Port, "\x00")
		key := a.From + "\x00" + a.To
		p := pp[0]
		if from.Kind == "transition" && len(pp) == 2 {
			p = pp[1]
		}
		if old, ok := seen[key]; ok {
			if old != p+"\x00"+effectiveTransport(a.Transport) {
				oldPort, oldTransport, _ := strings.Cut(old, "\x00")
				problems = append(problems, fmt.Errorf("%s: conflicting ports/transports for arc %s -> %s: {%q, %q} versus {%q, %q}", a.Source, a.From, a.To, oldPort, oldTransport, p, effectiveTransport(a.Transport)))
			}
			continue
		}
		seen[key] = p + "\x00" + effectiveTransport(a.Transport)
		if from.Kind == "place" {
			t := ts[a.To]
			t.Inputs = append(t.Inputs, a.From)
			t.InputPorts = append(t.InputPorts, p)
			if effectiveTransport(a.Transport) != "memory" {
				if t.InputTransports == nil {
					t.InputTransports = map[string]string{}
				}
				t.InputTransports[p] = a.Transport
			}
		} else {
			t := ts[a.From]
			t.Outputs = append(t.Outputs, a.To)
			t.OutputPorts = append(t.OutputPorts, p)
			if effectiveTransport(a.Transport) != "memory" {
				if t.OutputTransports == nil {
					t.OutputTransports = map[string]string{}
				}
				t.OutputTransports[p] = a.Transport
			}
		}
	}
	for _, name := range sortedKeys(ts) {
		t := ts[name]
		if (!allowIncomplete && (len(t.Inputs) == 0 || len(t.Outputs) == 0)) || !isUnique(t.InputPorts) || !isUnique(t.OutputPorts) {
			problems = append(problems, fmt.Errorf("%s: %s requires nonempty inputs/outputs with unique local port names", strings.Join(t.Sources, ", "), name))
		}
		g.Transitions = append(g.Transitions, *t)
	}
	if len(problems) > 0 {
		return meshwork.ExecutableGraph{}, diagnostics(problems)
	}
	if g.Boundary != nil {
		if err := g.Validate(); err != nil {
			return meshwork.ExecutableGraph{}, err
		}
	}
	return g, nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
func isUnique(ss []string) bool {
	m := map[string]bool{}
	for _, s := range ss {
		if s == "" || m[s] {
			return false
		}
		m[s] = true
	}
	return true
}
func dedup(ss []string) []string {
	out := ss[:0]
	for _, s := range ss {
		if len(out) == 0 || out[len(out)-1] != s {
			out = append(out, s)
		}
	}
	return out
}
func diagnostics(es []error) error {
	ss := make([]string, 0, len(es))
	for _, e := range es {
		ss = append(ss, e.Error())
	}
	sort.Strings(ss)
	ss = dedup(ss)
	return errors.New(strings.Join(ss, "\n"))
}

func effectiveTransport(s string) string {
	if s == "" {
		return "memory"
	}
	return s
}
