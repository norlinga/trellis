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

// The kernel resolves link/.. to the parent of the link target. Cleaning the
// path first names a different file, so a review could replace another contract.
func TestReconcileThroughLinkParent(t *testing.T) {
	dir := t.TempDir()
	work, ext := filepath.Join(dir, "w"), filepath.Join(dir, "ext")
	for root, name := range map[string]string{work: "Near", ext: "Far"} {
		writeFile(t, filepath.Join(root, "a.go"), name)
		writeFile(t, filepath.Join(root, "a_test.go"), "test "+name)
		writeFile(t, filepath.Join(root, "a.go.trellis"), "@test: \"a_test.go\"\nFeature: "+name+"\n  \"Terms\"\n")
	}
	writeFile(t, filepath.Join(ext, "deep", "keep"), "")
	if err := os.Symlink(filepath.Join(ext, "deep"), filepath.Join(work, "link")); err != nil {
		t.Skip(err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(cwd) })
	if err := os.Chdir(work); err != nil {
		t.Fatal(err)
	}
	if _, _, err := run(t, "reconcile", "link/../a.go", "--init", "--reason", "first"); err != nil {
		t.Fatal(err)
	}
	near, _ := os.ReadFile(filepath.Join(work, "a.go.trellis"))
	far, _ := os.ReadFile(filepath.Join(ext, "a.go.trellis"))
	if strings.Contains(string(near), "@source-hash") || !strings.Contains(string(far), "Feature: Far") || !strings.Contains(string(far), "@source-hash") {
		t.Fatalf("near:\n%s\nfar:\n%s", near, far)
	}
	if out, _, err := run(t, "reconcile", filepath.Join(ext, "a.go"), "--check", "--require"); err != nil {
		t.Fatalf("recorded another pair's hashes: %s %v", out, err)
	}
}

// A shell keeps the logical name of a symlinked folder in PWD, and Go trusts
// it. The target must still be the file that the operating system opens.
func TestReconcileFromLinkedDirectory(t *testing.T) {
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(cwd) })
	setup := func(t *testing.T) (dir string) {
		dir = t.TempDir()
		for root, name := range map[string]string{"x": "Near", "ext": "Far", "ext/deep": "Deep"} {
			writeFile(t, filepath.Join(dir, root, "a.go"), name)
			writeFile(t, filepath.Join(dir, root, "a.go.trellis"), "Feature: "+name+"\n  \"Terms\"\n")
		}
		link := filepath.Join(dir, "x", "cwd")
		if err := os.Symlink(filepath.Join(dir, "ext", "deep"), link); err != nil {
			t.Skip(err)
		}
		if err := os.Chdir(link); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PWD", link)
		return dir
	}
	for _, c := range []struct{ arg, target, name string }{
		{"a.go", "ext/deep", "Deep"},
		{"./a.go.trellis", "ext/deep", "Deep"},
		{"../a.go", "ext", "Far"},
		{"../deep/../a.go", "ext", "Far"},
		{"../../x/a.go", "x", "Near"},
	} {
		t.Run(c.arg, func(t *testing.T) {
			dir := setup(t)
			if _, _, err := run(t, "reconcile", c.arg, "--init", "--reason", "first"); err != nil {
				t.Fatal(err)
			}
			for _, root := range []string{"x", "ext", "ext/deep"} {
				data, err := os.ReadFile(filepath.Join(dir, root, "a.go.trellis"))
				if err != nil {
					t.Fatal(err)
				}
				if recorded := strings.Contains(string(data), "@source-hash"); recorded != (root == c.target) || (recorded && !strings.Contains(string(data), "Feature: "+c.name)) {
					t.Fatalf("%s:\n%s", root, data)
				}
			}
			if out, _, err := run(t, "reconcile", c.arg, "--check", "--require"); err != nil {
				t.Fatalf("recorded another pair's hashes: %s %v", out, err)
			}
		})
	}
	t.Run("directories", func(t *testing.T) {
		setup(t)
		for _, args := range [][]string{{"reconcile", "--check", "."}, {"reconcile", "--check", ".."}, {"coverage", "."}, {"coverage", ".."}} {
			if out, _, err := run(t, args...); err != nil || strings.Contains(out, "outside") {
				t.Errorf("%v: %s %v", args, out, err)
			}
		}
	})
}
