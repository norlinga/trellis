package evidence

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func affected(r *ImpactResult) string {
	var out []string
	for _, a := range r.Affected {
		out = append(out, fmt.Sprintf("%s:%d", strings.TrimSuffix(a.Contract, ".go.trellis"), a.Distance))
	}
	return strings.Join(out, " ")
}

func TestImpact(t *testing.T) {
	w := billing(t)
	impact := func(handle string, depth int) *ImpactResult {
		t.Helper()
		r, err := w.Impact(handle, depth)
		if err != nil {
			t.Fatalf("%s: %v", handle, err)
		}
		return r
	}
	// Display uses another handle of the same contract, so it is not affected.
	r := impact("Billing.Proration.calculate", 0)
	if got := affected(r); got != "invoice:1 report:2 page:3" || r.State != "resolved" || r.Depth != 3 || r.BeyondDepth != 0 {
		t.Fatalf("%s %+v", got, r)
	}
	if want := []Step{
		{Handle: "Billing.Proration.calculate", Contract: "invoice.go.trellis"},
		{Handle: "Billing.Invoice.build", Contract: "report.go.trellis"},
	}; !reflect.DeepEqual(r.Affected[1].Path, want) {
		t.Fatalf("path: %+v", r.Affected[1].Path)
	}
	if !reflect.DeepEqual(r.Providers, []Provider{{Contract: "calc.go.trellis", Source: "calc.go", Tests: []Test{{Link: "calc_test.go", Path: "calc_test.go", State: present}}}}) ||
		r.Affected[0].Tests[0].State != missing || r.Affected[1].Tests == nil {
		t.Fatalf("tests: %+v %+v", r.Providers, r.Affected)
	}
	if r := impact("Billing.Proration.calculate", 1); affected(r) != "invoice:1" || r.BeyondDepth != 2 {
		t.Fatalf("depth: %s, %d beyond", affected(r), r.BeyondDepth)
	}
	if r := impact("Tax.rate", 0); r.State != "unresolved" || affected(r) != "rounding:1" {
		t.Fatalf("unresolved: %+v", r)
	}
	if r := impact("Billing.Proration.Calculate", 0); r.State != "unknown" || len(r.Affected) != 0 {
		t.Fatalf("handles are exact: %+v", r)
	}
	write(t, w.root, "copy.go.trellis", "Feature: Copy\n  \"C\"\n  Provides:\n    - Billing.Invoice.build\n  Consumes:\n    - Page.view\n")
	r = impact("Billing.Proration.calculate", 9)
	if got := affected(r); got != "invoice:1 report:2 page:3 copy:4" || !r.Affected[1].Path[1].Ambiguous || r.Affected[1].Path[0].Ambiguous {
		t.Fatalf("cycle through an ambiguous handle: %s %+v", got, r.Affected[1].Path)
	}
	if r := impact("Billing.Invoice.build", 0); r.State != "ambiguous" || len(r.Providers) != 2 {
		t.Fatalf("ambiguous: %+v", r)
	}
	for _, handle := range []string{"", "not a handle", "A..b"} {
		if _, err := w.Impact(handle, 0); err == nil {
			t.Errorf("accepted %q", handle)
		}
	}
	for _, depth := range []int{-1, 11} {
		if _, err := w.Impact("A.b", depth); err == nil {
			t.Errorf("accepted depth %d", depth)
		}
	}
}

func TestImpactBounds(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.go.trellis", "Feature: A\n  \"A\"\n  Provides:\n    - A.run\n")
	for i := range maxConsumers + 5 {
		write(t, root, fmt.Sprintf("c%03d.go.trellis", i), "Feature: C\n  \"C\"\n  Consumes:\n    - A.run\n")
	}
	write(t, root, "bad.go.trellis", "bad")
	r, err := open(t, root).Impact("A.run", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Affected) != maxConsumers || r.AffectedOmitted != 5 || len(r.Graph.Skipped) != 1 {
		t.Fatalf("%d affected, %d omitted, %d skipped", len(r.Affected), r.AffectedOmitted, len(r.Graph.Skipped))
	}
}
