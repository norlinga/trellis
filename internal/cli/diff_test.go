package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiffContracts(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %v: %s", args, err, out)
		}
	}
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	run := func(base string) (string, error) {
		t.Helper()
		cmd := newDiffCmd()
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs([]string{"--base", base, filepath.Join(dir, "app")})
		err := cmd.Execute()
		return out.String(), err
	}
	git("init", "-q")
	if err := os.Mkdir(filepath.Join(dir, "app"), 0755); err != nil {
		t.Fatal(err)
	}
	const provider = `@contract-hash: "sha256:abcd"
@reviewed: 2026-01-01
@test: "test file"
Feature: Invite
  "Accept an invitation"
  Provides:
    - Invite.accept
  Invariants:
    - Expired invitations MUST fail
  Scenario (negative): Expired
    Given an expired invitation
    Then acceptance fails
`
	const consumer = `Feature: Client
  "Accept an invitation"
  Consumes:
    - Invite.accept
`
	write("other.trellis", "intentionally invalid")
	write("app/invite.trellis", provider)
	write("app/invite", "original")
	write("app/test file", "test")
	write("app/client.trellis", consumer)
	git("add", ".")
	git("-c", "user.name=Test", "-c", "user.email=test@example.org", "-c", "commit.gpgsign=false", "commit", "-qm", "baseline")
	git("tag", "baseline")
	write("app/invite.trellis", "@source-hash: \"sha256:abcd\"\n"+strings.Replace(provider, "2026-01-01", "2026-01-02", 1))
	if out, err := run("HEAD"); err != nil || out != "" {
		t.Fatalf("administrative change: %s %v", out, err)
	}
	write("app/invite", "new implementation")
	if out, err := run("HEAD"); err != nil || !strings.Contains(out, "Implementation changed") || strings.Contains(out, "Invariants") {
		t.Fatalf("source only: %s %v", out, err)
	}
	write("app/invite.trellis", strings.ReplaceAll(strings.Split(provider, "  Invariants:")[0], "Invite.accept", "Invite.claim")+"  Invariants:\n    - The claim MUST be unique\n")
	if err := os.Remove(filepath.Join(dir, "app/test file")); err != nil {
		t.Fatal(err)
	}
	git("add", ".")
	write("app/new.trellis", strings.Replace(consumer, "accept\n", "claim\n", 1))
	write("app/new", "untracked")
	out, err := run("baseline")
	if err != nil {
		t.Fatalf("%s %v", out, err)
	}
	for _, want := range []string{"- Invite.accept", "+ Invite.claim", "- Expired invitations MUST fail", "+ The claim MUST be unique", "- Scenario (negative): Expired", "Then acceptance fails", "Direct consumers before: client.trellis", "Direct consumers after: new.trellis", "Contract added", "Implementation added", "Test test file removed"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
	if err := os.Remove(filepath.Join(dir, "app/invite.trellis")); err != nil {
		t.Fatal(err)
	}
	if out, err := run("HEAD"); err != nil || !strings.Contains(out, "Contract removed") || !strings.Contains(out, "Review fingerprint removed: @contract-hash") {
		t.Fatalf("deleted: %s %v", out, err)
	}
	if _, err := run("missing"); err == nil {
		t.Fatal("accepted unknown revision")
	}
	write("app/new.trellis", "broken")
	if _, err := run("HEAD"); err == nil {
		t.Fatal("accepted invalid sidecar")
	}
}

func TestDiffPartialClone(t *testing.T) {
	origin, clone := t.TempDir(), filepath.Join(t.TempDir(), "clone")
	git := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=Test", "-c", "user.email=test@example.org", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %v: %s", args, err, out)
		}
	}
	git(origin, "init", "-q")
	git(origin, "config", "uploadpack.allowFilter", "true")
	git(origin, "config", "uploadpack.allowAnySHA1InWant", "true")
	for _, name := range []string{"One", "Two"} {
		if err := os.WriteFile(filepath.Join(origin, "a.go.trellis"), []byte("Feature: "+name+"\n  \"A\"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		git(origin, "add", ".")
		git(origin, "commit", "-qm", name)
	}
	git(origin, "clone", "-q", "--filter=blob:none", "file://"+origin, clone)
	var out bytes.Buffer
	if err := diffContracts(&out, clone, "HEAD~1"); err != nil || !strings.Contains(out.String(), "- One") {
		t.Fatalf("%s %v", out.String(), err)
	}
}
