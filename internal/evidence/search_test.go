package evidence

import (
	"reflect"
	"strings"
	"testing"
)

func billing(t *testing.T) *Workspace {
	root := t.TempDir()
	write(t, root, "calc.go.trellis", "@owner: Billing\n@stability: stable\n@test: \"calc_test.go\"\nFeature: Proration\n  \"Splits a price over a period\"\n  Provides:\n    - Billing.Proration.calculate -> Money\n    - Billing.Proration.round -> Money\n")
	write(t, root, "calc_test.go", "test")
	write(t, root, "invoice.go.trellis", "@test: \"gone_test.go\"\nFeature: Invoices\n  \"Adds lines\"\n  Provides:\n    - Billing.Invoice.build\n  Consumes:\n    - Billing.Proration.calculate\n")
	write(t, root, "report.go.trellis", "Feature: Report\n  \"Shows invoices\"\n  Provides:\n    - Report.show\n  Consumes:\n    - Billing.Invoice.build\n")
	write(t, root, "page.go.trellis", "Feature: Page\n  \"Page\"\n  Provides:\n    - Page.view\n  Consumes:\n    - Report.show\n")
	write(t, root, "rounding.go.trellis", "Feature: Display\n  \"Shows money\"\n  Consumes:\n    - Billing.Proration.round\n    - Tax.rate\n")
	return open(t, root)
}

func contracts(r *SearchResult) string {
	var out []string
	for _, m := range r.Matches {
		out = append(out, strings.TrimSuffix(m.Contract, ".go.trellis"))
	}
	return strings.Join(out, " ")
}

func TestSearch(t *testing.T) {
	w := billing(t)
	search := func(query string, limit int) *SearchResult {
		t.Helper()
		r, err := w.Search(query, limit)
		if err != nil {
			t.Fatalf("%q: %v", query, err)
		}
		return r
	}
	for query, want := range map[string]string{
		"Billing.Proration.calculate": "calc invoice",
		"billing.proration.calculate": "calc invoice",
		"proration":                   "calc invoice rounding",
		"splits PERIOD":               "calc",
		"invoice":                     "invoice report",
		"money":                       "calc rounding",
		"Tax.rate":                    "rounding",
		"proration zebra":             "calc invoice rounding",
		"zebra":                       "",
	} {
		if got := contracts(search(query, 0)); got != want {
			t.Errorf("%q: got %q, want %q", query, got, want)
		}
	}
	r := search("Billing.Proration.calculate", 1)
	want := Match{Contract: "calc.go.trellis", Source: "calc.go", Feature: "Proration", Summary: "Splits a price over a period",
		Owner: "Billing", Stability: "stable", Match: "exact", Provides: []string{"Billing.Proration.calculate"}, Consumes: []string{}, Missing: []string{}}
	if len(r.Matches) != 1 || !reflect.DeepEqual(r.Matches[0], want) || r.Omitted != 1 || r.Graph.Contracts != 5 {
		t.Fatalf("%+v", r)
	}
	if r := search("proration zebra", 0); r.Matches[0].Match != "partial" || !reflect.DeepEqual(r.Matches[0].Missing, []string{"zebra"}) {
		t.Fatalf("missing term hidden: %+v", r.Matches[0])
	}
	if r := search("billing.proration.calculate", 0); r.Matches[0].Match == "exact" {
		t.Fatal("handles are case-sensitive, so this is not an exact match")
	}
	for _, bad := range []struct {
		query string
		limit int
	}{{"", 0}, {" ", 0}, {strings.Repeat("a", 201), 0}, {"a", -1}, {"a", 51}} {
		if _, err := w.Search(bad.query, bad.limit); err == nil {
			t.Errorf("accepted %q limit %d", bad.query, bad.limit)
		}
	}
}
