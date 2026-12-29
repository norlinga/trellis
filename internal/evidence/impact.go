package evidence

import (
	"fmt"
	"slices"

	"github.com/norlinga/trellis/internal/graph"
)

const (
	defaultDepth = 3
	maxDepth     = 10
)

type Provider struct {
	Contract string `json:"contract"`
	Source   string `json:"source"`
	Tests    []Test `json:"tests"`
}

type Step struct {
	Handle    string `json:"handle" jsonschema:"the handle that this contract consumes"`
	Contract  string `json:"contract"`
	Ambiguous bool   `json:"ambiguous,omitempty" jsonschema:"several contracts provide the handle, so this link can be wrong"`
}

type Affected struct {
	Contract string `json:"contract"`
	Source   string `json:"source"`
	Distance int    `json:"distance" jsonschema:"1 means it consumes the requested handle itself"`
	Path     []Step `json:"path" jsonschema:"one shortest chain from the requested handle to this contract, others can exist"`
	Tests    []Test `json:"tests" jsonschema:"linked tests to run, says nothing about whether they passed"`
}

type ImpactResult struct {
	Handle          string     `json:"handle"`
	State           string     `json:"state" jsonschema:"resolved, ambiguous (several providers), unresolved (consumed but not provided) or unknown (in no contract)"`
	Depth           int        `json:"depth"`
	Providers       []Provider `json:"providers"`
	Affected        []Affected `json:"affected" jsonschema:"declared consumers, nearest first. Past distance 1, every handle of an affected contract counts as affected"`
	AffectedOmitted int        `json:"affected_omitted" jsonschema:"contracts within the depth but beyond the result limit"`
	BeyondDepth     int        `json:"beyond_depth" jsonschema:"further contracts that a greater depth would reach"`
	Graph           Coverage   `json:"graph"`
}

// Impact follows declared consumers of one handle. Only that handle starts
// the search, so consumers of the provider's other handles stay out unless a
// chain of dependencies leads to them.
func (w *Workspace) Impact(name string, depth int) (*ImpactResult, error) {
	handle, ok := graph.ParseHandleLiteral(name)
	if !ok {
		return nil, fmt.Errorf("%q is not a handle, use trellis_search to find one", name)
	}
	if depth == 0 {
		depth = defaultDepth
	}
	if depth < 0 || depth > maxDepth {
		return nil, fmt.Errorf("depth must be from 1 to %d", maxDepth)
	}
	shot, err := w.snapshot()
	if err != nil {
		return nil, err
	}
	consumers := map[graph.Handle][]*unit{}
	for _, u := range shot.ordered() {
		for _, e := range u.sidecar.Consumes {
			if list := consumers[e.Handle]; len(list) == 0 || list[len(list)-1] != u {
				consumers[e.Handle] = append(list, u)
			}
		}
	}
	r := &ImpactResult{Handle: name, Depth: depth, Providers: []Provider{}, Affected: []Affected{}, Graph: shot.coverage("")}
	for _, u := range shot.ordered() {
		if slices.ContainsFunc(u.sidecar.Provides, func(e graph.Entry) bool { return e.Handle == handle }) {
			r.Providers = append(r.Providers, Provider{Contract: w.rel(u.sidecar.Path), Source: w.rel(u.sidecar.SourcePath), Tests: w.tests(u)})
		}
	}
	switch {
	case len(r.Providers) == 1:
		r.State = "resolved"
	case len(r.Providers) > 1:
		r.State = "ambiguous"
	case len(consumers[handle]) > 0:
		r.State = "unresolved"
	default:
		r.State = "unknown"
	}

	type node struct {
		unit *unit
		path []Step
	}
	seen := map[*unit]bool{}
	var queue []node
	follow := func(h graph.Handle, path []Step) {
		for _, u := range consumers[h] {
			if seen[u] {
				continue
			}
			seen[u] = true
			step := Step{Handle: h.String(), Contract: w.rel(u.sidecar.Path), Ambiguous: len(shot.providers(h)) > 1}
			queue = append(queue, node{u, append(slices.Clone(path), step)})
		}
	}
	follow(handle, nil)
	for len(queue) > 0 {
		n := queue[0]
		queue = queue[1:]
		switch {
		case len(n.path) > depth:
			r.BeyondDepth++
		case len(r.Affected) == maxConsumers:
			r.AffectedOmitted++
		default:
			r.Affected = append(r.Affected, Affected{
				Contract: w.rel(n.unit.sidecar.Path), Source: w.rel(n.unit.sidecar.SourcePath),
				Distance: len(n.path), Path: n.path, Tests: w.tests(n.unit),
			})
		}
		for _, e := range n.unit.sidecar.Provides {
			follow(e.Handle, n.path)
		}
	}
	return r, nil
}
