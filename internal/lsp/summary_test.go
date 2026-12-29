package lsp

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWorkspaceSummary(t *testing.T) {
	root := t.TempDir()
	put := func(name, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put("sample.go", "source")
	put("sample.go.trellis", fixtureSrc)
	put("missing.go", "no contract")
	put("broken.go.trellis", "bad syntax")
	put("config.trellis-policy", "invalid")
	report, err := summarize(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Groups["coverage"]) != 0 || len(report.Groups["contracts"]) != 1 || len(report.Groups["untracked"]) != 1 || len(report.Groups["policy"]) != 1 || len(report.Groups["issues"]) == 0 {
		t.Fatalf("%+v", report)
	}
	deps := report.Groups["dependencies"]
	if len(deps) != 1 || deps[0].Path != "sample.go.trellis" || deps[0].Line != 10 {
		t.Fatalf("%+v", deps)
	}
	put(".trellis-coverage", "include *.go\nexclude sample.go\n")
	report, err = summarize(root)
	if err != nil {
		t.Fatal(err)
	}
	gaps := report.Groups["coverage"]
	if report.Coverage != "0/1 sources paired" || len(gaps) != 2 || gaps[0].Path != "broken.go.trellis" || gaps[1].Path != "missing.go" || len(report.Groups["untracked"]) != 0 {
		t.Fatalf("%+v", report)
	}
	put(".trellis-coverage", "bad pattern")
	if _, err = summarize(root); err == nil {
		t.Fatal("invalid scope accepted")
	}
}

func TestSummaryUnreadableFolder(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores file modes")
	}
	root := t.TempDir()
	for name, data := range map[string]string{"sample.go": "source", "sample.go.trellis": fixtureSrc, ".trellis-coverage": "include *.go\n"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	closed := filepath.Join(root, "closed")
	if err := os.Mkdir(closed, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(closed, 0700) })
	report, err := summarize(root)
	if err != nil || len(report.Groups["contracts"]) != 1 || len(report.Groups["coverage"]) != 1 || report.Coverage != "Coverage unavailable" {
		t.Fatalf("%+v %v", report, err)
	}
}

func TestSummaryLinkedScope(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "sample.go.trellis"), []byte(fixtureSrc), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(t.TempDir(), "absent"), filepath.Join(root, ".trellis-coverage")); err != nil {
		t.Skip(err)
	}
	report, err := summarize(root)
	if err != nil || len(report.Groups["contracts"]) != 1 || len(report.Groups["coverage"]) != 1 {
		t.Fatalf("%+v %v", report, err)
	}
}
