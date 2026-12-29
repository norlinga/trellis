package evidence

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/norlinga/trellis/internal/changes"
	"github.com/norlinga/trellis/internal/fingerprint"
	"github.com/norlinga/trellis/internal/graph"
)

const (
	maxChanges = 50
	maxTerms   = 20
	maxTerm    = 600
	maxPaths   = 100
	unknown    = "unknown"
	unchanged  = "unchanged"
)

type TermChange struct {
	Section string   `json:"section"`
	Removed []string `json:"removed" jsonschema:"entries only in the base. A reworded entry appears here and in added"`
	Added   []string `json:"added"`
	Omitted int      `json:"omitted,omitempty" jsonschema:"further entries beyond the limit"`
}

type TestChange struct {
	Path   string `json:"path"`
	Change string `json:"change" jsonschema:"added, removed, changed or unknown"`
}

type ChangedContract struct {
	Contract            string       `json:"contract"`
	Source              string       `json:"source"`
	Change              string       `json:"change" jsonschema:"change to the contract: added, removed, changed (its terms), review_only (dates, hashes, comments or layout), unchanged, or unknown (one version cannot be read, see detail)"`
	Detail              string       `json:"detail,omitempty"`
	Implementation      string       `json:"implementation" jsonschema:"change to the source: added (not in the base), removed, changed, unchanged or unknown"`
	Tests               []TestChange `json:"tests" jsonschema:"linked tests that changed, except those in submodules, says nothing about whether they passed"`
	Terms               []TermChange `json:"terms" jsonschema:"empty for an added contract, read it with trellis_context"`
	GuaranteesRemoved   int          `json:"guarantees_removed" jsonschema:"removed or reworded entries in Provides, Invariants and Scenarios"`
	Consumers           int          `json:"consumers" jsonschema:"contracts that consume this unit now"`
	ConsumersAdded      []string     `json:"consumers_added"`
	ConsumersRemoved    []string     `json:"consumers_removed"`
	UnresolvedConsumers []string     `json:"unresolved_consumers" jsonschema:"contracts that still consume a handle this unit no longer provides and no readable contract provides"`
	ConsumersOmitted    int          `json:"consumers_omitted,omitempty" jsonschema:"names left out of the three consumer lists"`
	FingerprintsRemoved []string     `json:"fingerprints_removed"`
	Decision            string       `json:"decision,omitempty" jsonschema:"the reconciliation note, if it changed"`
	Review              SavedState   `json:"review"`
	ReviewAtBase        string       `json:"review_at_base" jsonschema:"review status in the base revision, absent (no contract there) or unknown (an input is in a submodule or behind a link that is absolute or leaves the root). Any other status except current shows a problem older than this change"`
	NeedsReview         bool         `json:"needs_review" jsonschema:"the contract exists and its recorded review does not match the saved files or cannot be checked"`
}

type Earlier struct {
	Contract string `json:"contract"`
	Status   string `json:"status"`
}

type ReviewSummary struct {
	Changed             int `json:"changed"`
	GuaranteesRemoved   int `json:"guarantees_removed"`
	UnresolvedConsumers int `json:"unresolved_consumers"`
	NeedsReview         int `json:"needs_review"`
	Preexisting         int `json:"preexisting"`
}

type ReviewResult struct {
	Commit             string            `json:"base_commit"`
	Summary            ReviewSummary     `json:"summary" jsonschema:"totals for the selected paths, including omitted contracts"`
	Contracts          []ChangedContract `json:"contracts" jsonschema:"units whose contract, source or linked tests changed, or whose older review state cannot be confirmed. Removed guarantees come first"`
	ContractsOmitted   int               `json:"contracts_omitted"`
	Preexisting        []Earlier         `json:"preexisting" jsonschema:"units with no change since the base that already needed review there"`
	PreexistingOmitted int               `json:"preexisting_omitted"`
	UnmatchedPaths     []string          `json:"unmatched_paths" jsonschema:"requested paths that no readable contract covers in either version"`
	BaseSkipped        []File            `json:"base_skipped" jsonschema:"contracts that cannot be read in the base revision"`
	BaseSkippedOmitted int               `json:"base_skipped_omitted"`
	SubmodulesSkipped  []string          `json:"submodules_skipped" jsonschema:"submodules with contracts that this comparison leaves out, review them in their own repository"`
	Graph              Coverage          `json:"graph"`
}

// version is one side of the comparison. A name in broken exists, but its
// terms and dependencies are unknown.
type version struct {
	contracts map[string]*changes.Contract
	raw       map[string][]byte
	broken    map[string]string
	consumers map[graph.Handle][]string
	provided  map[graph.Handle]bool
}

func newVersion() *version {
	return &version{map[string]*changes.Contract{}, map[string][]byte{}, map[string]string{}, map[graph.Handle][]string{}, map[graph.Handle]bool{}}
}

func (v *version) add(name string, raw []byte) {
	c, err := changes.Parse(name, raw)
	if err != nil {
		v.broken[name] = "invalid Trellis syntax"
		return
	}
	v.contracts[name], v.raw[name] = c, raw
	for _, e := range c.Sidecar.Consumes {
		if !slices.Contains(v.consumers[e.Handle], name) {
			v.consumers[e.Handle] = append(v.consumers[e.Handle], name)
		}
	}
	for _, e := range c.Sidecar.Provides {
		v.provided[e.Handle] = true
	}
}

func (v *version) consumersOf(name string) map[string]bool {
	out := map[string]bool{}
	if c := v.contracts[name]; c != nil {
		for _, e := range c.Sidecar.Provides {
			for _, consumer := range v.consumers[e.Handle] {
				out[consumer] = true
			}
		}
	}
	return out
}

func (v *version) tests(name string) []string {
	if c := v.contracts[name]; c != nil {
		return c.Tests
	}
	return nil
}

// Review compares the saved files with a Git revision and joins the result
// with the recorded review of each unit.
func (w *Workspace) Review(base string, paths []string) (*ReviewResult, error) {
	if base == "" {
		base = "HEAD"
	}
	if len(paths) > maxPaths {
		return nil, fmt.Errorf("supply at most %d paths", maxPaths)
	}
	var selected []string
	alias := map[string]string{} // where a path really points, inside the root
	for _, name := range paths {
		local, err := w.local(name)
		if err != nil {
			return nil, err
		}
		selected = append(selected, local)
		if real, err := w.locate(filepath.Join(w.root, filepath.FromSlash(local))); err == nil && isWithin(w.root, real) {
			alias[local] = w.rel(real)
		}
	}
	baseline, err := changes.Open(w.root, base, true)
	if err != nil {
		return nil, err
	}
	if !baseline.InWorkTree() {
		return nil, errors.New("the workspace root is not in the working tree of its Git repository")
	}
	if baseline.Commit == "" {
		return nil, fmt.Errorf("%q does not name a commit", base)
	}
	shot, err := w.snapshot()
	if err != nil {
		return nil, err
	}
	saved, err := baseline.Contracts()
	if err != nil {
		return nil, err
	}
	before, after := newVersion(), newVersion()
	for _, name := range slices.Sorted(maps.Keys(saved)) {
		if len(saved[name]) > maxContract {
			before.broken[name] = "larger than 1 MiB"
		} else {
			before.add(name, saved[name])
		}
	}
	for _, u := range shot.ordered() {
		after.add(w.rel(u.sidecar.Path), u.raw)
	}
	for _, file := range shot.skipped {
		if strings.HasSuffix(file.Path, ".trellis") {
			after.broken[file.Path] = file.Detail
		}
	}

	for name := range after.contracts {
		if before.contracts[name] == nil && baseline.IsLink(name) {
			before.broken[name] = "a symbolic link in the base revision"
		}
	}

	r := &ReviewResult{Commit: baseline.Commit, Contracts: []ChangedContract{}, Preexisting: []Earlier{}, UnmatchedPaths: []string{}, BaseSkipped: []File{}, SubmodulesSkipped: []string{}, Graph: shot.coverage("")}
	names := map[string]bool{}
	for _, v := range []*version{before, after} {
		for name := range v.contracts {
			names[name] = true
		}
		for name := range v.broken {
			names[name] = true
		}
	}
	matched := map[string]bool{}
	var all []ChangedContract
	var unsure []string // contracts whose state in the base needs Git content
	for _, name := range slices.Sorted(maps.Keys(names)) {
		if !selects(selected, alias, matched, name, before.tests(name), after.tests(name)) {
			continue
		}
		if module := submodule(baseline, name); module != "" {
			if !slices.Contains(r.SubmodulesSkipped, module) {
				r.SubmodulesSkipped = append(r.SubmodulesSkipped, module)
			}
			continue
		}
		if detail, ok := before.broken[name]; ok {
			if len(r.BaseSkipped) < maxSkipped {
				r.BaseSkipped = append(r.BaseSkipped, File{Path: name, State: unreadable, Detail: detail})
			} else {
				r.BaseSkippedOmitted++
			}
		}
		c, err := w.compare(baseline, before, after, shot, name)
		if err != nil {
			return nil, err
		}
		if c.Change == unchanged && c.Implementation == unchanged && len(c.Tests) == 0 && !c.NeedsReview {
			continue
		}
		all = append(all, c)
		unsure = append(unsure, name)
	}
	states, err := statesAt(baseline, before, unsure)
	if err != nil {
		return nil, err
	}
	var changed []ChangedContract
	for _, c := range all {
		c.ReviewAtBase = states[c.Contract]
		same := c.Change == unchanged && c.Implementation == unchanged && len(c.Tests) == 0
		// Only the same result from the content in the base proves the age.
		if same && c.ReviewAtBase == c.Review.Status {
			r.Summary.Preexisting++
			if len(r.Preexisting) < maxChanges {
				r.Preexisting = append(r.Preexisting, Earlier{Contract: c.Contract, Status: c.Review.Status})
			} else {
				r.PreexistingOmitted++
			}
			continue
		}
		changed = append(changed, c)
		r.Summary.Changed++
		r.Summary.GuaranteesRemoved += c.GuaranteesRemoved
		r.Summary.UnresolvedConsumers += len(c.UnresolvedConsumers)
		if c.NeedsReview {
			r.Summary.NeedsReview++
		}
	}
	urgency := func(c ChangedContract) int {
		switch {
		case c.GuaranteesRemoved > 0 || len(c.UnresolvedConsumers) > 0:
			return 0
		case c.Change == unknown:
			return 1
		case c.NeedsReview:
			return 2
		}
		return 3
	}
	slices.SortStableFunc(changed, func(a, b ChangedContract) int { return cmp.Compare(urgency(a), urgency(b)) })
	r.ContractsOmitted = max(0, len(changed)-maxChanges)
	for _, c := range changed[:min(len(changed), maxChanges)] {
		c.limit()
		r.Contracts = append(r.Contracts, c)
	}
	for _, name := range selected {
		if !matched[name] && !slices.Contains(r.UnmatchedPaths, name) {
			r.UnmatchedPaths = append(r.UnmatchedPaths, name)
		}
	}
	return r, nil
}

// local makes a requested path relative to the root. The file need not exist,
// because a review can ask about a removed one.
func (w *Workspace) local(name string) (string, error) {
	if strings.TrimSpace(name) == "" {
		return "", errors.New("supply a path, or no paths for the whole workspace")
	}
	if filepath.IsAbs(name) {
		for _, root := range []string{w.given, w.root} {
			if rel, err := filepath.Rel(root, name); err == nil && filepath.IsLocal(rel) {
				name = rel
				break
			}
		}
	}
	if !filepath.IsLocal(name) {
		return "", fmt.Errorf("%s is outside the workspace root", name)
	}
	return filepath.ToSlash(filepath.Clean(name)), nil
}

// selects matches a contract by its own path, source, linked test or folder.
func selects(selected []string, alias map[string]string, matched map[string]bool, name string, tests ...[]string) bool {
	if len(selected) == 0 {
		return true
	}
	found := false
	for _, want := range selected {
		for _, path := range []string{want, alias[want]} {
			if path != "" && (path == "." || path == name || path+".trellis" == name || strings.HasPrefix(name, path+"/") || slices.Contains(slices.Concat(tests...), path)) {
				matched[want], found = true, true
			}
		}
	}
	return found
}

func (w *Workspace) compare(baseline *changes.Baseline, before, after *version, shot *snapshot, name string) (ChangedContract, error) {
	a, b := before.contracts[name], after.contracts[name]
	source := graph.SourcePathFor(name)
	contractChange, err := w.change(baseline, name, true)
	if err != nil {
		return ChangedContract{}, err
	}
	sourceChange, err := w.change(baseline, source, true)
	if err != nil {
		return ChangedContract{}, err
	}
	c := ChangedContract{
		Contract: name, Source: source, Change: contractChange, Implementation: sourceChange,
		Tests: []TestChange{}, Terms: []TermChange{}, ConsumersAdded: []string{}, ConsumersRemoved: []string{},
		UnresolvedConsumers: []string{}, FingerprintsRemoved: []string{}, Review: SavedState{Status: missing},
	}
	tests := slices.Concat(before.tests(name), after.tests(name))
	slices.Sort(tests)
	for _, test := range slices.Compact(tests) {
		if !filepath.IsLocal(test) {
			continue
		}
		change, err := w.change(baseline, test, false)
		if err != nil {
			return c, err
		}
		if _, kind, err := baseline.Resolve(test); err != nil {
			return c, err
		} else if kind == changes.Submodule {
			continue // its own repository records the change
		}
		if change != unchanged {
			c.Tests = append(c.Tests, TestChange{Path: test, Change: change})
		}
	}

	path := filepath.Join(w.root, filepath.FromSlash(name))
	if b != nil {
		file := File{Path: source}
		file.State, file.Detail = fileState(graph.SourcePathFor(path))
		review, err := w.savedState(path, after.raw[name], file, w.tests(shot.units[path]))
		if err != nil {
			return c, err
		}
		c.Review = review
		c.NeedsReview = review.Status != "current"
		c.Consumers = len(after.consumersOf(name))
	}
	detail, badNow := after.broken[name]
	if badNow {
		c.Review = SavedState{Status: unreadable, Detail: detail}
		c.NeedsReview = true
	}
	_, badBefore := before.broken[name]
	switch {
	case badNow && c.Change == unchanged:
		c.Detail = detail
		return c, nil
	case badNow:
		c.Change, c.Detail = unknown, detail
		return c, nil
	case b == nil && c.Change != changes.Removed:
		c.Change, c.Detail = unknown, "in a folder that Trellis cannot search"
		c.Review, c.NeedsReview = SavedState{Status: unreadable, Detail: c.Detail}, true
		return c, nil
	case badBefore && b != nil:
		c.Change, c.Detail = unknown, "cannot be read in the base revision"
		return c, nil
	case badBefore:
		return c, nil
	}

	deltas := changes.Compare(a, b)
	if a == nil {
		deltas = nil // the contract itself says it once, in trellis_context
	}
	for _, d := range deltas {
		c.Terms = append(c.Terms, TermChange{Section: d.Section, Removed: append([]string{}, d.Removed...), Added: append([]string{}, d.Added...)})
		if d.Section == "Provides" || d.Section == "Invariants" || d.Section == "Scenarios" {
			c.GuaranteesRemoved += len(d.Removed)
		}
	}
	if c.Change == changes.Changed && len(c.Terms) == 0 {
		c.Change = "review_only"
	}
	if a != nil {
		for _, key := range a.Fingerprints {
			if b == nil || !slices.Contains(b.Fingerprints, key) {
				c.FingerprintsRemoved = append(c.FingerprintsRemoved, key)
			}
		}
	}
	if b != nil && b.Note != "" && (a == nil || a.Note != b.Note) {
		c.Decision = strings.Trim(b.Note, "\"")
	}
	was, now := before.consumersOf(name), after.consumersOf(name)
	for _, consumer := range slices.Sorted(maps.Keys(now)) {
		if _, broken := before.broken[consumer]; !was[consumer] && !broken && submodule(baseline, consumer) == "" {
			c.ConsumersAdded = append(c.ConsumersAdded, consumer)
		}
	}
	for _, consumer := range slices.Sorted(maps.Keys(was)) {
		if now[consumer] {
			continue
		}
		// A contract that is unreadable now can still be a consumer.
		change, err := w.change(baseline, consumer, true)
		if err != nil {
			return c, err
		}
		if after.contracts[consumer] != nil || change == changes.Removed {
			c.ConsumersRemoved = append(c.ConsumersRemoved, consumer)
		}
	}
	if a != nil {
		lost := map[string]bool{}
		for _, e := range a.Sidecar.Provides {
			if !after.provided[e.Handle] {
				for _, consumer := range after.consumers[e.Handle] {
					lost[consumer] = true
				}
			}
		}
		c.UnresolvedConsumers = append(c.UnresolvedConsumers, slices.Sorted(maps.Keys(lost))...)
	}
	return c, nil
}

// change compares bytes, as fingerprints do. The Git index can hide or invent
// changes. It follows links in both versions, but only inside the root, so
// that the answer cannot depend on files outside it. The direct argument is
// for sources and contracts, which must not be links themselves.
func (w *Workspace) change(baseline *changes.Baseline, name string, direct bool) (string, error) {
	was, kind, err := baseline.Resolve(name)
	if err != nil {
		return "", err
	}
	path := filepath.Join(w.root, filepath.FromSlash(name))
	real, err := w.locate(path)
	blocked := errors.Is(err, errNotFolder)
	// Discovery does not enter linked folders, so a unit behind one in the
	// base was not a unit there.
	if direct && (kind == changes.Regular || kind == changes.Outside) && was != name && !baseline.IsLink(name) {
		kind = changes.Absent
	}
	if !isWithin(w.root, real) || (err != nil && !blocked) || kind == changes.Submodule || kind == changes.Outside || submodule(baseline, w.rel(real)) != "" {
		return unknown, nil
	}
	info, err := os.Lstat(real)
	if blocked {
		err = os.ErrNotExist
	}
	switch {
	case errors.Is(err, os.ErrNotExist) && kind == changes.Absent:
		return unchanged, nil
	case errors.Is(err, os.ErrNotExist):
		return changes.Removed, nil
	case err != nil:
		return unknown, nil
	case kind == changes.Absent && !baseline.Has(name):
		return changes.Added, nil
	case info.IsDir() && kind == changes.Folder:
		return unchanged, nil
	case !info.Mode().IsRegular() || kind != changes.Regular:
		return changes.Changed, nil
	case direct && (real != path) != baseline.IsLink(name):
		return changes.Changed, nil
	}
	root, err := os.OpenRoot(w.root)
	if err != nil {
		return unknown, nil
	}
	defer root.Close()
	f, err := root.Open(filepath.FromSlash(w.rel(real)))
	if err != nil {
		return unknown, nil
	}
	defer f.Close()
	if info, err = f.Stat(); err != nil {
		return unknown, nil
	}
	same, err := baseline.Same(was, f, info.Size())
	switch {
	case err != nil:
		return unknown, nil
	case same:
		return unchanged, nil
	}
	return changes.Changed, nil
}

func submodule(baseline *changes.Baseline, name string) string {
	for _, module := range baseline.Submodules {
		if strings.HasPrefix(name, module+"/") {
			return module
		}
	}
	return ""
}

// statesAt inspects contracts with the content that the revision holds.
func statesAt(baseline *changes.Baseline, before *version, names []string) (map[string]string, error) {
	type place struct {
		name string
		kind changes.Kind
	}
	places := map[string]place{} // where each linked test led in the base
	var inputs []string
	for _, name := range names {
		if before.contracts[name] == nil {
			continue
		}
		inputs = append(inputs, graph.SourcePathFor(name))
		for _, test := range before.tests(name) {
			at, kind, err := baseline.Resolve(test)
			if err != nil {
				return nil, err
			}
			places[test] = place{at, kind}
			if kind == changes.Regular {
				inputs = append(inputs, at)
			}
		}
	}
	slices.Sort(inputs)
	files, err := baseline.Read(slices.Compact(inputs))
	if err != nil {
		return nil, err
	}
	states := map[string]string{}
	for _, name := range names {
		if _, ok := before.broken[name]; ok {
			states[name] = unreadable
			continue
		}
		if before.contracts[name] == nil {
			states[name] = "absent"
			continue
		}
		hidden := false
		state, err := fingerprint.Inspect(name, before.raw[name], func(test string) (string, error) {
			input := graph.SourcePathFor(name)
			if test != "" {
				link := path.Join(path.Dir(name), filepath.ToSlash(test))
				at := places[link]
				hidden = hidden || at.kind == changes.Submodule || (at.kind == changes.Outside && filepath.IsLocal(link))
				input = at.name
			}
			data, ok := files[input]
			if !ok {
				return "", errors.New("not in the revision")
			}
			return fingerprint.Digest(data), nil
		})
		switch {
		case err == nil:
			states[name] = state.Status()
		case hidden:
			states[name] = unknown
		default:
			states[name] = unreadable
		}
	}
	return states, nil
}

func (c *ChangedContract) limit() {
	for i := range c.Terms {
		t := &c.Terms[i]
		t.Omitted = max(0, len(t.Removed)-maxTerms) + max(0, len(t.Added)-maxTerms)
		t.Removed, t.Added = t.Removed[:min(len(t.Removed), maxTerms)], t.Added[:min(len(t.Added), maxTerms)]
		for _, list := range [][]string{t.Removed, t.Added} {
			for j, text := range list {
				if utf8.RuneCountInString(text) > maxTerm {
					list[j] = string([]rune(text)[:maxTerm]) + "…"
				}
			}
		}
	}
	for _, list := range []*[]string{&c.ConsumersAdded, &c.ConsumersRemoved, &c.UnresolvedConsumers} {
		c.ConsumersOmitted += max(0, len(*list)-maxTerms)
		*list = (*list)[:min(len(*list), maxTerms)]
	}
}
