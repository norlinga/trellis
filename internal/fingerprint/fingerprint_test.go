package fingerprint

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestIndependentChanges(t *testing.T) {
	dir := t.TempDir()
	write := func(name, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("a", "1")
	write("a_test", "test")
	write("more", "extra")
	path := filepath.Join(dir, "a.trellis")
	raw := "@reviewed: 2026-01-01\n@test: \"a_test\"\n@test: \"more\"\nFeature: A\n  \"description\"\n"
	write("a.trellis", raw)
	check := func(want string) *State {
		t.Helper()
		s, err := InspectWithin(path, dir)
		if err != nil {
			t.Fatal(err)
		}
		if s.Status() != want {
			t.Fatalf("want %q, got %q", want, s.Status())
		}
		return s
	}
	stamp := func(s *State) string {
		t.Helper()
		b, err := s.Render("initial review")
		if err != nil {
			t.Fatal(err)
		}
		write("a.trellis", string(b))
		check("current")
		return string(b)
	}
	initial := check("untracked")
	if !slices.Equal(initial.Tests, []string{"a_test", "more"}) {
		t.Fatalf("linked tests out of order or missing: %q", initial.Tests)
	}
	saved := stamp(initial)
	if stamp(check("current")) != saved {
		t.Fatal("unstable stamp")
	}
	write("a.trellis", strings.Replace(saved, "01-01", "01-02", 1))
	check("current")
	write("more", "changed")
	check("verification changed")
	write("a", "2")
	check("source, verification changed")
	write("a.trellis", strings.Replace(saved, "description", "new", 1))
	check("source, contract, verification changed")
	write("a.trellis", strings.Replace(saved, "@test: \"a_test\"\n@test: \"more\"\n", "", 1))
	if strings.Contains(stamp(check("source, contract, verification changed")), verification) {
		t.Fatal("obsolete verification hash")
	}
	for _, bad := range []string{"@source-hash: bad\n", "@test: \"missing\"\n", "@source-hash: \"sha256:" + strings.Repeat("a", 64) + "\"\n" + saved, "broken\n"} {
		write("a.trellis", bad+raw)
		if _, err := InspectWithin(path, dir); err == nil {
			t.Fatal("accepted", bad)
		}
	}
}

func TestReviewID(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "example")
	id := func() string {
		t.Helper()
		state, err := InspectWithin(path+".trellis", dir)
		if err != nil {
			t.Fatal(err)
		}
		return state.ReviewID()
	}
	raw := "@test: \"example_test\"\nFeature: A\n  \"Terms\"\n"
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(path, "source")
	write(path+"_test", "test")
	seen := map[string]bool{}
	for _, change := range []struct{ name, text string }{
		{path + ".trellis", raw},
		{path + "_test", "changed test"},
		{path, "changed source"},
		{path + ".trellis", "@reviewed: 2026-12-28\n" + raw},
		{path + ".trellis", strings.Replace(raw, "Terms", "New terms", 1)},
	} {
		write(change.name, change.text)
		got := id()
		if got == "" || seen[got] || got != id() {
			t.Fatalf("expected distinct stable ID after %q", change.text)
		}
		seen[got] = true
	}
}

func TestInspectionStaysInsideRoot(t *testing.T) {
	dir := t.TempDir()
	root, away := filepath.Join(dir, "root"), filepath.Join(dir, "away")
	for _, name := range []string{root, away} {
		if err := os.Mkdir(name, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for name, text := range map[string]string{"a": "source", "a.trellis": "Feature: A\n  \"Terms\"\n"} {
		if err := os.WriteFile(filepath.Join(away, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(away, link); err != nil {
		t.Skip(err)
	}
	if _, err := InspectWithin(filepath.Join(link, "a.trellis"), root); err == nil || !strings.Contains(err.Error(), "outside") {
		t.Fatalf("read a pair through a link that leaves the root: %v", err)
	}
	if _, err := InspectWithin(filepath.Join(link, "a.trellis"), link); err != nil {
		t.Fatalf("root named through a link: %v", err)
	}
}

func TestReadErrorsNameTheGivenPath(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores file modes")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "a")
	if err := os.WriteFile(path, nil, 0); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".trellis", []byte("Feature: A\n  \"A\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := InspectWithin(path+".trellis", dir); err == nil || err.Error() != "open "+path+": permission denied" {
		t.Fatal(err)
	}
}
