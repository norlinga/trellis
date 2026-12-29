package lsp

import (
	"cmp"
	"maps"
	"slices"

	protocol "github.com/tliron/glsp/protocol_3_16"

	"github.com/norlinga/trellis/internal/evidence"
	"github.com/norlinga/trellis/internal/graph"
	"github.com/norlinga/trellis/internal/lint"
	"github.com/norlinga/trellis/internal/parser"
)

// diagnostics overlays open documents on a snapshot of the saved graph.
// Only open documents need syntax trees for the lint rules' source ranges.
func (w *workspace) diagnostics(open map[protocol.DocumentUri][]byte) map[string][]lint.Diagnostic {
	if len(open) == 0 {
		return nil
	}
	w.mu.RLock()
	root := w.rootPath
	sidecars := maps.Clone(w.sidecars)
	w.mu.RUnlock()

	var files []*lint.File
	visible := make(map[string]bool)
	for uri, src := range open {
		path := uriToPath(string(uri))
		if !evidence.InScope(root, path) {
			continue
		}
		delete(sidecars, path)
		tree, err := parser.Parse(src)
		if err != nil {
			continue
		}
		defer tree.Close()
		if tree.RootNode().HasError() {
			continue
		}
		sc, err := graph.Extract(tree, src, path)
		if err != nil {
			continue
		}
		sidecars[path] = sc
		visible[path] = true
		files = append(files, &lint.File{Path: path, Source: src, Tree: tree, Sidecar: sc})
	}
	if len(files) == 0 {
		return nil
	}
	g := graph.Build(slices.Collect(maps.Values(sidecars)))
	linter := lint.New()
	linter.AddWorkspaceRule(lint.NewBrokenLink())
	linter.AddWorkspaceRule(&lint.DuplicateProvides{})
	findings := make(map[string][]lint.Diagnostic)
	for _, d := range linter.Lint(files, g) {
		if visible[d.Path] {
			findings[d.Path] = append(findings[d.Path], d)
		}
	}
	for _, ds := range findings {
		slices.SortFunc(ds, func(a, b lint.Diagnostic) int {
			return cmp.Compare(a.Range.Start.Line, b.Range.Start.Line)
		})
	}
	return findings
}
