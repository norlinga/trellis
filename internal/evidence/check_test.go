package evidence

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const sound = "@owner: Team\n@stability: stable\n@since: 2026-01-01\n@reviewed: 2999-01-01\nFeature: Sound\n  \"Complete\"\n  Provides:\n    - Sound.run\n  Invariants:\n    - It MUST run\n  Scenario (happy-path): Runs\n    Given input\n    Then it runs\n  Scenario (negative): Fails\n    Given no input\n    Then it fails\n"

func states(r *CheckResult) string {
	var out []string
	for _, c := range r.Checks {
		out = append(out, c.Name+"="+c.State)
	}
	return strings.Join(out, " ")
}

func TestCheck(t *testing.T) {
	root := t.TempDir()
	w := open(t, root)
	check := func(scope string, checks ...string) *CheckResult {
		t.Helper()
		r, err := w.Check(scope, checks)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	if r := check(""); r.Status != "incomplete" || r.Tests != "not_run" {
		t.Fatalf("an empty workspace did not pass: %+v", r)
	}
	write(t, root, "pkg/a.go", "a")
	write(t, root, "pkg/a.go.trellis", sound)
	if r := check(""); r.Status != "attention_required" || r.Reviews != 1 || states(r) != "lint=passed dependencies=passed policy=not_configured coverage=not_configured review=attention_required" {
		t.Fatalf("%s %+v", states(r), r)
	}
	reviewed(t, root, "pkg/a.go.trellis", "first")
	if r := check(""); r.Status != "passed" || r.Contracts != 1 || len(r.Findings) != 0 {
		t.Fatalf("%s %+v", states(r), r)
	}
	if r := check("", "coverage"); r.Status != "incomplete" {
		t.Fatalf("nothing ran: %+v", r)
	}

	write(t, root, ".trellis-coverage", "include **/*.go\n")
	write(t, root, "other/b.go", "b")
	write(t, root, "other/gone.go.trellis", strings.Replace(sound, "Sound.run", "Gone.run", 1))
	r := check("", "coverage")
	if r.Warnings != 2 || r.Findings[0].Code != "missing-contract" || r.Findings[0].Path != "other/b.go" || r.Findings[1].Code != "missing-source" {
		t.Fatalf("%+v", r)
	}
	if r = check("", "lint", "coverage"); r.Warnings != 2 {
		t.Fatalf("one missing source counted twice: %+v", r.Findings)
	}
	for _, f := range r.Findings {
		if strings.Contains(f.Message, root) {
			t.Fatalf("absolute path: %+v", f)
		}
	}
	for _, scope := range []string{"pkg", "pkg/a.go", "pkg/a.go.trellis", filepath.Join(root, "pkg")} {
		if r = check(scope); r.Status != "passed" || r.Contracts != 1 {
			t.Fatalf("%s: %+v", scope, r)
		}
	}
	if r = check("other/b.go"); r.Status != "attention_required" || r.Warnings != 1 {
		t.Fatalf("a source without a contract: %+v", r)
	}

	write(t, root, "copy.go", "c")
	write(t, root, "copy.go.trellis", sound)
	if r = check("pkg"); r.Status != "failed" || r.Findings[0].Code != "duplicate-provides" {
		t.Fatalf("a scope still uses the complete graph: %+v", r)
	}
	write(t, root, "copy.go.trellis", "broken")
	if r = check("copy.go", "lint"); r.Status != "failed" || r.Findings[0].Code != "parse-failed" {
		t.Fatalf("%+v", r)
	}
	write(t, root, "rules.trellis-policy", "nonsense")
	write(t, root, "examples/x.trellis-policy", "nonsense")
	if r = check("pkg", "policy"); r.Status != "failed" || r.Errors != 1 {
		t.Fatalf("a broken policy reaches each scope: %+v", r)
	}
	write(t, root, ".trellis-coverage", "nonsense")
	if r = check("pkg", "coverage"); r.Status != "incomplete" || r.Checks[0].Detail == "" {
		t.Fatalf("%+v", r)
	}
	for _, bad := range [][]string{{"nowhere"}, {"../x"}, {"", "tests"}} {
		if _, err := w.Check(bad[0], bad[1:]); err == nil {
			t.Errorf("accepted %v", bad)
		}
	}
}

func TestCheckIncomplete(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores file modes")
	}
	root := t.TempDir()
	write(t, root, "a.go", "a")
	write(t, root, "a.go.trellis", sound)
	reviewed(t, root, "a.go.trellis", "first")
	write(t, root, "closed/x", "x")
	dir := filepath.Join(root, "closed")
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0700) })
	r, err := open(t, root).Check("", nil)
	if err != nil || r.Status != "incomplete" {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestInspectionStaysInside(t *testing.T) {
	root, ext := t.TempDir(), t.TempDir()
	write(t, root, "a.go.trellis", sound)
	for from, to := range map[string]string{"a.go": "a.go", ".trellis-coverage": "scope", "p.trellis-policy": "policy", "out": ""} {
		if err := os.Symlink(filepath.Join(ext, to), filepath.Join(root, from)); err != nil {
			t.Skip(err)
		}
	}
	w := open(t, root)
	before, err := w.Inspect()
	if err != nil {
		t.Fatal(err)
	}
	write(t, ext, "a.go", "a")
	write(t, ext, "scope", "secret line")
	write(t, ext, "policy", "secret line")
	write(t, ext, "b.go.trellis", sound)
	after, err := w.Inspect()
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("leak: %v\n%+v\n%+v", err, before, after)
	}
}

func TestOverview(t *testing.T) {
	w := billing(t)
	o, err := w.Overview()
	if err != nil {
		t.Fatal(err)
	}
	if o.Contracts != 5 || o.Dependencies != 4 || o.Unresolved != 1 || o.Reviews.Untracked+o.Reviews.Unavailable != 5 || o.Coverage.State != "not_configured" || o.Tests != "not_run" ||
		!reflect.DeepEqual(o.Owners, []Tally{{"", 4}, {"Billing", 1}}) || !reflect.DeepEqual(o.Stability, []Tally{{"", 4}, {"stable", 1}}) {
		t.Fatalf("%+v", o)
	}
	if len(o.Attention) != maxAttention || o.AttentionOmitted == 0 {
		t.Fatalf("%d shown, %d omitted", len(o.Attention), o.AttentionOmitted)
	}
}

func TestCheckNeverPassesUnseen(t *testing.T) {
	root := t.TempDir()
	w := open(t, root)
	write(t, root, "a.go", "a")
	write(t, root, "a.go.trellis", sound)
	reviewed(t, root, "a.go.trellis", "first")
	state := func(scope string, checks ...string) (string, *CheckResult) {
		t.Helper()
		r, err := w.Check(scope, checks)
		if err != nil {
			t.Fatal(err)
		}
		return r.Status + " " + states(r), r
	}
	write(t, root, "b.go", "b")
	write(t, root, "b.go.trellis", "Feature: broken\n    - Sound.run\n")
	if got, _ := state("", "dependencies", "review"); got != "incomplete dependencies=incomplete review=incomplete" {
		t.Errorf("broken contract: %s", got)
	}
	if got, _ := state("a.go", "dependencies", "review"); got != "incomplete dependencies=incomplete review=passed" {
		t.Errorf("broken contract elsewhere: %s", got)
	}
	if err := os.Remove(filepath.Join(root, "b.go.trellis")); err != nil {
		t.Fatal(err)
	}

	write(t, root, ".trellis-coverage", "include c.go\n")
	write(t, root, "a.go", "drifted")
	if got, r := state("a.go", "review"); got != "incomplete review=not_applicable" || !strings.Contains(r.Checks[0].Detail, "1 contracts are outside") {
		t.Errorf("outside the coverage scope: %s %+v", got, r)
	}
	if got, r := state("", "coverage"); got != "attention_required coverage=attention_required" || r.Findings[0].Code != "empty-coverage-scope" {
		t.Errorf("empty coverage scope: %s", got)
	}

	write(t, root, ".trellis-coverage", "include a.go\n")
	if err := os.Remove(filepath.Join(root, "a.go")); err != nil {
		t.Fatal(err)
	}
	if got, _ := state("", "review"); got != "attention_required review=attention_required" {
		t.Errorf("deleted source: %s", got)
	}
	if got, r := state("", "lint", "coverage"); got != "attention_required lint=attention_required coverage=attention_required" || r.Warnings != 1+1 || len(r.Findings) != 2 {
		t.Errorf("missing source in two checks: %s %+v", got, r.Findings)
	}

	write(t, root, "a.go", "a")
	write(t, root, "a.go.trellis", "@source-hash: \"bad\"\n"+sound)
	_, r := state("", "review")
	if len(r.Findings) != 1 || strings.Contains(r.Findings[0].Message, root) {
		t.Errorf("absolute path: %+v", r.Findings)
	}
	write(t, root, "config/scope", "include a.go\n")
	if err := os.Remove(filepath.Join(root, ".trellis-coverage")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("config/scope", filepath.Join(root, ".trellis-coverage")); err != nil {
		t.Skip(err)
	}
	if got, _ := state("", "coverage"); got != "passed coverage=passed" {
		t.Errorf("a link inside the root: %s", got)
	}
	write(t, root, "b.go.trellis", "broken")
	write(t, root, "c.go.trellis", strings.Replace(sound, "Sound", "Other", 2))
	if got, r := state("", "review"); !strings.Contains(r.Checks[0].Detail, "1 contracts are outside") || !strings.Contains(r.Checks[0].Detail, "invalid syntax") {
		t.Errorf("both reasons: %s %+v", got, r.Checks)
	}
	write(t, root, "config/rules", "stability_tiers:\n  - stable MUST NOT consume experimental\n")
	if err := os.Symlink("config/rules", filepath.Join(root, "p.trellis-policy")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "b.go.trellis")); err != nil {
		t.Fatal(err)
	}
	if got, _ := state("", "policy"); got != "passed policy=passed" {
		t.Errorf("a linked policy inside the root: %s", got)
	}
}

func TestCheckIgnoresFixtures(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.go", "a")
	write(t, root, "a.go.trellis", sound)
	reviewed(t, root, "a.go.trellis", "first")
	write(t, root, "testdata/bad.go.trellis", "broken")
	write(t, root, "testdata/old.go.trellis", consuming("Old", "Nothing.here"))
	w := open(t, root)
	check := func(scope string) *CheckResult {
		t.Helper()
		r, err := w.Check(scope, nil)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	write(t, root, ".trellis-coverage", "include *.go\n")
	if r := check(""); r.Status != "failed" || r.Ignored != 0 {
		t.Fatalf("no ignore line: %+v", r)
	}
	write(t, root, ".trellis-coverage", "include *.go\nignore testdata/**\n")
	if r := check(""); r.Status != "passed" || r.Contracts != 1 || r.Ignored != 2 || len(r.Findings) != 0 || r.Graph.Contracts != 2 {
		t.Fatalf("ignored: %+v", r)
	}
	if r := check("a.go"); r.Status != "passed" || r.Ignored != 0 {
		t.Fatalf("one unit: %+v", r)
	}
	for _, scope := range []string{"testdata", "testdata/bad.go"} {
		if r := check(scope); r.Status != "failed" || r.Ignored != 0 {
			t.Fatalf("named %s: %+v", scope, r)
		}
	}
	o, err := w.Overview()
	if err != nil || o.Contracts != 1 || o.Ignored != 2 || o.Unresolved != 0 || len(o.Attention) != 0 || len(o.Owners) != 1 {
		t.Fatalf("overview: %+v %v", o, err)
	}
	// The sidebar shows everything, as lint does.
	if in, err := w.Inspect(); err != nil || len(in.Units) != 2 || len(in.Invalid) != 1 {
		t.Fatalf("%+v %v", in, err)
	}
	// An ignored provider is still a conflict for the project.
	write(t, root, "testdata/copy.go.trellis", sound)
	if r := check(""); r.Status != "failed" || r.Findings[0].Path != "a.go.trellis" {
		t.Fatalf("duplicate: %+v", r)
	}
}

func TestCheckNamedIgnoredFolder(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.go", "a")
	write(t, root, "a.go.trellis", sound)
	reviewed(t, root, "a.go.trellis", "first")
	write(t, root, "fix/s.go", "s")
	write(t, root, "fix/s.go.trellis", strings.Replace(sound, "Sound.run", "Fix.run", 1))
	reviewed(t, root, "fix/s.go.trellis", "first")
	write(t, root, "fix/s.go", "drifted")
	write(t, root, "deep/bad/x.go.trellis", "broken")
	if err := os.Symlink("deep/bad", filepath.Join(root, "link")); err != nil {
		t.Skip(err)
	}
	w := open(t, root)
	for _, ignore := range []string{"fix/**", "fix/*.go"} {
		write(t, root, ".trellis-coverage", "ignore "+ignore+"\nignore deep/bad/*\nexclude .trellis*\n")
		for scope, want := range map[string]string{"": "passed", ".": "passed", "fix": "attention_required", "fix/s.go": "attention_required", "deep/bad": "failed", "link": "failed", "a.go": "passed"} {
			r, err := w.Check(scope, []string{CheckLint, CheckDependencies, CheckReview})
			if err != nil || r.Status != want {
				t.Errorf("%s, scope %q: want %s, got %+v %v", ignore, scope, want, r, err)
			}
		}
		in, err := w.Inspect()
		if err != nil || !in.Units[1].Tracked || !in.Units[1].Ignored {
			t.Errorf("the editor still shows the review: %+v %v", in, err)
		}
	}
	write(t, root, ".trellis-coverage", "ignore **\n")
	if o, err := w.Overview(); err != nil || len(o.Attention) != 1 || o.Attention[0].Code != "empty-coverage-scope" {
		t.Errorf("everything ignored: %+v %v", o, err)
	}
}
