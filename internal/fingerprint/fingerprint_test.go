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
