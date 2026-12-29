package evidence

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/norlinga/trellis/internal/graph"
)

const (
	defaultMatches = 10
	maxMatches     = 50
	maxQuery       = 200
	maxSummary     = 300
)

type Match struct {
	Contract  string   `json:"contract"`
	Source    string   `json:"source"`
	Feature   string   `json:"feature"`
	Summary   string   `json:"summary"`
	Owner     string   `json:"owner,omitempty"`
	Stability string   `json:"stability,omitempty"`
	Match     string   `json:"match" jsonschema:"exact (the query is a handle here), all_terms or partial"`
	Provides  []string `json:"provides" jsonschema:"provided handles that match the query, not the complete list"`
	Consumes  []string `json:"consumes" jsonschema:"consumed handles that match the query, not the complete list"`
	Missing   []string `json:"missing_terms" jsonschema:"query terms not found in its handles, feature name or descriptions. Invariants and scenarios are not searched"`
}

type SearchResult struct {
	Matches []Match  `json:"matches" jsonschema:"best match first"`
	Omitted int      `json:"omitted" jsonschema:"further matches beyond the limit"`
	Graph   Coverage `json:"graph"`
}

// Fields in order of value. Between contracts that match the same number of
// terms, one that provides a match comes before one that only mentions it.
const (
	exactProvided = iota
	exactConsumed
	inProvided
	inFeature
	inSummary
	inConsumed
	notFound
)

// Search finds contracts by exact handle or by words. It is lexical: it
// ignores case and matches parts of words, and it knows no synonyms.
func (w *Workspace) Search(query string, limit int) (*SearchResult, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("supply a handle or words to search for")
	}
	if utf8.RuneCountInString(query) > maxQuery {
		return nil, fmt.Errorf("query is longer than %d characters", maxQuery)
	}
	if limit == 0 {
		limit = defaultMatches
	}
	if limit < 0 || limit > maxMatches {
		return nil, fmt.Errorf("limit must be from 1 to %d", maxMatches)
	}
	shot, err := w.snapshot()
	if err != nil {
		return nil, err
	}
	type ranked struct {
		Match
		rank int
	}
	var found []ranked
	terms := strings.Fields(strings.ToLower(query))
	slices.Sort(terms)
	terms = slices.Compact(terms)
	for _, u := range shot.ordered() {
		rank, missing := score(u.sidecar, query, terms)
		if len(missing) == len(terms) {
			continue
		}
		m := Match{
			Contract: w.rel(u.sidecar.Path), Source: w.rel(u.sidecar.SourcePath),
			Feature: u.sidecar.FeatureName, Summary: shorten(u.sidecar.FeatureSummary),
			Owner: u.owner, Stability: u.stability, Match: "all_terms", Missing: missing,
			Provides: matching(u.sidecar.Provides, terms), Consumes: matching(u.sidecar.Consumes, terms),
		}
		switch {
		case rank <= exactConsumed:
			m.Match = "exact"
		case len(missing) > 0:
			m.Match = "partial"
		}
		found = append(found, ranked{m, rank})
	}
	slices.SortStableFunc(found, func(a, b ranked) int {
		return cmp.Or(cmp.Compare(len(a.Missing), len(b.Missing)), cmp.Compare(a.rank, b.rank))
	})
	result := &SearchResult{Matches: []Match{}, Omitted: max(0, len(found)-limit), Graph: shot.coverage("")}
	for _, r := range found[:min(limit, len(found))] {
		result.Matches = append(result.Matches, r.Match)
	}
	return result, nil
}

// score ranks a contract by the weakest field that its found terms rely on.
func score(sc *graph.Sidecar, query string, terms []string) (int, []string) {
	missing := []string{}
	named := func(e graph.Entry) bool { return e.Handle.String() == query }
	if slices.ContainsFunc(sc.Provides, named) {
		return exactProvided, missing
	}
	if slices.ContainsFunc(sc.Consumes, named) {
		return exactConsumed, missing
	}
	worst := 0
	for _, term := range terms {
		has := func(text string) bool { return strings.Contains(strings.ToLower(text), term) }
		handle := func(e graph.Entry) bool { return has(e.Handle.String()) }
		described := func(e graph.Entry) bool { return has(e.Description) }
		field := notFound
		switch {
		case slices.ContainsFunc(sc.Provides, handle):
			field = inProvided
		case has(sc.FeatureName):
			field = inFeature
		case has(sc.FeatureSummary), slices.ContainsFunc(sc.Provides, described):
			field = inSummary
		case slices.ContainsFunc(sc.Consumes, handle), slices.ContainsFunc(sc.Consumes, described):
			field = inConsumed
		default:
			missing = append(missing, term)
			continue
		}
		worst = max(worst, field)
	}
	return worst, missing
}

func matching(entries []graph.Entry, terms []string) []string {
	out := []string{}
	for _, e := range entries {
		handle := e.Handle.String()
		text := strings.ToLower(handle + " " + e.Description)
		if !slices.Contains(out, handle) && slices.ContainsFunc(terms, func(t string) bool { return strings.Contains(text, t) }) {
			out = append(out, handle)
		}
	}
	return out
}

func shorten(text string) string {
	if utf8.RuneCountInString(text) <= maxSummary {
		return text
	}
	return string([]rune(text)[:maxSummary]) + "…"
}
