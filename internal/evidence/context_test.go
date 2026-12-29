package evidence

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func write(t *testing.T, root, name, text string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func link(t *testing.T, target, path string) {
	t.Helper()
	if err := os.Symlink(target, path); err != nil {
		t.Skip(err)
	}
}

func open(t *testing.T, root string) *Workspace {
	t.Helper()
	w, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func inspect(t *testing.T, w *Workspace, name string) *Context {
	t.Helper()
	c, err := w.Context(name)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return c
}

const unitText = `@test: "unit_test.go"
@test: "gone_test.go"
@test: "unit_test.go"
@test: "../../secret_test.go"
Feature: Unit
  "Terms"

  Provides:
    - Unit.run @source("symbol:Run") -> Result

  Consumes:
    - Base.load
    - Base.absent
    - Shared.twice

  Invariants:
    - Results MUST be stable

  OutOfScope:
    - Retries
`

func fixture(t *testing.T) string {
	root := t.TempDir()
	write(t, root, "app/unit.go", "source")
	write(t, root, "app/unit.go.trellis", unitText)
	write(t, root, "app/unit_test.go", "test")
	write(t, root, "base.go.trellis", "Feature: Base\n  \"B\"\n  Provides:\n    - Base.load\n    - Shared.twice\n")
	write(t, root, "other.go.trellis", "Feature: Other\n  \"O\"\n  Provides:\n    - Shared.twice\n  Consumes:\n    - Unit.run\n")
	return root
}

func TestContext(t *testing.T) {
	root := fixture(t)
	w := open(t, root)
	c := inspect(t, w, "app/unit.go")
	if c.Contract.Text != unitText || c.Contract.State != present || c.Source != (File{Path: "app/unit.go", State: present}) {
		t.Fatalf("contract: %+v %+v", c.Contract, c.Source)
	}
	if !reflect.DeepEqual(c.Provides, []Provided{{Handle: "Unit.run", Source: "symbol:Run", Description: "-> Result"}}) {
		t.Fatalf("provides: %+v", c.Provides)
	}
	if !reflect.DeepEqual(c.Consumes, []Consumed{
		{Handle: "Base.load", State: "resolved", Providers: []string{"base.go.trellis"}},
		{Handle: "Base.absent", State: "unresolved", Providers: []string{}},
		{Handle: "Shared.twice", State: "ambiguous", Providers: []string{"base.go.trellis", "other.go.trellis"}},
	}) {
		t.Fatalf("consumes: %+v", c.Consumes)
	}
	if !reflect.DeepEqual(c.Consumers, []Consumer{{Contract: "other.go.trellis", Handles: []string{"Unit.run"}}}) {
		t.Fatalf("consumers: %+v", c.Consumers)
	}
	if !reflect.DeepEqual(c.Tests, []Test{
		{Link: "unit_test.go", Path: "app/unit_test.go", State: present},
		{Link: "gone_test.go", Path: "app/gone_test.go", State: missing},
		{Link: "unit_test.go", Path: "app/unit_test.go", State: present},
		{Link: "../../secret_test.go", State: outside},
	}) {
		t.Fatalf("tests: %+v", c.Tests)
	}
	if c.Review.Status != unreadable || c.Review.ID != "" || c.Graph.Contracts != 3 || len(c.Graph.Skipped) != 0 {
		t.Fatalf("review and graph: %+v %+v", c.Review, c.Graph)
	}
	for _, name := range []string{"app/unit.go.trellis", filepath.Join(root, "app/unit.go"), "app/../app/unit.go"} {
		if again := inspect(t, w, name); !reflect.DeepEqual(again, c) {
			t.Fatalf("%s: different answer for the same unit", name)
		}
	}
}

func TestContextSeparatesMissingEvidence(t *testing.T) {
	root := fixture(t)
	w := open(t, root)
	write(t, root, "plain.go", "source")
	if c := inspect(t, w, "plain.go"); c.Source.State != present || c.Contract.State != missing || c.Review.Status != missing {
		t.Fatalf("no contract: %+v", c)
	}
	if c := inspect(t, w, "new/idea.go"); c.Source.State != missing || c.Contract.State != missing {
		t.Fatalf("new unit: %+v", c)
	}
	if c := inspect(t, w, "base.go"); c.Source.State != missing || c.Contract.State != present || c.Review.Status != unreadable {
		t.Fatalf("no source: %+v", c)
	}
	write(t, root, "base.go", "source")
	before := inspect(t, w, "base.go")
	if before.Review.Status != "untracked" || before.Review.ID == "" {
		t.Fatalf("external edit not seen: %+v", before.Review)
	}
	write(t, root, "base.go", "changed")
	if after := inspect(t, w, "base.go"); after.Review.ID == before.Review.ID {
		t.Fatal("review ID survived a source change")
	}
	write(t, root, "other.go.trellis", "not a contract")
	c := inspect(t, w, "app/unit.go")
	if len(c.Consumers) != 0 || len(c.Graph.Skipped) != 1 || c.Graph.Skipped[0].Path != "other.go.trellis" {
		t.Fatalf("unreadable consumer hidden: %+v %+v", c.Consumers, c.Graph)
	}
	if c := inspect(t, w, "other.go"); c.Contract.State != invalid || c.Contract.Text != "not a contract" {
		t.Fatalf("invalid contract: %+v", c.Contract)
	}
}

func TestContextContainment(t *testing.T) {
	dir := t.TempDir()
	root, away := filepath.Join(dir, "root"), filepath.Join(dir, "away")
	write(t, away, "secret.go.trellis", "Feature: Secret\n  \"Hidden terms\"\n  Provides:\n    - Secret.run\n")
	write(t, away, "secret.go", "source")
	write(t, root, "real/unit.go", "source")
	write(t, root, "real/unit.go.trellis", "@test: \"../away/secret.go\"\n@test: \"/etc/passwd\"\n@test: \"tests\"\nFeature: Unit\n  \"U\"\n  Consumes:\n    - Secret.run\n")
	write(t, root, "real/tests/a.go", "test")
	write(t, root, ".cache/hidden.go.trellis", "Feature: H\n  \"H\"\n")
	link(t, away, filepath.Join(root, "away"))
	link(t, filepath.Join(away, "secret.go.trellis"), filepath.Join(root, "leaf.go.trellis"))
	link(t, filepath.Join(dir, "nowhere"), filepath.Join(root, "broken"))
	link(t, filepath.Join(root, "real"), filepath.Join(root, "alias"))
	link(t, root, filepath.Join(dir, "rootlink"))
	w := open(t, filepath.Join(dir, "rootlink"))

	for _, name := range []string{
		"", " ", ".", "real", "..", "../away/secret.go", filepath.Join(away, "secret.go"), "/etc/passwd",
		"away/secret.go", "away/absent/x.go", "broken/x.go", ".cache/hidden.go",
	} {
		c, err := w.Context(name)
		if err == nil {
			t.Fatalf("%q accepted: %+v", name, c)
		}
		if strings.Contains(err.Error(), "Hidden terms") {
			t.Fatalf("%q leaked content: %v", name, err)
		}
	}
	leaf := inspect(t, w, "leaf.go")
	if leaf.Contract.State != unreadable || leaf.Contract.Text != "" || leaf.Review.Status != unreadable {
		t.Fatalf("symlinked contract was read: %+v", leaf)
	}
	c := inspect(t, w, "real/unit.go")
	if c.Consumes[0].State != "unresolved" || len(c.Graph.Skipped) != 4 || c.Graph.Skipped[0].Path != "leaf.go.trellis" {
		t.Fatalf("external provider joined the graph: %+v %+v", c.Consumes, c.Graph)
	}
	var states []string
	for _, test := range c.Tests {
		states = append(states, test.State)
	}
	if !reflect.DeepEqual(states, []string{outside, invalid, unreadable}) {
		t.Fatalf("test links: %+v", c.Tests)
	}
	for _, name := range []string{"alias/unit.go", filepath.Join(dir, "rootlink/real/unit.go"), filepath.Join(root, "real/unit.go")} {
		if again := inspect(t, w, name); !reflect.DeepEqual(again, c) {
			t.Fatalf("%s: local alias changed the answer", name)
		}
	}
	if _, err := Open(filepath.Join(root, "real/unit.go")); err == nil {
		t.Fatal("opened a file as a workspace")
	}
}

func TestContextBounds(t *testing.T) {
	root := fixture(t)
	for i := range maxConsumers + 5 {
		write(t, root, fmt.Sprintf("many/%03d.go.trellis", i), "Feature: M\n  \"M\"\n  Consumes:\n    - Unit.run\n")
	}
	for i := range maxSkipped + 2 {
		write(t, root, fmt.Sprintf("bad/%03d.go.trellis", i), "broken")
	}
	c := inspect(t, open(t, root), "app/unit.go")
	if len(c.Consumers) != maxConsumers || c.ConsumersOmitted != 6 || len(c.Graph.Skipped) != maxSkipped || c.Graph.SkippedOmitted != 2 {
		t.Fatalf("%d consumers (%d omitted), %d skipped (%d omitted)", len(c.Consumers), c.ConsumersOmitted, len(c.Graph.Skipped), c.Graph.SkippedOmitted)
	}
}

func TestContextReportsIncompleteEvidence(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.go", "source")
	write(t, root, "a.go.trellis", "@test: \"a_test.go\"\nFeature: A\n  \"A\"\n  Provides:\n    - A.run\n    - A.run\n    - A.stop\n")
	write(t, root, "a_test.go", "test")
	write(t, root, "b.go.trellis", "Feature: B\n  \"B\"\n  Consumes:\n    - A.run\n    - A.stop\n    - A.run\n")
	write(t, root, "bytes.go.trellis", "Feature: C\n  \"caf\xe9\"\n  Provides:\n    - C.run\n")
	write(t, root, "bytes.go", "source")
	write(t, root, "huge.go.trellis", "Feature: H\n  \"H\"\n# "+strings.Repeat("x", maxContract)+"\n")
	write(t, root, ".vendored/v.go.trellis", "Feature: V\n  \"V\"\n  Consumes:\n    - A.run\n")
	link(t, filepath.Join(root, ".vendored"), filepath.Join(root, "vend"))
	w := open(t, root)

	c := inspect(t, w, "a.go")
	if !reflect.DeepEqual(c.Consumers, []Consumer{{Contract: "b.go.trellis", Handles: []string{"A.run", "A.stop"}}}) {
		t.Fatalf("repeated entries: %+v", c.Consumers)
	}
	if b := inspect(t, w, "b.go"); b.Consumes[0].State != "resolved" || len(b.Consumes[0].Providers) != 1 {
		t.Fatalf("one provider reported as ambiguous: %+v", b.Consumes)
	}
	skipped := func(c *Context) string {
		var names []string
		for _, f := range c.Graph.Skipped {
			names = append(names, f.Path+":"+f.State)
		}
		return strings.Join(names, " ")
	}
	if got := skipped(c); got != "huge.go.trellis:unavailable vend:unavailable" {
		t.Fatalf("skipped: %s", got)
	}
	if c := inspect(t, w, "huge.go"); c.Contract.State != unreadable || c.Contract.Text != "" {
		t.Fatalf("oversized contract: %s", c.Contract.State)
	}
	if c := inspect(t, w, "bytes.go"); c.Contract.State != unreadable || c.Contract.Text != "" || len(c.Provides) != 0 {
		t.Fatalf("altered text presented as complete: %+v", c)
	}

	if os.Geteuid() == 0 {
		t.Skip("root ignores file modes")
	}
	write(t, root, "priv/p.go.trellis", "Feature: P\n  \"P\"\n")
	for _, name := range []string{"priv", "a.go", "a_test.go", "b.go.trellis"} {
		if err := os.Chmod(filepath.Join(root, name), 0); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(root, "priv"), 0o755) })
	c = inspect(t, w, "a.go")
	if got := skipped(c); got != "b.go.trellis:unavailable huge.go.trellis:unavailable priv:unavailable vend:unavailable" {
		t.Fatalf("skipped: %s", got)
	}
	if c.Source.State != unreadable || c.Tests[0].State != unreadable || c.Review.Status != unreadable {
		t.Fatalf("unreadable inputs: %+v %+v %+v", c.Source, c.Tests, c.Review)
	}
}

func TestContextHidesOutsideNames(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "root")
	write(t, dir, "away/yes/x.go", "source")
	write(t, root, "a.go", "source")
	link(t, filepath.Join(dir, "away"), filepath.Join(root, "l"))
	link(t, filepath.Join(dir, "gone-target"), filepath.Join(root, "dangling.go"))
	w := open(t, root)
	_, yes := w.Context("l/yes")
	_, no := w.Context("l/no")
	if yes == nil || no == nil || strings.ReplaceAll(yes.Error(), "l/yes", "") != strings.ReplaceAll(no.Error(), "l/no", "") {
		t.Fatalf("existence revealed: %v / %v", yes, no)
	}
	for _, test := range []string{"../no.go", "../away/yes/x.go", "l/yes/x.go", "l/no.go", "dangling.go"} {
		write(t, root, "a.go.trellis", "@test: \""+test+"\"\nFeature: A\n  \"A\"\n")
		c := inspect(t, w, "a.go")
		if c.Review.Status != unreadable || c.Review.Detail == "" || strings.Contains(c.Review.Detail, dir) {
			t.Fatalf("%s: %+v", test, c.Review)
		}
	}
}

func TestContextBesideFolder(t *testing.T) {
	root := t.TempDir()
	write(t, root, "pkg/x.go", "source")
	write(t, root, "pkg.trellis", "Feature: P\n  \"P\"\n")
	w := open(t, root)
	c := inspect(t, w, "pkg.trellis")
	if c.Contract.State != present || c.Source.State != unreadable || c.Review.Status != unreadable {
		t.Fatalf("contract beside a folder: %+v", c)
	}
}

// Every location outside the root must look the same, whatever exists there.
func TestContextOutsideIsUniform(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "root")
	write(t, dir, "away/file", "text")
	write(t, dir, "away/shut/file", "text")
	write(t, root, "a.go", "source")
	link(t, filepath.Join(dir, "away"), filepath.Join(root, "l"))
	link(t, filepath.Join(dir, "away/file"), filepath.Join(root, "to-file"))
	link(t, filepath.Join(dir, "away/none"), filepath.Join(root, "to-none"))
	link(t, "../away/shut/file", filepath.Join(root, "to-shut"))
	link(t, "loop", filepath.Join(root, "loop"))
	if err := os.Chmod(filepath.Join(dir, "away/shut"), 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(dir, "away/shut"), 0o755) })
	w := open(t, root)
	for _, name := range []string{"l/file/g/h", "l/none/g/h", "l/shut/g/h", "to-file/g", "to-none/g", "to-shut/g"} {
		if _, err := w.Context(name); err == nil || err.Error() != name+" is outside the workspace root" {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if _, err := w.Context("loop/x.go"); err == nil {
		t.Fatal("accepted a symlink loop")
	}
	links := []string{"l/file/g", "l/none/g", "l/shut/g", "l/file", "to-file", "to-none", "to-shut"}
	write(t, root, "a.go.trellis", "@test: \""+strings.Join(links, "\"\n@test: \"")+"\"\nFeature: A\n  \"A\"\n")
	c := inspect(t, w, "a.go")
	for _, test := range c.Tests {
		if test.State != outside || test.Detail != "" {
			t.Fatalf("%+v", test)
		}
	}
	for _, file := range c.Graph.Skipped {
		if file.Detail != c.Graph.Skipped[0].Detail && file.Path != "loop" {
			t.Fatalf("skipped entries differ: %+v", c.Graph.Skipped)
		}
	}
	if len(c.Graph.Skipped) != 5 {
		t.Fatalf("a folder link vanished: %+v", c.Graph.Skipped)
	}
}

func TestContextReviewDetail(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.go", "source")
	write(t, root, "a.go.trellis", "@source-hash: \"nonsense\"\n@test: \"gone.go\"\nFeature: A\n  \"A\"\n")
	link(t, filepath.Join(root, "nothing.go"), filepath.Join(root, "broken_test.go"))
	w := open(t, root)
	if c := inspect(t, w, "a.go"); !strings.Contains(c.Review.Detail, "@source-hash") {
		t.Fatalf("malformed fingerprint hidden by a missing test: %+v", c.Review)
	}
	write(t, root, "a.go.trellis", "@test: \"broken_test.go\"\nFeature: A\n  \"A\"\n")
	if c := inspect(t, w, "a.go"); c.Tests[0].State != unreadable || !strings.Contains(c.Review.Detail, "broken_test.go") {
		t.Fatalf("broken local link: %+v %+v", c.Tests, c.Review)
	}
}

func TestContextLinksThroughParents(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "root")
	write(t, root, "a.go", "source")
	write(t, root, "b.go", "test")
	write(t, root, "sub/x.go", "test")
	write(t, root, "[...slug].tsx", "test")
	write(t, dir, "away/yes/x.go", "text")
	link(t, root, filepath.Join(dir, "alias"))
	targets := []struct{ name, target, state string }{
		{"missing", "gone/../b.go", unreadable},
		{"file", "a.go/../b.go", unreadable},
		{"slash", "b.go/", unreadable},
		{"valid", "sub/../b.go", present},
		{"aliased", filepath.Join(dir, "alias/b.go"), present},
		{"aliased-dots", filepath.Join(dir, "alias") + "/[...slug].tsx", present},
		{"aliased-parent", filepath.Join(dir, "alias") + "/sub/../b.go", present},
		{"aliased-slash", filepath.Join(dir, "alias") + "/b.go/", unreadable},
		{"alias-sibling", filepath.Join(dir, "alias-other/b.go"), outside},
		{"out-yes", "../away/yes/../../root/b.go", outside},
		{"out-no", "../away/no/../../root/b.go", outside},
	}
	for _, c := range targets {
		link(t, c.target, filepath.Join(root, c.name))
	}
	w := open(t, filepath.Join(dir, "alias"))
	for _, want := range targets {
		write(t, root, "a.go.trellis", "@test: \""+want.name+"\"\nFeature: A\n  \"A\"\n")
		c := inspect(t, w, "a.go")
		if c.Tests[0].State != want.state {
			t.Errorf("%s: %+v", want.name, c.Tests[0])
		}
		if (want.state == present) != (c.Review.ID != "") || (want.state == present) != (c.Review.Status == "untracked") {
			t.Errorf("%s: review disagrees with the link: %+v", want.name, c.Review)
		}
	}
}

func TestContextTestReferences(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.go", "source")
	write(t, root, "a_test", "test")
	write(t, root, ".hidden/a_test", "test")
	w := open(t, root)
	write(t, root, "a.go.trellis", "@test: a_test\nFeature: A\n  \"A\"\n")
	if c := inspect(t, w, "a.go"); c.Contract.State != present || len(c.Tests) != 1 || c.Tests[0].State != invalid || c.Review.Status != unreadable {
		t.Fatalf("unquoted link disagrees with the review: %+v %+v", c.Tests, c.Review)
	}
	// Fingerprints accept a named test in a hidden folder, so the context does.
	write(t, root, "a.go.trellis", "@test: \".hidden/a_test\"\nFeature: A\n  \"A\"\n")
	if c := inspect(t, w, "a.go"); c.Tests[0].State != present || c.Review.Status != "untracked" {
		t.Fatalf("hidden test: %+v %+v", c.Tests, c.Review)
	}
}

func BenchmarkContext(b *testing.B) {
	for _, n := range []int{50, 1000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			root := b.TempDir()
			for i := range n {
				text := fmt.Sprintf("Feature: U%d\n  \"Unit\"\n  Provides:\n    - U%d.run\n  Consumes:\n    - U%d.run\n  Invariants:\n    - Results MUST be stable\n  Scenario (happy-path): Run\n    Given input\n    When it runs\n    Then it returns\n", i, i, i/2)
				if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("u%d.go.trellis", i)), []byte(text), 0o600); err != nil {
					b.Fatal(err)
				}
			}
			w, err := Open(root)
			if err != nil {
				b.Fatal(err)
			}
			for b.Loop() {
				if _, err := w.Context("u1.go"); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
