package evidence

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/norlinga/trellis/internal/fingerprint"
)

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=Test", "-c", "user.email=test@example.org", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %v: %s", args, err, out)
	}
}

func reviewed(t *testing.T, root, name, reason string) {
	t.Helper()
	path := filepath.Join(root, name)
	s, err := fingerprint.InspectWithin(path, root)
	if err != nil {
		t.Fatal(err)
	}
	data, err := s.Render(reason)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

const provider = "@test: \"calc_test.go\"\nFeature: Calc\n  \"Adds\"\n  Provides:\n    - Calc.add\n    - Calc.sub\n  Invariants:\n    - Sums MUST be exact\n"

func consuming(name, handle string) string {
	return "Feature: " + name + "\n  \"Uses\"\n  Consumes:\n    - " + handle + "\n"
}

func repository(t *testing.T) *Workspace {
	root := t.TempDir()
	write(t, root, "calc.go", "one")
	write(t, root, "calc_test.go", "test")
	write(t, root, "calc.go.trellis", provider)
	write(t, root, "page.go", "page")
	write(t, root, "page.go.trellis", consuming("Page", "Calc.sub"))
	write(t, root, "old.go", "old")
	write(t, root, "old.go.trellis", "Feature: Old\n  \"Never reviewed\"\n")
	reviewed(t, root, "calc.go.trellis", "first")
	reviewed(t, root, "page.go.trellis", "first")
	git(t, root, "init", "-q")
	git(t, root, "add", ".")
	git(t, root, "commit", "-qm", "base")
	return open(t, root)
}

func change(t *testing.T, w *Workspace, paths ...string) (*ReviewResult, map[string]ChangedContract) {
	t.Helper()
	r, err := w.Review("HEAD", paths)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]ChangedContract{}
	for _, c := range r.Contracts {
		byName[c.Contract] = c
	}
	return r, byName
}

func TestReviewChanges(t *testing.T) {
	w := repository(t)
	r, _ := change(t, w)
	if len(r.Contracts) != 0 || len(r.Preexisting) != 1 || r.Preexisting[0].Contract != "old.go.trellis" || r.Preexisting[0].Status != "untracked" || len(r.Commit) != 40 {
		t.Fatalf("clean tree: %+v", r)
	}

	write(t, w.root, "calc.go", "two")
	r, got := change(t, w)
	c := got["calc.go.trellis"]
	if len(got) != 1 || c.Change != "unchanged" || c.Implementation != "changed" || !c.NeedsReview || c.Review.Status != "source changed" || c.ReviewAtBase != "current" || len(c.Terms) != 0 || r.Summary.NeedsReview != 1 {
		t.Fatalf("source only: %+v", c)
	}

	write(t, w.root, "calc_test.go", "new test")
	write(t, w.root, "calc.go.trellis", strings.ReplaceAll(strings.Split(provider, "  Invariants:")[0], "    - Calc.sub\n", ""))
	write(t, w.root, "new.go.trellis", consuming("New", "Calc.add"))
	r, got = change(t, w)
	c = got["calc.go.trellis"]
	if c.Change != "changed" || c.GuaranteesRemoved != 2 || !reflect.DeepEqual(c.UnresolvedConsumers, []string{"page.go.trellis"}) ||
		!reflect.DeepEqual(c.ConsumersAdded, []string{"new.go.trellis"}) || !reflect.DeepEqual(c.ConsumersRemoved, []string{"page.go.trellis"}) ||
		!reflect.DeepEqual(c.Tests, []TestChange{{Path: "calc_test.go", Change: "changed"}}) || len(c.FingerprintsRemoved) != 3 {
		t.Fatalf("contract: %+v", c)
	}
	if want := []TermChange{{Section: "Provides", Removed: []string{"Calc.sub"}, Added: []string{}}, {Section: "Invariants", Removed: []string{"Sums MUST be exact"}, Added: []string{}}}; !reflect.DeepEqual(c.Terms, want) {
		t.Fatalf("terms: %+v", c.Terms)
	}
	if r.Contracts[0].Contract != "calc.go.trellis" || got["new.go.trellis"].Change != "added" || got["new.go.trellis"].ReviewAtBase != "absent" || len(got["new.go.trellis"].Terms) != 0 || r.Summary.GuaranteesRemoved != 2 {
		t.Fatalf("order: %+v", r)
	}

	r, got = change(t, w, "new.go", "nothing.go")
	if len(got) != 1 || len(r.Preexisting) != 0 || !reflect.DeepEqual(r.UnmatchedPaths, []string{"nothing.go"}) {
		t.Fatalf("paths: %+v", r)
	}
	if _, got = change(t, w, filepath.Join(w.root, "calc_test.go")); len(got) != 1 {
		t.Fatalf("a test selects its contract: %+v", got)
	}

	if err := os.Remove(filepath.Join(w.root, "calc.go.trellis")); err != nil {
		t.Fatal(err)
	}
	if _, got = change(t, w); got["calc.go.trellis"].Change != "removed" || got["calc.go.trellis"].NeedsReview || got["calc.go.trellis"].GuaranteesRemoved != 3 {
		t.Fatalf("removed: %+v", got["calc.go.trellis"])
	}
	// Broken text is not a removal, and its consumers did not go away.
	write(t, w.root, "calc.go.trellis", provider)
	write(t, w.root, "page.go.trellis", "broken")
	r, got = change(t, w)
	if p := got["page.go.trellis"]; p.Change != "unknown" || p.Detail == "" || p.GuaranteesRemoved != 0 || !p.NeedsReview || len(got["calc.go.trellis"].ConsumersRemoved) != 0 || len(r.Graph.Skipped) != 1 {
		t.Fatalf("invalid now: %+v", r)
	}
}

func TestReviewStateAtBase(t *testing.T) {
	w := repository(t)
	write(t, w.root, "calc.go", "drifted")
	write(t, w.root, "bad.go.trellis", "broken")
	git(t, w.root, "add", ".")
	git(t, w.root, "commit", "-qm", "drift")
	r, got := change(t, w)
	if len(got) != 0 || len(r.Preexisting) != 3 || len(r.BaseSkipped) != 1 {
		t.Fatalf("committed drift is older than the base: %+v", r)
	}
	write(t, w.root, "calc.go", "drifted again")
	if _, got = change(t, w); got["calc.go.trellis"].ReviewAtBase != "source changed" {
		t.Fatalf("%+v", got)
	}
	write(t, w.root, "calc.go.trellis", provider)
	reviewed(t, w.root, "calc.go.trellis", "second")
	if _, got = change(t, w); got["calc.go.trellis"].Change != "review_only" || got["calc.go.trellis"].NeedsReview || got["calc.go.trellis"].Decision != "second" {
		t.Fatalf("reconciled: %+v", got["calc.go.trellis"])
	}
}

func TestReviewIsReadOnlyAndContained(t *testing.T) {
	w := repository(t)
	ran := filepath.Join(t.TempDir(), "ran")
	for _, key := range []string{"core.fsmonitor", "diff.external", "filter.x.clean", "filter.x.process", "diff.x.textconv", "diff.x.command"} {
		git(t, w.root, "config", key, "touch "+ran+"; cat")
	}
	git(t, w.root, "config", "filter.x.required", "true")
	write(t, w.root, ".gitattributes", "* filter=x diff=x\n")
	write(t, w.root, "calc.go", "two")
	index := filepath.Join(w.root, ".git", "index")
	before, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	if _, got := change(t, w); got["calc.go.trellis"].Implementation != "changed" {
		t.Fatalf("%+v", got)
	}
	if _, err := os.Lstat(ran); err == nil {
		t.Fatal("Git ran a configured program")
	}
	if after, _ := os.ReadFile(index); !reflect.DeepEqual(before, after) {
		t.Fatal("Git updated the index")
	}
	for _, base := range []string{"missing", "--output=" + ran, "HEAD^{tree}", ""} {
		if _, err := w.Review(base, nil); err == nil && base != "" {
			t.Errorf("accepted base %q", base)
		}
	}
	for _, path := range []string{"../x", "/etc/passwd", ""} {
		if _, err := w.Review("HEAD", []string{path}); err == nil {
			t.Errorf("accepted path %q", path)
		}
	}

	// What exists outside must not change the answer.
	ext := t.TempDir()
	if err := os.Symlink(ext, filepath.Join(w.root, "out")); err != nil {
		t.Skip(err)
	}
	write(t, w.root, "calc.go.trellis", strings.Replace(provider, "calc_test.go", "out/t.go", 1))
	_, absent := change(t, w)
	write(t, ext, "t.go", "secret")
	if _, exists := change(t, w); !reflect.DeepEqual(absent, exists) {
		t.Fatalf("leak:\n%+v\n%+v", absent, exists)
	}
}

func TestReviewLinkedTest(t *testing.T) {
	w := repository(t)
	write(t, w.root, "real/calc_test.go", "test")
	if err := os.Remove(filepath.Join(w.root, "calc_test.go")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real/calc_test.go", filepath.Join(w.root, "calc_test.go")); err != nil {
		t.Skip(err)
	}
	git(t, w.root, "add", ".")
	git(t, w.root, "commit", "-qm", "link")
	if r, got := change(t, w); len(got) != 0 {
		t.Fatalf("tracked link: %+v", r.Contracts)
	}
	write(t, w.root, "real/calc_test.go", "new")
	if _, got := change(t, w); len(got["calc.go.trellis"].Tests) != 1 || got["calc.go.trellis"].Tests[0].Change != "changed" || got["calc.go.trellis"].ReviewAtBase != "current" {
		t.Fatalf("link target: %+v", got)
	}
}

// The index can hide or invent changes, so only file content counts.
func TestReviewIgnoresIndexState(t *testing.T) {
	for _, flag := range []string{"--assume-unchanged", "--skip-worktree"} {
		w := repository(t)
		git(t, w.root, "update-index", flag, "calc.go")
		write(t, w.root, "calc.go", "two")
		r, got := change(t, w)
		if c := got["calc.go.trellis"]; c.Implementation != "changed" || c.ReviewAtBase != "current" || r.Summary.Preexisting != 1 {
			t.Errorf("%s: %+v", flag, r)
		}
	}
	w := repository(t)
	git(t, w.root, "rm", "-q", "--cached", "calc.go")
	if r, _ := change(t, w); len(r.Contracts) != 0 {
		t.Errorf("same bytes: %+v", r.Contracts)
	}
	ext := t.TempDir()
	git(t, w.root, "config", "core.worktree", ext)
	if _, err := w.Review("HEAD", nil); err == nil || strings.Contains(err.Error(), ext) {
		t.Errorf("work tree outside the root: %v", err)
	}
}

func TestReviewSubmodule(t *testing.T) {
	w := repository(t)
	lib := t.TempDir()
	write(t, lib, "l.go", "l")
	write(t, lib, "l.go.trellis", consuming("L", "Calc.add"))
	git(t, lib, "init", "-q")
	git(t, lib, "add", ".")
	git(t, lib, "commit", "-qm", "lib")
	git(t, w.root, "-c", "protocol.file.allow=always", "submodule", "add", "-q", lib, "lib")
	git(t, w.root, "commit", "-qam", "submodule")
	r, got := change(t, w)
	if len(got) != 0 || !reflect.DeepEqual(r.SubmodulesSkipped, []string{"lib"}) {
		t.Fatalf("clean submodule: %+v", r)
	}
	write(t, w.root, "calc.go", "two")
	if _, got = change(t, w); len(got["calc.go.trellis"].ConsumersAdded) != 0 || got["calc.go.trellis"].Consumers != 2 {
		t.Fatalf("submodule consumer: %+v", got)
	}
}

func TestReviewRepairedAndLinked(t *testing.T) {
	w := repository(t)
	write(t, w.root, "calc.go.trellis", "broken")
	write(t, w.root, "real/a.go", "a")
	write(t, w.root, "real/a.go.trellis", "Feature: A\n  \"A\"\n")
	if err := os.Symlink("real/a.go.trellis", filepath.Join(w.root, "b.go.trellis")); err != nil {
		t.Skip(err)
	}
	if err := os.Symlink("real", filepath.Join(w.root, "link")); err != nil {
		t.Fatal(err)
	}
	git(t, w.root, "add", ".")
	git(t, w.root, "commit", "-qm", "broken")
	write(t, w.root, "calc.go.trellis", provider)
	if err := os.Remove(filepath.Join(w.root, "b.go.trellis")); err != nil {
		t.Fatal(err)
	}
	write(t, w.root, "b.go.trellis", "Feature: B\n  \"B\"\n")
	_, got := change(t, w)
	if c := got["calc.go.trellis"]; c.Change != "unknown" || c.Consumers != 1 || got["b.go.trellis"].Change != "unknown" {
		t.Fatalf("repaired: %+v", got)
	}
	write(t, w.root, "real/a.go", "b")
	if r, got := change(t, w, "link/a.go"); len(got) != 1 || len(r.UnmatchedPaths) != 0 {
		t.Fatalf("path through a link: %+v", r)
	}
}

func TestReviewLinkResolution(t *testing.T) {
	root := t.TempDir()
	link := func(target, name string) {
		t.Helper()
		if err := os.Remove(filepath.Join(root, name)); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(root, name)); err != nil {
			t.Skip(err)
		}
	}
	lib := t.TempDir()
	write(t, lib, "l_test.go", "l")
	git(t, lib, "init", "-q")
	git(t, lib, "add", ".")
	git(t, lib, "commit", "-qm", "lib")
	git(t, root, "init", "-q")
	git(t, root, "-c", "protocol.file.allow=always", "submodule", "add", "-q", lib, "lib")
	for _, name := range []string{"real/t.go", "t1.go", "t2.go", "folder/x"} {
		write(t, root, name, name)
	}
	link("real", "dir")
	link("t1.go", "mid.go")
	link("mid.go", "chain.go")
	link("built.go", "absent.go")
	link("loop.go", "loop.go")
	for name, test := range map[string]string{"a": "dir/t.go", "b": "chain.go", "c": "absent.go", "d": "folder", "e": "lib/l_test.go", "f": "t1.go", "g": "loop.go"} {
		write(t, root, name+".go", name)
		write(t, root, name+".go.trellis", "@test: \""+test+"\"\nFeature: "+name+"\n  \"Terms\"\n")
	}
	for _, name := range []string{"a", "b", "e", "f"} {
		reviewed(t, root, name+".go.trellis", "first")
	}
	git(t, root, "add", ".")
	git(t, root, "commit", "-qm", "base")
	w := open(t, root)
	if r, got := change(t, w); len(r.Preexisting) != 2 || len(got) != 1 || len(got["g.go.trellis"].Tests) != 1 {
		t.Fatalf("clean tree, a link loop cannot be compared: %+v", r)
	}
	link("t2.go", "mid.go")
	write(t, root, "new.go", "new")
	link("new.go", "f.go")
	if err := os.Remove(filepath.Join(root, "dir")); err != nil {
		t.Fatal(err)
	}
	_, got := change(t, w)
	for name, want := range map[string]string{"a": "removed", "b": "changed"} {
		c := got[name+".go.trellis"]
		if len(c.Tests) != 1 || c.Tests[0].Change != want || c.ReviewAtBase != "current" {
			t.Errorf("%s: %+v", name, c)
		}
	}
	if c := got["f.go.trellis"]; c.Implementation != "changed" {
		t.Errorf("source became a link: %+v", c)
	}
}

func TestReviewFolderReplaced(t *testing.T) {
	w := repository(t)
	unit := "Feature: A\n  \"A\"\n  Invariants:\n    - A MUST hold\n"
	for _, dir := range []string{"other", "x"} {
		write(t, w.root, dir+"/a.go", "a")
		write(t, w.root, dir+"/a.go.trellis", unit)
		reviewed(t, w.root, dir+"/a.go.trellis", "first")
	}
	pkg := filepath.Join(w.root, "pkg")
	for _, target := range []string{"other", filepath.Join(w.root, "other")} {
		if err := os.RemoveAll(pkg); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, pkg); err != nil {
			t.Skip(err)
		}
		git(t, w.root, "add", ".")
		git(t, w.root, "commit", "-qm", "link to "+target)
		if err := os.Remove(pkg); err != nil {
			t.Fatal(err)
		}
		write(t, w.root, "pkg/a.go", "a")
		write(t, w.root, "pkg/a.go.trellis", unit)
		_, got := change(t, w)
		if c := got["pkg/a.go.trellis"]; c.Change != "added" || c.Implementation != "added" || c.ReviewAtBase != "absent" {
			t.Errorf("link to %s became a folder: %+v", target, got)
		}
		if err := os.Remove(filepath.Join(pkg, "a.go")); err != nil {
			t.Fatal(err)
		}
		if _, got = change(t, w); got["pkg/a.go.trellis"].Implementation != "unchanged" {
			t.Errorf("a source that never existed: %+v", got["pkg/a.go.trellis"])
		}
	}
	if err := os.RemoveAll(filepath.Join(w.root, "x")); err != nil {
		t.Fatal(err)
	}
	write(t, w.root, "x", "a file")
	_, got := change(t, w)
	if c := got["x/a.go.trellis"]; c.Change != "removed" || c.Implementation != "removed" || c.GuaranteesRemoved != 1 {
		t.Errorf("folder became a file: %+v", got)
	}
}
