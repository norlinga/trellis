package evidence

import (
	"cmp"
	"errors"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/norlinga/trellis/internal/coverage"
	"github.com/norlinga/trellis/internal/graph"
	"github.com/norlinga/trellis/internal/lint"
)

// Names of the checks. Each finding belongs to one of them.
const (
	CheckLint         = "lint"
	CheckDependencies = "dependencies"
	CheckPolicy       = "policy"
	CheckCoverage     = "coverage"
	CheckReview       = "review"
)

type Finding struct {
	Check    string `json:"check"`
	Severity string `json:"severity" jsonschema:"error, warning, info or review (a person or agent must compare source, contract and tests)"`
	Code     string `json:"code"`
	Path     string `json:"path"`
	Line     int    `json:"line"`
	Message  string `json:"message"`
}

// Unit is one readable contract. Tracked is false if the coverage scope leaves
// its source out, and its review then counts nowhere.
type Unit struct {
	Contract, Source, Feature string
	Owner, Stability          string
	Review                    SavedState
	Tracked                   bool
	Ignored                   bool // by the project, for checks on the whole workspace
}

// Inspection holds everything that the editor summary and the check tools
// report, from one reading of the workspace. Paths are relative to the root.
type Inspection struct {
	Units       []Unit
	Findings    []Finding
	Pairs       map[string]coverage.Pair // nil if coverage has no scope or failed
	CoverageErr error
	Scope       coverage.Scope
	HasPolicy   bool
	Edges       int
	Unreadable  []File   // contracts and folders whose content is unknown
	Invalid     []string // contracts with broken syntax, absent from the graph
	Graph       Coverage
}

const (
	missingSource = "missing-source"
	emptyScope    = "empty-coverage-scope"
)

// Inspect runs every check that needs no Git history. It reads inside the root
// only and does not follow links to sources.
func (w *Workspace) Inspect() (*Inspection, error) {
	shot, err := w.snapshot()
	if err != nil {
		return nil, err
	}
	in := &Inspection{Edges: len(shot.graph.Edges), Graph: shot.coverage(""), HasPolicy: len(shot.policies) > 0}
	add := func(check, severity, code, path string, line int, message string) {
		in.Findings = append(in.Findings, Finding{check, severity, code, path, max(1, line), message})
	}
	for _, file := range shot.skipped[:shot.failures] {
		if file.State == invalid {
			add(CheckLint, "error", "parse-failed", file.Path, 1, file.Detail)
			in.Invalid = append(in.Invalid, file.Path)
		} else {
			in.Unreadable = append(in.Unreadable, file)
		}
	}

	var policies []*lint.Policy
	for _, path := range shot.policies {
		var raw []byte
		file := File{State: outside}
		if real, err := w.locate(path); err == nil && isWithin(w.root, real) {
			raw, file = w.readContract(real)
		}
		file.Path = w.rel(path)
		if file.State != present {
			add(CheckPolicy, "error", "policy-parse-failed", file.Path, 1, "cannot read the policy: "+cmp.Or(file.Detail, file.State))
			continue
		}
		policy, problems := lint.ParsePolicy(path, raw)
		policies = append(policies, policy)
		for _, p := range problems {
			add(CheckPolicy, "error", "policy-parse-failed", file.Path, p.Line, p.Message)
		}
	}
	var files []*lint.File
	defer func() {
		for _, f := range files {
			f.Tree.Close()
		}
	}()
	units := shot.ordered()
	for _, u := range units {
		f, err := lint.NewFile(u.sidecar.Path, u.raw)
		if err != nil {
			return nil, err // the snapshot parsed the same bytes
		}
		files = append(files, f)
	}
	rules := lint.DefaultWith(func(path string) bool { _, err := os.Lstat(path); return err == nil })
	rules.AddPolicyRules(lint.MergePolicies(policies))
	for _, d := range rules.Lint(files, shot.graph) {
		check := CheckLint
		switch {
		case d.Code == "broken-link" || d.Code == "duplicate-provides":
			check = CheckDependencies
		case strings.HasPrefix(d.Code, "policy-"):
			check = CheckPolicy
		}
		message := strings.ReplaceAll(d.Message, w.root+string(os.PathSeparator), "")
		add(check, d.Severity.String(), d.Code, w.rel(d.Path), int(d.Range.Start.Line), message)
	}

	in.Pairs, in.Scope, in.CoverageErr = w.pairs()
	if in.Pairs != nil && !slices.ContainsFunc(slices.Collect(maps.Values(in.Pairs)), func(p coverage.Pair) bool { return p.Source }) {
		add(CheckCoverage, "warning", emptyScope, coverage.File, 1, "No source matches the coverage scope")
	}
	for source, pair := range in.Pairs {
		switch {
		case !pair.Source:
			add(CheckCoverage, "warning", missingSource, source+".trellis", 1, "Missing source")
		case !pair.Sidecar:
			add(CheckCoverage, "warning", "missing-contract", source, 1, "Missing contract")
		}
	}
	for _, u := range units {
		path := u.sidecar.Path
		source := File{Path: w.rel(u.sidecar.SourcePath)}
		source.State, source.Detail = fileState(graph.SourcePathFor(path))
		unit := Unit{
			Contract: w.rel(path), Source: source.Path, Feature: u.sidecar.FeatureName, Owner: u.owner, Stability: u.stability,
		}
		unit.Ignored = in.Scope.Ignores(source.Path)
		_, listed := in.Pairs[source.Path]
		// An ignored unit keeps its review, for the editor and for callers that name it.
		unit.Tracked = in.Pairs == nil || listed || (unit.Ignored && in.Scope.Includes(source.Path))
		if unit.Review, err = w.savedState(path, u.raw, source, w.tests(u)); err != nil {
			unit.Review = SavedState{Status: unreadable, Detail: err.Error()}
		}
		in.Units = append(in.Units, unit)
		if unit.Tracked && unit.Review.Status != "current" {
			message := unit.Review.Status
			if unit.Review.Detail != "" {
				message += ": " + unit.Review.Detail
			}
			add(CheckReview, "review", "review-required", unit.Contract, 1, message)
		}
	}
	slices.SortStableFunc(in.Findings, func(a, b Finding) int {
		return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Line, b.Line), cmp.Compare(a.Message, b.Message))
	})
	return in, nil
}

// ErrScopeUnreadable means that the coverage file exists but is not a readable
// file inside the root. An absolute link counts as unreadable.
var ErrScopeUnreadable = errors.New("cannot read " + coverage.File + ", expected a file or a relative link inside the workspace")

// pairs returns nil without an error if the project declares no scope.
func (w *Workspace) pairs() (map[string]coverage.Pair, coverage.Scope, error) {
	var scope coverage.Scope
	root, err := os.OpenRoot(w.root)
	if err != nil {
		return nil, scope, errors.New("cannot open the workspace root")
	}
	defer root.Close()
	if _, err := root.Lstat(coverage.File); os.IsNotExist(err) {
		return nil, scope, nil
	}
	info, err := root.Stat(coverage.File) // follows links inside the root only
	switch {
	case err != nil:
		return nil, scope, ErrScopeUnreadable
	case !info.Mode().IsRegular():
		return nil, scope, ErrScopeUnreadable
	}
	pairs, err := coverage.Scope{}.DiscoverIn(root.FS())
	if err != nil {
		return nil, scope, err // a partial list would look complete
	}
	scope, err = coverage.Load(root.FS())
	return pairs, scope, err
}
