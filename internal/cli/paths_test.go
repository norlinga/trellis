package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Each command must read the folder that the operating system opens. Folder x
// holds Near, and ext holds Far. Each path below leads to ext.
func TestCommandsFollowLinkedPaths(t *testing.T) {
	dir := t.TempDir()
	put := func(name, text string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for root, name := range map[string]string{"x": "Near", "ext": "Far"} {
		put(root+"/"+name+".go", name)
		put(root+"/"+name+".txt", "a file without a contract, for coverage")
		put(root+"/"+name+".go.trellis", "Feature: "+name+"\n  \"Terms\"\n  Provides:\n    - "+name+".run @source(\"line:1\")\n  Consumes:\n    - "+name+".gone\n")
	}
	put("ext/deep/keep", "")
	for link, target := range map[string]string{"link": "ext/deep", "all": "ext"} {
		if err := os.Symlink(filepath.Join(dir, target), filepath.Join(dir, "x", link)); err != nil {
			t.Skip(err)
		}
	}
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=Test", "-c", "user.email=test@example.org", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %v: %s", args, err, out)
		}
	}
	git("init", "-q")
	git("commit", "-q", "--allow-empty", "-m", "base")
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(cwd) })
	run := func(args ...string) string {
		cmd := NewRootCmd()
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs(args)
		err := cmd.Execute()
		if err != nil {
			out.WriteString(err.Error())
		}
		return out.String()
	}
	for _, c := range []struct{ from, path string }{{"x", "link/.."}, {"x", "link/../"}, {"x", "all"}, {"x", "all/"}, {"x/link", ".."}, {"x/all", "."}} {
		t.Run(c.from+" "+c.path, func(t *testing.T) {
			at := filepath.Join(dir, c.from)
			if err := os.Chdir(at); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PWD", at)
			for _, args := range [][]string{
				{"lint", c.path}, {"coverage", c.path}, {"reconcile", "--check", c.path}, {"diff", c.path},
				{"graph", "orphans", c.path}, {"locate", "Far.run", c.path}, {"graph", "deps", "Far.go.trellis", c.path},
			} {
				out := run(args...)
				if !strings.Contains(out, "Far") || strings.Contains(out, "Near") || strings.Contains(out, "not found") {
					t.Errorf("%v:\n%s", args, out)
				}
			}
		})
	}
	at := filepath.Join(dir, "x")
	if err := os.Chdir(at); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PWD", at)
	if out := run("graph", "deps", "all/Far.go.trellis", "all"); !strings.Contains(out, "Far.gone") {
		t.Errorf("target through a link:\n%s", out)
	}
	git("add", ".")
	git("commit", "-qm", "all")
	for _, path := range []string{"all", "all/", "link/.."} {
		if out := run("diff", path); out != "" {
			t.Errorf("diff %s without changes:\n%s", path, out)
		}
	}
	at = filepath.Join(dir, "x", "all")
	if err := os.Chdir(at); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PWD", at)
	if out := run("diff"); out != "" {
		t.Errorf("diff in a linked folder without changes:\n%s", out)
	}
	for _, args := range [][]string{{"diff"}, {"lint"}, {"coverage"}, {"reconcile", "--check"}, {"graph", "build"}} {
		if out := run(append(args, "nope/..")...); !strings.Contains(out, "no such file") {
			t.Errorf("%v accepted a missing folder:\n%s", args, out)
		}
	}
}
