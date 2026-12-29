package lsp

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/norlinga/trellis/internal/coverage"
	"github.com/norlinga/trellis/internal/lint"
)

type summaryItem struct {
	Path   string `json:"path"`
	URI    string `json:"uri"`
	Detail string `json:"detail"`
	Line   int    `json:"line"`
}

type workspaceSummary struct {
	Groups   map[string][]summaryItem `json:"groups"`
	Coverage string                   `json:"coverage"`
	Edges    int                      `json:"edges"`
}

func summarize(root string) (*workspaceSummary, error) {
	if root == "" {
		return nil, fmt.Errorf("open a workspace folder to inspect saved contracts")
	}
	ws, err := lint.LoadWorkspace(root)
	if err != nil {
		return nil, err
	}
	defer ws.Close()
	report := &workspaceSummary{Groups: make(map[string][]summaryItem), Edges: len(ws.Graph.Edges), Coverage: "No .trellis-coverage"}
	add := func(group, path, detail string, line int) {
		rel, _ := filepath.Rel(root, path)
		report.Groups[group] = append(report.Groups[group], summaryItem{filepath.ToSlash(rel), pathToURI(path), detail, max(1, line)})
	}
	for _, p := range ws.ParseErrs {
		add("issues", p.Path, p.Err.Error(), 1)
	}
	for _, p := range ws.PolicyErrs {
		add("policy", p.Path, p.Message, p.Line)
	}
	rules := lint.Default()
	rules.AddPolicyRules(ws.Policy)
	for _, d := range rules.Lint(ws.Files, ws.Graph) {
		group := "issues"
		switch {
		case d.Code == "broken-link" || d.Code == "duplicate-provides":
			group = "dependencies"
		case strings.HasPrefix(d.Code, "policy-"):
			group = "policy"
		}
		add(group, d.Path, d.Message, int(d.Range.Start.Line))
	}
	var pairs map[string]coverage.Pair
	if _, err := os.Stat(filepath.Join(root, coverage.File)); err == nil {
		pairs, err = (coverage.Scope{}).Discover(root)
		if err != nil {
			return nil, err
		}
		total, paired := 0, 0
		for name, pair := range pairs {
			path := filepath.Join(root, filepath.FromSlash(name))
			if !pair.Source {
				add("coverage", path+".trellis", "Missing source", 1)
				continue
			}
			total++
			if !pair.Sidecar {
				add("coverage", path, "Missing contract", 1)
			} else {
				paired++
			}
		}
		report.Coverage = fmt.Sprintf("%d/%d sources paired", paired, total)
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	for _, sc := range ws.Graph.Sidecars {
		add("contracts", sc.Path, sc.FeatureName, 1)
		if pairs != nil {
			rel, _ := filepath.Rel(root, sc.SourcePath)
			if !pairs[filepath.ToSlash(rel)].Source {
				continue
			}
		}
		if r := savedReview(root, sc.Path); r != nil && r.Status != "current" {
			group, detail := "review", r.Status
			if detail == "untracked" {
				group = "untracked"
			}
			if r.Detail != "" {
				detail = r.Detail
			}
			add(group, sc.Path, detail, 1)
		}
	}
	for _, items := range report.Groups {
		sort.Slice(items, func(i, j int) bool {
			a, b := items[i], items[j]
			if a.Path != b.Path {
				return a.Path < b.Path
			}
			if a.Line != b.Line {
				return a.Line < b.Line
			}
			return a.Detail < b.Detail
		})
	}
	return report, nil
}
