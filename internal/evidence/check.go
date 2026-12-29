package evidence

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

const (
	maxFindings  = 50
	maxAttention = 10
)

// Outcomes, from the least to the most serious.
const (
	passed     = "passed"
	attention  = "attention_required"
	incomplete = "incomplete"
	failed     = "failed"

	notConfigured = "not_configured"
	notApplicable = "not_applicable"
)

var allChecks = []string{CheckLint, CheckDependencies, CheckPolicy, CheckCoverage, CheckReview}

type CheckState struct {
	Name     string `json:"name"`
	State    string `json:"state" jsonschema:"passed, attention_required (warnings or reviews), failed (errors), incomplete (it could not see everything, or could not run), not_configured (the project has no policy or coverage scope) or not_applicable (nothing in scope)"`
	Detail   string `json:"detail,omitempty"`
	Errors   int    `json:"errors"`
	Warnings int    `json:"warnings"`
	Reviews  int    `json:"reviews_required"`
}

type CheckResult struct {
	Status          string       `json:"status" jsonschema:"the most serious state of the requested checks. Read the detail of each check for what it left out. Only passed means that they all ran and found nothing, except checks that are not_configured or not_applicable"`
	Errors          int          `json:"errors" jsonschema:"totals count a problem once, even if two checks report it"`
	Warnings        int          `json:"warnings"`
	Reviews         int          `json:"reviews_required"`
	Tests           string       `json:"tests" jsonschema:"always not_run, Trellis does not run tests"`
	Contracts       int          `json:"contracts" jsonschema:"readable contracts in scope"`
	Ignored         int          `json:"ignored" jsonschema:"contracts in scope that the project ignores in .trellis-coverage. To check them, name the file or a folder that holds only ignored contracts"`
	Checks          []CheckState `json:"checks"`
	Findings        []Finding    `json:"findings" jsonschema:"errors first, then required reviews, warnings and info"`
	FindingsOmitted int          `json:"findings_omitted"`
	Graph           Coverage     `json:"graph"`
}

// Check runs the requested checks on the units in scope. Dependency and policy
// rules still use the graph of the whole workspace.
func (w *Workspace) Check(scope string, checks []string) (*CheckResult, error) {
	for _, name := range checks {
		if !slices.Contains(allChecks, name) {
			return nil, fmt.Errorf("unknown check %q, use %s", name, strings.Join(allChecks, ", "))
		}
	}
	if len(checks) == 0 {
		checks = allChecks
	}
	var selected []string
	alias := map[string]string{}
	if scope != "" {
		local, err := w.local(scope)
		if err != nil {
			return nil, err
		}
		selected = []string{local}
		if real, err := w.locate(filepath.Join(w.root, filepath.FromSlash(local))); err == nil && isWithin(w.root, real) {
			alias[local] = w.rel(real)
		}
	}
	in, err := w.Inspect()
	if err != nil {
		return nil, err
	}
	// A caller that names an ignored file or folder wants to see it.
	matches := func(contract string) bool { return selects(selected, alias, map[string]bool{}, contract) }
	whole := scope == "" || !in.named(selected[0], alias[selected[0]], matches)
	inScope := func(contract string) bool { return matches(contract) && !(whole && in.ignores(contract)) }
	r := &CheckResult{Tests: "not_run", Findings: []Finding{}, Graph: in.Graph}
	covered := false
	for _, u := range in.Units {
		if inScope(u.Contract) {
			r.Contracts++
		} else if matches(u.Contract) {
			r.Ignored++
			covered = true
		}
	}
	for _, contract := range in.Invalid {
		if matches(contract) && !inScope(contract) {
			r.Ignored++
			covered = true
		}
	}
	for source := range in.Pairs {
		covered = covered || inScope(source+".trellis")
	}
	var findings []Finding
	for _, f := range in.Findings {
		contract := f.Path
		if f.Code == "missing-contract" {
			contract += ".trellis"
		}
		// A broken policy can hide violations anywhere.
		if f.Code == "policy-parse-failed" || f.Code == emptyScope || inScope(contract) {
			findings = append(findings, f)
			covered = covered || f.Code == "parse-failed"
		}
	}
	for _, file := range in.Unreadable {
		covered = covered || inScope(file.Path)
	}
	if scope != "" && r.Contracts == 0 && !covered {
		return nil, fmt.Errorf("no contract or source in the coverage scope matches %s", scope)
	}
	r.Checks, findings = in.states(checks, findings, inScope)
	r.Errors, r.Warnings, r.Reviews = count(findings)
	r.Status = passed
	seriousness := []string{passed, attention, incomplete, failed}
	ran := false
	for _, c := range r.Checks {
		ran = ran || slices.Contains(seriousness, c.State)
		if slices.Index(seriousness, c.State) > slices.Index(seriousness, r.Status) {
			r.Status = c.State
		}
	}
	if !ran {
		r.Status = incomplete // nothing was checked, so nothing passed
	}
	urgent(findings)
	r.FindingsOmitted = max(0, len(findings)-maxFindings)
	r.Findings = append(r.Findings, findings[:min(len(findings), maxFindings)]...)
	return r, nil
}

func urgent(findings []Finding) {
	order := []string{"error", "review", "warning", "info"}
	slices.SortStableFunc(findings, func(a, b Finding) int {
		return cmp.Compare(slices.Index(order, a.Severity), slices.Index(order, b.Severity))
	})
}

// named reports whether a scope asks for ignored files. Either a pattern
// matches the scope itself, or the project ignores every contract in it.
func (in *Inspection) named(scope, real string, matches func(contract string) bool) bool {
	if scope == "." || real == "." {
		return false
	}
	if in.ignores(scope) || (real != "" && in.ignores(real)) {
		return true
	}
	found := false
	contracts := slices.Clone(in.Invalid)
	for _, u := range in.Units {
		contracts = append(contracts, u.Contract)
	}
	for _, contract := range contracts {
		if matches(contract) {
			if !in.ignores(contract) {
				return false
			}
			found = true
		}
	}
	return found
}

func (in *Inspection) ignores(contract string) bool {
	return in.Scope.Ignores(strings.TrimSuffix(contract, ".trellis"))
}

func count(findings []Finding) (errors, warnings, reviews int) {
	for _, f := range findings {
		switch f.Severity {
		case "error":
			errors++
		case "warning":
			warnings++
		case "review":
			reviews++
		}
	}
	return errors, warnings, reviews
}

// states judges each check and returns the findings that belong to them. A
// missing source that lint also reports is listed once.
func (in *Inspection) states(checks []string, findings []Finding, inScope func(contract string) bool) ([]CheckState, []Finding) {
	units, tracked, sources := 0, 0, 0
	for _, u := range in.Units {
		if inScope(u.Contract) {
			units++
			if u.Tracked {
				tracked++
			}
		}
	}
	for source := range in.Pairs {
		if inScope(source + ".trellis") {
			sources++
		}
	}
	broken := slices.ContainsFunc(in.Invalid, inScope)
	// An ignored contract cannot make the graph of the project incomplete.
	unknownEdges := broken || slices.ContainsFunc(in.Invalid, func(contract string) bool { return !in.ignores(contract) })
	orphans := map[string]bool{}
	if slices.Contains(checks, CheckLint) {
		for _, f := range findings {
			if f.Code == "orphan-source-file" {
				orphans[f.Path] = true
			}
		}
	}
	var kept []Finding
	states := []CheckState{}
	for _, name := range allChecks {
		if !slices.Contains(checks, name) {
			continue
		}
		var own []Finding
		for _, f := range findings {
			if f.Check == name {
				own = append(own, f)
				if f.Code != missingSource || !orphans[f.Path] {
					kept = append(kept, f)
				}
			}
		}
		c := CheckState{Name: name, State: passed}
		c.Errors, c.Warnings, c.Reviews = count(own)
		graphWide := name == CheckDependencies || name == CheckPolicy
		inUse := units
		switch name {
		case CheckCoverage:
			inUse = sources
		case CheckReview:
			inUse = tracked
			if left := units - tracked; left > 0 {
				c.Detail = fmt.Sprintf("%d contracts are outside the coverage scope, so their reviews were not checked", left)
			}
		}
		switch {
		case c.Errors > 0:
			c.State = failed
		case name == CheckCoverage && in.CoverageErr != nil:
			c.State, c.Detail = incomplete, in.CoverageErr.Error()
		case name == CheckReview && in.CoverageErr != nil:
			c.State, c.Detail = incomplete, join(c.Detail, "the coverage scope cannot be read, so it did not limit the reviews")
		case name == CheckCoverage && in.Pairs == nil:
			c.State, c.Detail = notConfigured, "the project has no .trellis-coverage file"
		case len(in.Unreadable) > 0:
			c.State, c.Detail = incomplete, join(c.Detail, "some contracts or folders cannot be read, see graph.skipped")
		case name == CheckPolicy && !in.HasPolicy:
			c.State, c.Detail = notConfigured, "the project has no .trellis-policy file"
		case graphWide && unknownEdges, name == CheckReview && broken:
			c.State, c.Detail = incomplete, join(c.Detail, "some contracts have invalid syntax, see graph.skipped")
		case c.Warnings+c.Reviews > 0:
			c.State = attention
		case inUse == 0:
			c.State, c.Detail = notApplicable, cmp.Or(c.Detail, "nothing in scope")
		}
		states = append(states, c)
	}
	return states, kept
}

func join(detail, more string) string {
	if detail == "" {
		return more
	}
	return detail + ". Also, " + more
}

type Tally struct {
	Name  string `json:"name" jsonschema:"empty if contracts do not declare a value"`
	Count int    `json:"count"`
}

type SourceCoverage struct {
	State   string `json:"state" jsonschema:"configured, not_configured or unavailable"`
	Sources int    `json:"sources"`
	Paired  int    `json:"paired"`
}

type ReviewBacklog struct {
	Current     int `json:"current"`
	Changed     int `json:"changed"`
	Untracked   int `json:"untracked" jsonschema:"no review is recorded"`
	Unavailable int `json:"unavailable"`
	OutOfScope  int `json:"out_of_scope" jsonschema:"contracts whose source is outside the coverage scope, not counted above"`
}

type Overview struct {
	Contracts        int            `json:"contracts"`
	Ignored          int            `json:"ignored" jsonschema:"contracts that the project ignores in .trellis-coverage. The graph still includes the readable ones"`
	Dependencies     int            `json:"dependencies" jsonschema:"resolved dependency links"`
	Unresolved       int            `json:"unresolved_dependencies" jsonschema:"uses of handles that have no provider, without known external packages"`
	Owners           []Tally        `json:"owners" jsonschema:"largest first"`
	OwnersOmitted    int            `json:"owners_omitted"`
	Stability        []Tally        `json:"stability"`
	StabilityOmitted int            `json:"stability_omitted"`
	Coverage         SourceCoverage `json:"coverage"`
	Reviews          ReviewBacklog  `json:"reviews"`
	Checks           []CheckState   `json:"checks"`
	Tests            string         `json:"tests" jsonschema:"always not_run, Trellis does not run tests"`
	Attention        []Finding      `json:"attention" jsonschema:"the most serious findings, trellis_check returns more"`
	AttentionOmitted int            `json:"attention_omitted"`
	Graph            Coverage       `json:"graph"`
}

// Overview describes the whole workspace in one short answer.
func (w *Workspace) Overview() (*Overview, error) {
	in, err := w.Inspect()
	if err != nil {
		return nil, err
	}
	o := &Overview{Dependencies: in.Edges, Tests: "not_run", Attention: []Finding{}, Graph: in.Graph}
	owners, stability := map[string]int{}, map[string]int{}
	for _, u := range in.Units {
		if u.Ignored {
			o.Ignored++
			continue
		}
		o.Contracts++
		owners[u.Owner]++
		stability[u.Stability]++
		switch {
		case !u.Tracked:
			o.Reviews.OutOfScope++
		case u.Review.Status == "current":
			o.Reviews.Current++
		case u.Review.Status == "untracked":
			o.Reviews.Untracked++
		case u.Review.Status == unreadable:
			o.Reviews.Unavailable++
		default:
			o.Reviews.Changed++
		}
	}
	for _, contract := range in.Invalid {
		if in.ignores(contract) {
			o.Ignored++
		}
	}
	o.Owners, o.OwnersOmitted = tally(owners)
	o.Stability, o.StabilityOmitted = tally(stability)
	switch {
	case in.CoverageErr != nil:
		o.Coverage.State = unreadable
	case in.Pairs == nil:
		o.Coverage.State = notConfigured
	default:
		o.Coverage.State = "configured"
		for _, pair := range in.Pairs {
			if pair.Source {
				o.Coverage.Sources++
				if pair.Sidecar {
					o.Coverage.Paired++
				}
			}
		}
	}
	inScope := func(contract string) bool { return !in.ignores(contract) }
	var findings []Finding
	for _, f := range in.Findings {
		if f.Code == "policy-parse-failed" || f.Code == emptyScope || inScope(f.Path) {
			findings = append(findings, f)
			if f.Code == "broken-link" {
				o.Unresolved++
			}
		}
	}
	o.Checks, findings = in.states(allChecks, findings, inScope)
	urgent(findings)
	o.AttentionOmitted = max(0, len(findings)-maxAttention)
	o.Attention = append(o.Attention, findings[:min(len(findings), maxAttention)]...)
	return o, nil
}

func tally(counts map[string]int) ([]Tally, int) {
	out := []Tally{}
	for name, count := range counts {
		out = append(out, Tally{shorten(name), count})
	}
	slices.SortFunc(out, func(a, b Tally) int { return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.Name, b.Name)) })
	return out[:min(len(out), maxAttention)], max(0, len(out)-maxAttention)
}
