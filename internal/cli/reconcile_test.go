package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
