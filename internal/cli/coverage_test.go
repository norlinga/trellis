package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/norlinga/trellis/internal/fingerprint"
)

func coverageReport(t *testing.T, dir string, args ...string) (string, error) {
	t.Helper()
	cmd := newCoverageCmd()
	cmd.SilenceUsage = true
	cmd.SilenceErrors = true
	cmd.SetArgs(append([]string{dir}, args...))
	var out bytes.Buffer
	cmd.SetOut(&out)
	err := cmd.Execute()
	return out.String(), err
}

func TestCoveragePairsAndGaps(t *testing.T) {
	dir := t.TempDir()
	for name, contents := range map[string]string{
		coverageFile:            "# sources\ninclude app/**/*.rb\nexclude app/generated/**\n",
		"app/a.rb":              "",
		"app/a.rb.trellis":      "@test: \"../checks/a.rb\"\nFeature: A\n  \"A\"\n",
		"checks/a.rb":           "",
		"app/deep/b.rb":         "",
		"app/deep/c.rb.trellis": "",
		"app/generated/d.rb":    "",
		"app/.hidden/e.rb":      "",
		"other/f.go":            "",
		"ignore.txt":            "",
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0644); err != nil {
			t.Fatal(err)
		}
	}
	out, err := coverageReport(t, dir, "--include", "other/*.go")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{
		"missing sidecar: app/deep/b.rb", "missing source: app/deep/c.rb.trellis",
		"missing sidecar: other/f.go", "sources: 3", "paired: 1", "missing sidecars: 2",
		"missing sources: 1", "untracked: 1", "with test references: 1",
	} {
		if !strings.Contains(out, want+"\n") {
			t.Errorf("want %q in %s", want, out)
		}
	}
	for _, exclude := range []string{"**/b.rb", "**/c.rb"} {
		if _, err := coverageReport(t, dir, "--check", "--exclude", exclude); err == nil {
			t.Errorf("check accepted an incomplete pair with exclusion %q", exclude)
		}
	}
	if out, err := coverageReport(t, dir, "--check", "--exclude", "app/deep/**"); err != nil {
		t.Fatalf("check should allow untracked pairs: %v\n%s", err, out)
	}
}

func TestCoverageRejectsInvalidInput(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{{"--check"}, {"--include", "app/**/["}, {"--exclude", "../other"}} {
		if _, err := coverageReport(t, dir, args...); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
	config := filepath.Join(dir, coverageFile)
	if err := os.WriteFile(config, []byte("excldue **"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := coverageReport(t, dir); err == nil || !strings.Contains(err.Error(), ".trellis-coverage:1") {
		t.Fatalf("bad config should name the file and line: %v", err)
	}
}

func TestCoverageInspectsPairsWithoutConfig(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"Makefile", "Makefile.trellis", "a.trellis-policy"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("invalid"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := coverageReport(t, dir); err == nil || !strings.Contains(out, "inspection failed: Makefile.trellis") || !strings.Contains(out, "missing sidecars: 0") {
		t.Fatalf("inspection failure should invalidate the report: %v\n%s", err, out)
	}
}

func TestCoverageSeparatesDriftFromMissingPairs(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "task")
	sidecar := src + ".trellis"
	if err := os.WriteFile(src, []byte("one"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sidecar, []byte("Feature: Task\n  \"Do a task\"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	state, err := fingerprint.InspectWithin(sidecar, dir)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := state.Render("Reviewed task")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sidecar, raw, 0644); err != nil {
		t.Fatal(err)
	}
	if out, err := coverageReport(t, dir, "--check"); err != nil || !strings.Contains(out, "current: 1\n") {
		t.Fatalf("expected current pair: %v\n%s", err, out)
	}
	if err := os.WriteFile(src, []byte("two"), 0644); err != nil {
		t.Fatal(err)
	}
	if out, err := coverageReport(t, dir, "--check"); err != nil || !strings.Contains(out, "drift: task.trellis: source changed") || !strings.Contains(out, "drift: 1\n") {
		t.Fatalf("expected drift: %v\n%s", err, out)
	}
}
