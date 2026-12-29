package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/norlinga/trellis/internal/fingerprint"
)

func TestReviewDecisions(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "billing.rb")
	side := file + ".trellis"
	writeFile(t, file, "first")
	writeFile(t, side, "@test: \"spec.rb\"\nFeature: Billing\n  \"Old terms\"\n")
	test := filepath.Join(dir, "spec.rb")
	writeFile(t, test, "expect")
	read := func() string {
		b, e := os.ReadFile(side)
		if e != nil {
			t.Fatal(e)
		}
		return string(b)
	}
	review := func(success bool, args ...string) string {
		t.Helper()
		out, _, err := run(t, append([]string{"reconcile"}, args...)...)
		if (err == nil) != success {
			t.Fatalf("%v: %v %s", args, err, out)
		}
		return out
	}
	raw := read()
	review(true, dir, "--check")
	review(false, dir, "--require")
	review(false, dir, "--init", "--reason", "baseline")
	review(false, file, "--init")
	review(false, side, "--init", "--reason", "a\"b")
	if read() != raw {
		t.Fatal("modified before review")
	}
	review(true, file, "--init", "--reason", "baseline")
	review(true, dir, "--require")
	saved := read()
	writeFile(t, file, "second")
	if !strings.Contains(review(false, dir), "source changed") {
		t.Fatal("missing source diagnostic")
	}
	review(false, file, "--updated-contract", "--reason", "false")
	if read() != saved {
		t.Fatal("failed review wrote a file")
	}
	review(true, side, "--unchanged-contract", "--reason", "private helper")
	writeFile(t, test, "new expectation")
	review(false, file, "--check")
	writeFile(t, side, strings.Replace(read(), "Old terms", "New terms", 1))
	review(false, file, "--unchanged-contract", "--reason", "false")
	review(true, file, "--updated-contract", "--reason", "change terms")
	review(true, dir, "--check", "--require")
	if !strings.Contains(read(), "updated contract: change terms") {
		t.Fatal("missing note")
	}
	if err := os.Remove(test); err != nil {
		t.Fatal(err)
	}
	review(false, dir)
}

func TestReconcileExpectedReview(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "a.go")
	side := source + ".trellis"
	writeFile(t, source, "first")
	writeFile(t, side, "Feature: A\n  \"Terms\"\n")
	inspect := func() *fingerprint.State {
		t.Helper()
		state, err := fingerprint.InspectWithin(side, dir)
		if err != nil {
			t.Fatal(err)
		}
		return state
	}
	id := inspect().ReviewID()
	if _, _, err := run(t, "reconcile", source, "--check", "--expect-review", id); err == nil {
		t.Fatal("accepted guard without write decision")
	}
	if _, _, err := run(t, "reconcile", source, "--init", "--reason", "first review", "--expect-review", id); err != nil {
		t.Fatal(err)
	}
	writeFile(t, source, "second")
	reviewed := inspect()
	for _, change := range []string{"metadata", "source", "empty"} {
		expected := reviewed.ReviewID()
		writeFile(t, side, string(reviewed.Raw))
		writeFile(t, source, "second")
		switch change {
		case "metadata":
			writeFile(t, side, strings.Replace(string(reviewed.Raw), "first review", "another review", 1))
		case "source":
			writeFile(t, source, "third")
		case "empty":
			expected = ""
		}
		before := inspect().ReviewID()
		_, _, err := run(t, "reconcile", source, "--unchanged-contract", "--reason", "private refactor", "--expect-review", expected)
		if err == nil || !strings.Contains(err.Error(), "review inputs changed") || before != inspect().ReviewID() {
			t.Fatalf("%s: expected guard to reject without writing, got %v", change, err)
		}
	}
}

func TestReconcileSymlinkedWorkspace(t *testing.T) {
	dir := t.TempDir()
	real, link := filepath.Join(dir, "real"), filepath.Join(dir, "link")
	writeFile(t, filepath.Join(real, "src", "a.go"), "source")
	writeFile(t, filepath.Join(real, "test", "a_test.go"), "test")
	writeFile(t, filepath.Join(real, "src", "a.go.trellis"), "@test: \"../test/a_test.go\"\nFeature: A\n  \"Terms\"\n")
	writeFile(t, filepath.Join(dir, "outside", "b.go"), "source")
	writeFile(t, filepath.Join(dir, "outside", "b.go.trellis"), "@test: \"../real/test/a_test.go\"\nFeature: B\n  \"Terms\"\n")
	if err := os.Symlink(real, link); err != nil {
		t.Skip(err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(cwd) })
	if err := os.Chdir(real); err != nil {
		t.Fatal(err)
	}
	if _, _, err := run(t, "reconcile", filepath.Join(link, "src", "a.go"), "--init", "--reason", "first review"); err != nil {
		t.Fatalf("workspace opened through a symlink: %v", err)
	}
	if _, _, err := run(t, "reconcile", filepath.Join(dir, "outside", "b.go")); err == nil || !strings.Contains(err.Error(), "outside") {
		t.Fatalf("external sidecar escaped its directory: %v", err)
	}
}
