package lsp

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"

	"github.com/norlinga/trellis/internal/coverage"
	"github.com/norlinga/trellis/internal/evidence"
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
	workspace, err := evidence.Open(root)
	if err != nil {
		return nil, err
	}
	in, err := workspace.Inspect()
	if err != nil {
		return nil, err
	}
	// An unreadable file or folder must not hide the rest. A broken scope must fail.
	closed := errors.Is(in.CoverageErr, fs.ErrPermission) || errors.Is(in.CoverageErr, evidence.ErrScopeUnreadable)
	if in.CoverageErr != nil && !closed {
		return nil, in.CoverageErr
	}
	report := &workspaceSummary{Groups: make(map[string][]summaryItem), Edges: in.Edges, Coverage: "No .trellis-coverage"}
	add := func(group, name, detail string, line int) {
		path := filepath.Join(root, filepath.FromSlash(name))
		report.Groups[group] = append(report.Groups[group], summaryItem{name, pathToURI(path), detail, max(1, line)})
	}
	for _, file := range in.Unreadable {
		add("issues", file.Path, file.Detail, 1)
	}
	for _, f := range in.Findings {
		group := f.Check
		switch f.Check {
		case evidence.CheckLint:
			group = "issues"
		case evidence.CheckReview:
			continue // reported by unit, to separate untracked contracts
		}
		add(group, f.Path, f.Message, f.Line)
	}
	if closed {
		report.Coverage = "Coverage unavailable"
		add("coverage", coverage.File, in.CoverageErr.Error(), 1)
	}
	if in.Pairs != nil {
		total, paired := 0, 0
		for _, pair := range in.Pairs {
			if pair.Source {
				total++
				if pair.Sidecar {
					paired++
				}
			}
		}
		report.Coverage = fmt.Sprintf("%d/%d sources paired", paired, total)
	}
	for _, u := range in.Units {
		add("contracts", u.Contract, u.Feature, 1)
		if !u.Tracked || u.Review.Status == "current" {
			continue
		}
		group, detail := "review", u.Review.Status
		if detail == "untracked" {
			group = "untracked"
		}
		if u.Review.Detail != "" {
			detail = u.Review.Detail
		}
		add(group, u.Contract, detail, 1)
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
